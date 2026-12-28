import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';

const replicaSet = 'rs';
const members = ['rs101', 'rs102', 'rs103'];
const arbiterLog = (level: string) =>
  `docker exec rs103 grep -q "level=${level}.*some metrics might be unavailable on arbiter nodes" /var/log/pmm-agent.log`;
const delaySeconds = 10;
// The lag is reported in whole seconds between the delayed member's applies, so with a 10 s delay it moves between 8 and 10 s;
// an undelayed member stays at 0-3 s.
const minLagSeconds = delaySeconds / 2;

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorize();
});

pmmTest.afterEach(async ({ mongoDbHelper }) => {
  mongoDbHelper.resetDelayedReplicaSetMembers(replicaSet, members);
});

pmmTest(
  'PMM-T1775 + PMM-T1888 - Verify Wrong Replication Lag by Set values if RS is PSA (MongoDB Cluster Summary) @pmm-psmdb-arbiter-integration @not-ui-pipeline',
  async ({ cliHelper, dashboard, mongoDbHelper, page, urlHelper }) => {
    await pmmTest.step('Verify the arbiter agent logs the arbiter warning and no error', async () => {
      await expect
        .poll(() => cliHelper.execSilent(arbiterLog('warning')).code, {
          message: 'pmm-agent on the arbiter should warn that some metrics might be unavailable',
          timeout: Timeouts.ONE_MINUTE,
        })
        .toBe(0);
      cliHelper.execute(arbiterLog('error')).exitCodeEquals(1);
    });

    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.mongo.replSetSummary.url, {
        from: 'now-5m',
        refresh: '5s',
        to: 'now',
      }),
    );
    await dashboard.loadAllPanels();

    const secondary = mongoDbHelper.delayReplicaSetMember(replicaSet, members, 1, delaySeconds);

    expect(secondary, 'The delayed member host name should be read from rs.conf()').toMatch(/^rs\d+$/);
    await dashboard.builders.panelByExactName('Replication Lag').scrollIntoViewIfNeeded();
    await expect
      .poll(() => dashboard.getLegendMaxSeconds('Replication Lag', secondary), {
        message: `Replication Lag Max for ${secondary} should show the ${delaySeconds} s delay (at least ${minLagSeconds} s) in seconds`,
        timeout: Timeouts.FIVE_MINUTES,
      })
      .toBeGreaterThanOrEqual(minLagSeconds);
  },
);

pmmTest(
  'PMM-T1889 - Verify Mongo replication lag graph shows correct info @pmm-psmdb-replica-integration',
  async ({ dashboard, mongoDbHelper, page, urlHelper }) => {
    const delayed = mongoDbHelper.delayReplicaSetMember(replicaSet, members, 2, delaySeconds);

    expect(delayed, 'The delayed member host name should be read from rs.conf()').toMatch(/^rs\d+$/);
    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.mongo.replSetSummary.url, {
        from: 'now-10m',
        refresh: '5s',
        to: 'now',
      }),
    );
    await dashboard.loadAllPanels();
    await dashboard.builders.panelByExactName('Replication Lag').scrollIntoViewIfNeeded();
    await expect
      .poll(() => dashboard.getLegendMaxSeconds('Replication Lag', delayed), {
        message: `Replication Lag Max for ${delayed} should show the ${delaySeconds} s delay (at least ${minLagSeconds} s) in seconds`,
        timeout: Timeouts.FIVE_MINUTES,
      })
      .toBeGreaterThanOrEqual(minLagSeconds);
  },
);

pmmTest.describe(() => {
  pmmTest.afterEach(async ({ mongoDbHelper }) => {
    for (const member of ['rs101', 'rs103']) {
      expect(
        mongoDbHelper.evalAsRoot(member, 'db.hello().isWritablePrimary ? 1 : rs.freeze(0).ok'),
        `${member} should be unfrozen`,
      ).toBe('1');
    }

    await expect
      .poll(() => mongoDbHelper.isWritablePrimary('rs101'), {
        message: 'rs101 (priority 2) should be the primary again once unfrozen',
        timeout: Timeouts.TWO_MINUTES,
      })
      .toBe(true);
    expect(
      mongoDbHelper.evalAsRoot('rs101', 'db.getSiblingDB("app").dropDatabase().ok'),
      'Database app should be dropped',
    ).toBe('1');
  });

  pmmTest(
    'PMM-T2976 - Verify QAN shows slow MongoDB queries from a member that became primary after a failover @pmm-psmdb-slowop-integration',
    async ({ api, mongoDbHelper, page, qanStoredMetrics, urlHelper }) => {
      const from = String(Date.now());
      const { service_name } = await api.inventoryApi.getServiceDetailsByRegexAndParameters('^rs102_', {
        cluster: 'replicaset',
      });

      for (const member of members) {
        expect(
          mongoDbHelper.evalAsRoot(
            member,
            'const status = db.getProfilingStatus(); status.was + "/" + status.slowms',
          ),
          `${member} should profile only operations slower than 100 ms: profiling every operation hides PMM-15902`,
        ).toBe('1/100');
      }

      await pmmTest.step(
        'Create database app on rs101 and verify rs102 has no profile collection for it',
        async () => {
          expect(
            mongoDbHelper.evalAsRoot(
              'rs101',
              'db.getSiblingDB("app").failover.insertOne({ n: 1 }).acknowledged',
            ),
            'The document should be inserted on the rs101 primary',
          ).toBe('true');
          // eslint-disable-next-line playwright/no-wait-for-timeout -- pmm-agent picks up a new database once a minute, and the bug needs it seen before its profile collection exists
          await page.waitForTimeout(Timeouts.TWO_MINUTES);
          expect(
            mongoDbHelper.evalAsRoot(
              'rs102',
              'db.getMongo().setReadPref("secondary"); db.getSiblingDB("app").getCollectionNames().join()',
            ),
            'rs102 must have no system.profile in app, or the failover cannot reproduce PMM-15902',
          ).toBe('failover');
        },
      );

      await pmmTest.step('Freeze rs103, step rs101 down and verify rs102 becomes the primary', async () => {
        expect(mongoDbHelper.evalAsRoot('rs103', 'rs.freeze(600).ok'), 'rs103 should accept the freeze').toBe(
          '1',
        );
        expect(mongoDbHelper.evalAsRoot('rs101', 'rs.stepDown(600).ok'), 'rs101 should step down').toBe('1');
        await expect
          .poll(() => mongoDbHelper.isWritablePrimary('rs102'), {
            message: 'rs102 should become the primary',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toBe(true);
      });

      await pmmTest.step('Run a slow query on rs102 and verify its profiler records it', async () => {
        expect(
          mongoDbHelper.evalAsRoot(
            'rs102',
            'db.getSiblingDB("app").failover.find({ $where: "sleep(500) || true" }).itcount()',
          ),
          'The slow query should return the one document',
        ).toBe('1');
        expect(
          mongoDbHelper.evalAsRoot(
            'rs102',
            'db.getSiblingDB("app").system.profile.countDocuments({ ns: "app.failover" })',
          ),
          'The profiler on rs102 should record the slow query once',
        ).toBe('1');
      });

      await pmmTest.step('Verify QAN lists the slow query once for the rs102 service', async () => {
        await qanStoredMetrics.openQueryDetails(
          urlHelper.buildUrlWithParameters(qanStoredMetrics.url, {
            from,
            search: 'failover',
            serviceName: service_name,
            to: 'now',
          }),
        );
        await expect(qanStoredMetrics.elements.checkedFilterLabels).toHaveText([service_name]);
        await expect(qanStoredMetrics.elements.workloadRows).toHaveCount(1);
        await expect(qanStoredMetrics.builders.detailMetricValue('Query Count', 3)).toHaveText('1.00');
      });
    },
  );
});

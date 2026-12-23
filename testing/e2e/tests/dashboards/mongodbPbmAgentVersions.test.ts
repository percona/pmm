import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';

const environment = 'mongo-sharded-dev';
const cluster = 'sharded';
const members = ['rs101', 'rs102', 'rs103', 'rs201', 'rs202', 'rs203', 'rscfg01', 'rscfg02', 'rscfg03'];

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  pmmTest.setTimeout(Timeouts.THIRTY_MINUTES);
  await grafanaHelper.authorize();
});

pmmTest.describe('Sharded cluster', () => {
  pmmTest.afterEach(async ({ cliHelper, dashboard, mongoDbHelper }) => {
    const { current } = dashboard.mongo.backupDetails.pbmAgentVersions.versions;
    const restores = await Promise.allSettled([
      (async () => mongoDbHelper.setPbmVersion('rs102', current))(),
      (async () => mongoDbHelper.setPbmVersion('rs202', current))(),
      (async () =>
        cliHelper.execute('docker exec rs203 systemctl start pbm-agent pmm-agent').assertSuccess())(),
    ]);

    expect(
      restores.filter(({ status }) => status === 'rejected'),
      'restores that failed',
    ).toEqual([]);
  });

  pmmTest(
    'PMM-T3052 + PMM-T3058 - Verify the PBM agent versions section lists every PBM agent of a sharded cluster once with its version, Verify the PBM agent versions panels show their empty state for a cluster with no PBM agents @pmm-psmdb-sharding-integration',
    async ({ api, dashboard, mongoDbHelper, page, urlHelper }) => {
      const backupDetails = dashboard.mongo.backupDetails;
      const {
        agentsPanel,
        byVersionPanel,
        emptyPanels,
        notNewestPanel,
        rowName,
        rowTitles,
        status,
        versions,
      } = backupDetails.pbmAgentVersions;
      const services = await Promise.all(
        members.map(async (member) =>
          api.inventoryApi.getServiceDetailsByRegexAndParameters(`^${member}_`, { cluster, environment }),
        ),
      );
      const agents = members.map((member, index) => ({
        Cluster: cluster,
        Environment: environment,
        Host: `${member}:27017`,
        'PMM node': services[index].node_name,
        'PMM service': services[index].service_name,
        'Replica set': services[index].replication_set,
        Status: status.newest,
        Version: versions.current,
      }));

      await pmmTest.step('Open MongoDB Backup Details for a cluster that does not exist', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(backupDetails.url, {
            cluster: 'nonexistent',
            from: 'now-1h',
            to: 'now',
          }),
        );
        await dashboard.waitForDashboardToLoad();
        await expect(dashboard.builders.selectedVariableValues('Cluster')).toHaveText('nonexistent');
      });

      await pmmTest.step('Expand PBM agent versions and see each panel empty', async () => {
        await dashboard.loadAllPanels();

        for (const [panelName, text] of Object.entries(emptyPanels)) {
          await expect(dashboard.builders.panelContentByExactName(panelName)).toHaveText(text, {
            timeout: Timeouts.ONE_MINUTE,
          });
        }

        await expect(dashboard.builders.selectedVariableValues('Cluster')).toHaveText('nonexistent');
      });

      await pmmTest.step('Replace the cluster with the sharded cluster and see its agents', async () => {
        await dashboard.unselectVariableValue('Cluster');
        await dashboard.selectVariableValue('Cluster', cluster);
        await expect(dashboard.builders.selectedVariableValues('Cluster')).toHaveText(cluster);
        await dashboard.verifyBarChartBarsAfterRefresh(
          byVersionPanel,
          [{ Agents: '9', Version: versions.current }],
          Timeouts.FIVE_MINUTES,
        );
        await dashboard.verifyAllTableRowsAfterRefresh(agentsPanel, agents, Timeouts.ONE_MINUTE);
      });

      await pmmTest.step(
        'Open the environment and cluster: PBM agent versions is the last row, collapsed',
        async () => {
          await page.goto(
            urlHelper.buildUrlWithParameters(backupDetails.url, {
              cluster,
              environment,
              from: 'now-1h',
              to: 'now',
            }),
          );
          await dashboard.waitForDashboardToLoad();
          await expect
            .poll(async () => dashboard.collectTextsAcrossGridItems(dashboard.elements.rowTitles), {
              message: 'dashboard rows, top to bottom',
              timeout: Timeouts.THIRTY_SECONDS,
            })
            .toEqual(rowTitles);
          await expect(dashboard.builders.expandRowByName(rowName)).toBeVisible();
        },
      );

      await dashboard.loadAllPanels();
      await dashboard.verifyBarChartBarsAfterRefresh(
        byVersionPanel,
        [{ Agents: '9', Version: versions.current }],
        Timeouts.ONE_MINUTE,
      );
      await dashboard.verifyPanelTextAfterRefresh(notNewestPanel, '0', Timeouts.ONE_MINUTE);
      await dashboard.verifyAllTableRowsAfterRefresh(agentsPanel, agents, Timeouts.ONE_MINUTE);
      expect(mongoDbHelper.getPbmAgents('rscfg01'), 'pbm status').toEqual(
        Object.fromEntries(
          members.map((member) => [
            `${member}:27017`,
            expect.objectContaining({ agent: `v${versions.current}`, ok: true }),
          ]),
        ),
      );

      await pmmTest.step(
        'PMM service of rs102 opens its MongoDB Instance Summary for the same time range',
        async () => {
          const serviceName = services[members.indexOf('rs102')].service_name;

          await dashboard.builders.tableLink(agentsPanel, serviceName).click();
          await expect(page).toHaveURL(
            new RegExp(`mongodb-instance-summary\\?var-service_name=${serviceName}&from=now-1h&to=now`),
          );
          await expect(dashboard.builders.selectedVariableValues('Service Name')).toHaveText(serviceName);
        },
      );
    },
  );

  pmmTest(
    'PMM-T3053 - Verify a PBM agent downgraded to an older version gets its own bar and is listed first as Not the newest until it is upgraded back @pmm-psmdb-sharding-integration',
    async ({ dashboard, mongoDbHelper, page, urlHelper }) => {
      const backupDetails = dashboard.mongo.backupDetails;
      const { agentsPanel, byVersionPanel, columns, notNewestColor, notNewestPanel, status, versions } =
        backupDetails.pbmAgentVersions;
      const othersNewest = members
        .filter((member) => member !== 'rs102')
        .map((member) =>
          expect.objectContaining({
            Host: `${member}:27017`,
            Status: status.newest,
            Version: versions.current,
          }),
        );

      await pmmTest.step('Open PBM agent versions of the sharded cluster and see one version', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(backupDetails.url, {
            cluster,
            environment,
            from: 'now-1h',
            to: 'now',
          }),
        );
        await dashboard.loadAllPanels();
        await dashboard.verifyBarChartBarsAfterRefresh(
          byVersionPanel,
          [{ Agents: '9', Version: versions.current }],
          Timeouts.FIVE_MINUTES,
        );
        await dashboard.verifyPanelTextAfterRefresh(notNewestPanel, '0', Timeouts.ONE_MINUTE);
      });

      await pmmTest.step('Downgrade PBM on rs102 and see pbm status report it', async () => {
        mongoDbHelper.setPbmVersion('rs102', versions.older);
        await expect
          .poll(() => mongoDbHelper.getPbmAgents('rscfg01'), {
            message: 'pbm status',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual(
            Object.fromEntries(
              members.map((member) => [
                `${member}:27017`,
                expect.objectContaining({
                  agent: `v${member === 'rs102' ? versions.older : versions.current}`,
                  ok: true,
                }),
              ]),
            ),
          );
      });

      await dashboard.verifyBarChartBarsAfterRefresh(
        byVersionPanel,
        [
          { Agents: '8', Version: versions.current },
          { Agents: '1', Version: versions.older },
        ],
        Timeouts.FIVE_MINUTES,
      );

      await pmmTest.step('Not the newest shows 1 in orange', async () => {
        await dashboard.verifyPanelTextAfterRefresh(notNewestPanel, '1', Timeouts.ONE_MINUTE);
        await expect(dashboard.builders.statValue(notNewestPanel)).toHaveCSS('color', notNewestColor);
      });

      await dashboard.verifyAllTableRowsAfterRefresh(
        agentsPanel,
        [
          expect.objectContaining({ Host: 'rs102:27017', Status: status.notNewest, Version: versions.older }),
          ...othersNewest,
        ],
        Timeouts.ONE_MINUTE,
      );

      await pmmTest.step('Filter Version for the older version and see only rs102', async () => {
        await dashboard.filterTableColumn(agentsPanel, 'Version', versions.older);
        await expect
          .poll(async () => dashboard.getTableRows(agentsPanel), {
            message: `${agentsPanel} filtered by Version`,
          })
          .toEqual([expect.objectContaining({ Host: 'rs102:27017' })]);
      });

      await pmmTest.step('Filter Status for Not the newest instead and see only rs102', async () => {
        await dashboard.clearTableColumnFilter(agentsPanel, 'Version');
        await expect(dashboard.builders.tableRows(agentsPanel)).not.toHaveCount(1);
        await dashboard.filterTableColumn(agentsPanel, 'Status', status.notNewest);
        await expect
          .poll(async () => dashboard.getTableRows(agentsPanel), {
            message: `${agentsPanel} filtered by Status`,
          })
          .toEqual([expect.objectContaining({ Host: 'rs102:27017' })]);
      });

      await pmmTest.step(
        'Clear the Status filter and hover each cell of the first row: none offers a filter',
        async () => {
          await dashboard.clearTableColumnFilter(agentsPanel, 'Status');
          await expect(dashboard.builders.tableRows(agentsPanel)).not.toHaveCount(1);

          for (const [index, column] of columns.entries()) {
            await dashboard.builders.tableCell(agentsPanel, 0, index).hover();
            await expect(
              dashboard.builders.tableCellFilterActions(agentsPanel, 0, index),
              `${column} should offer no Filter for value or Filter out value`,
            ).toHaveCount(0);
          }

          await expect(page).not.toHaveURL(/var-Filters=/);
        },
      );

      await pmmTest.step('Upgrade rs102 back and see pbm status report it', async () => {
        mongoDbHelper.setPbmVersion('rs102', versions.current);
        await expect
          .poll(() => mongoDbHelper.getPbmAgents('rscfg01')['rs102:27017'], {
            message: 'pbm status of rs102',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual(expect.objectContaining({ agent: `v${versions.current}`, ok: true }));
      });

      await dashboard.verifyBarChartBarsAfterRefresh(
        byVersionPanel,
        [{ Agents: '9', Version: versions.current }],
        Timeouts.FIVE_MINUTES,
      );
      await dashboard.verifyPanelTextAfterRefresh(notNewestPanel, '0', Timeouts.ONE_MINUTE);
      await dashboard.verifyAllTableRowsAfterRefresh(
        agentsPanel,
        members.map((member) => expect.objectContaining({ Host: `${member}:27017`, Status: status.newest })),
        Timeouts.ONE_MINUTE,
      );
    },
  );

  pmmTest(
    'PMM-T3057 - Verify PBM agent versions are compared as numbers, so an agent on 2.10.0 is the newest and agents on 2.9.1 are Not the newest @pmm-psmdb-sharding-integration',
    async ({ dashboard, mongoDbHelper, page, urlHelper }) => {
      const backupDetails = dashboard.mongo.backupDetails;
      const { agentsPanel, byVersionPanel, notNewestPanel, status, versions } =
        backupDetails.pbmAgentVersions;

      await pmmTest.step('Open PBM agent versions of the sharded cluster and see one version', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(backupDetails.url, {
            cluster,
            environment,
            from: 'now-1h',
            to: 'now',
          }),
        );
        await dashboard.loadAllPanels();
        await dashboard.verifyBarChartBarsAfterRefresh(
          byVersionPanel,
          [{ Agents: '9', Version: versions.current }],
          Timeouts.FIVE_MINUTES,
        );
        await dashboard.verifyPanelTextAfterRefresh(notNewestPanel, '0', Timeouts.ONE_MINUTE);
      });

      await pmmTest.step('Upgrade PBM on rs202 and see pbm status report it', async () => {
        mongoDbHelper.setPbmVersion('rs202', versions.newer);
        await expect
          .poll(() => mongoDbHelper.getPbmAgents('rscfg01'), {
            message: 'pbm status',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual(
            Object.fromEntries(
              members.map((member) => [
                `${member}:27017`,
                expect.objectContaining({
                  agent: `v${member === 'rs202' ? versions.newer : versions.current}`,
                  ok: true,
                }),
              ]),
            ),
          );
      });

      await dashboard.verifyBarChartBarsAfterRefresh(
        byVersionPanel,
        [
          { Agents: '1', Version: versions.newer },
          { Agents: '8', Version: versions.current },
        ],
        Timeouts.FIVE_MINUTES,
      );
      await dashboard.verifyPanelTextAfterRefresh(notNewestPanel, '8', Timeouts.ONE_MINUTE);
      await dashboard.verifyAllTableRowsAfterRefresh(
        agentsPanel,
        [
          ...members
            .filter((member) => member !== 'rs202')
            .map((member) =>
              expect.objectContaining({
                Host: `${member}:27017`,
                Status: status.notNewest,
                Version: versions.current,
              }),
            ),
          expect.objectContaining({ Host: 'rs202:27017', Status: status.newest, Version: versions.newer }),
        ],
        Timeouts.ONE_MINUTE,
      );

      await pmmTest.step('Downgrade rs202 back and see pbm status report it', async () => {
        mongoDbHelper.setPbmVersion('rs202', versions.current);
        await expect
          .poll(() => mongoDbHelper.getPbmAgents('rscfg01')['rs202:27017'], {
            message: 'pbm status of rs202',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual(expect.objectContaining({ agent: `v${versions.current}`, ok: true }));
      });

      await dashboard.verifyBarChartBarsAfterRefresh(
        byVersionPanel,
        [{ Agents: '9', Version: versions.current }],
        Timeouts.FIVE_MINUTES,
      );
      await dashboard.verifyPanelTextAfterRefresh(notNewestPanel, '0', Timeouts.ONE_MINUTE);
    },
  );

  pmmTest(
    'PMM-T3059 - Verify a PBM agent with no registration is shown as Unknown, and an agent reported only through mongos is listed once without a PMM service @pmm-psmdb-sharding-integration',
    async ({ api, cliHelper, dashboard, mongoDbHelper, page, urlHelper }) => {
      pmmTest.setTimeout(Timeouts.SIXTY_MINUTES);

      const backupDetails = dashboard.mongo.backupDetails;
      const { agentsPanel, byVersionPanel, columns, notNewestPanel, status, unknownBackground, versions } =
        backupDetails.pbmAgentVersions;
      const failingAgents = backupDetails.failingAgents.panelName;
      const service = await api.inventoryApi.getServiceDetailsByRegexAndParameters('^rs203_', {
        cluster,
        environment,
      });
      const allNewest = (rs203: object) =>
        members.map((member) =>
          expect.objectContaining({
            Host: `${member}:27017`,
            Status: status.newest,
            Version: versions.current,
            ...(member === 'rs203' ? rs203 : {}),
          }),
        );

      await pmmTest.step(
        'Open PBM agent versions of the sharded cluster and see every agent Newest',
        async () => {
          await page.goto(
            urlHelper.buildUrlWithParameters(backupDetails.url, {
              cluster,
              environment,
              from: 'now-1h',
              to: 'now',
            }),
          );
          await dashboard.loadAllPanels();
          await dashboard.verifyBarChartBarsAfterRefresh(
            byVersionPanel,
            [{ Agents: '9', Version: versions.current }],
            Timeouts.FIVE_MINUTES,
          );
          await dashboard.verifyAllTableRowsAfterRefresh(agentsPanel, allNewest({}), Timeouts.ONE_MINUTE);
        },
      );

      await pmmTest.step(
        'Stop pbm-agent on rs203, remove its registration and see pbm status miss it',
        async () => {
          cliHelper.execute('docker exec rs203 systemctl stop pbm-agent').assertSuccess();
          expect(
            mongoDbHelper.evalAsRoot(
              'mongos',
              'db.getSiblingDB("admin").pbmAgents.deleteMany({ n: "rs203:27017" }).deletedCount',
            ),
            'registrations deleted',
          ).toEqual('1');
          await expect
            .poll(() => mongoDbHelper.getPbmAgents('rscfg01')['rs203:27017'], {
              message: 'pbm status of rs203',
              timeout: Timeouts.ONE_MINUTE,
            })
            .toEqual(expect.objectContaining({ agent: '', ok: false }));
        },
      );

      await dashboard.verifyBarChartBarsAfterRefresh(
        byVersionPanel,
        [
          { Agents: '8', Version: versions.current },
          { Agents: '1', Version: status.unknown },
        ],
        Timeouts.FIFTEEN_MINUTES,
      );
      await dashboard.verifyPanelTextAfterRefresh(notNewestPanel, '0', Timeouts.ONE_MINUTE);

      await pmmTest.step('PBM agents lists rs203 first as Unknown, in grey', async () => {
        await dashboard.verifyAllTableRowsAfterRefresh(
          agentsPanel,
          [
            expect.objectContaining({ Host: 'rs203:27017', Status: status.unknown, Version: status.unknown }),
            ...allNewest({}).filter((_, index) => members[index] !== 'rs203'),
          ],
          Timeouts.ONE_MINUTE,
        );
        await expect(dashboard.builders.tableCell(agentsPanel, 0, columns.indexOf('Status'))).toHaveCSS(
          'background-image',
          unknownBackground,
        );
      });

      await dashboard.verifyAllTableRowsAfterRefresh(
        failingAgents,
        expect.arrayContaining([expect.objectContaining({ Host: 'rs203:27017', Status: 'FAIL' })]),
        Timeouts.ONE_MINUTE,
      );

      await pmmTest.step('Start pbm-agent on rs203 and see it Newest again', async () => {
        cliHelper.execute('docker exec rs203 systemctl start pbm-agent').assertSuccess();
        await expect
          .poll(() => mongoDbHelper.getPbmAgents('rscfg01')['rs203:27017'], {
            message: 'pbm status of rs203',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual(expect.objectContaining({ agent: `v${versions.current}`, ok: true }));
        await dashboard.verifyBarChartBarsAfterRefresh(
          byVersionPanel,
          [{ Agents: '9', Version: versions.current }],
          Timeouts.FIVE_MINUTES,
        );
        await dashboard.verifyAllTableRowsAfterRefresh(agentsPanel, allNewest({}), Timeouts.ONE_MINUTE);
      });

      await pmmTest.step(
        'Stop pmm-agent on rs203 and see its agent once, from mongos, with no PMM service',
        async () => {
          cliHelper.execute('docker exec rs203 systemctl stop pmm-agent').assertSuccess();
          await dashboard.verifyAllTableRowsAfterRefresh(
            agentsPanel,
            allNewest({ 'PMM node': '', 'PMM service': '' }),
            Timeouts.TEN_MINUTES,
          );
          await dashboard.verifyBarChartBarsAfterRefresh(
            byVersionPanel,
            [{ Agents: '9', Version: versions.current }],
            Timeouts.ONE_MINUTE,
          );
          await dashboard.verifyPanelTextAfterRefresh(notNewestPanel, '0', Timeouts.ONE_MINUTE);
        },
      );

      await pmmTest.step('Start pmm-agent on rs203 and see its PMM service and node again', async () => {
        cliHelper.execute('docker exec rs203 systemctl start pmm-agent').assertSuccess();
        await dashboard.verifyAllTableRowsAfterRefresh(
          agentsPanel,
          allNewest({ 'PMM node': service.node_name, 'PMM service': service.service_name }),
          Timeouts.FIVE_MINUTES,
        );
      });
    },
  );
});

pmmTest(
  "PMM-T3060 - Verify the arbiter of a PSA replica set isn't counted as a PBM agent @pmm-psmdb-integration",
  async ({ api, dashboard, mongoDbHelper, page, urlHelper }) => {
    const backupDetails = dashboard.mongo.backupDetails;
    const { agentsPanel, byVersionPanel, notNewestPanel, status, versions } = backupDetails.pbmAgentVersions;
    const psa = { cluster: 'replicaset', environment: 'psmdb-dev' };
    const dataMembers = ['rs101', 'rs102'];
    const services = await Promise.all(
      dataMembers.map(async (member) =>
        api.inventoryApi.getServiceDetailsByRegexAndParameters(`^${member}_`, psa),
      ),
    );

    await pmmTest.step('Open PBM agent versions of the PSA replica set', async () => {
      await page.goto(
        urlHelper.buildUrlWithParameters(backupDetails.url, { ...psa, from: 'now-1h', to: 'now' }),
      );
      await dashboard.loadAllPanels();
    });

    await dashboard.verifyBarChartBarsAfterRefresh(
      byVersionPanel,
      [{ Agents: '2', Version: versions.current }],
      Timeouts.FIVE_MINUTES,
    );
    await dashboard.verifyPanelTextAfterRefresh(notNewestPanel, '0', Timeouts.ONE_MINUTE);
    await dashboard.verifyAllTableRowsAfterRefresh(
      agentsPanel,
      dataMembers.map((member, index) => ({
        Cluster: psa.cluster,
        Environment: psa.environment,
        Host: `${member}:27017`,
        'PMM node': services[index].node_name,
        'PMM service': services[index].service_name,
        'Replica set': 'rs',
        Status: status.newest,
        Version: versions.current,
      })),
      Timeouts.ONE_MINUTE,
    );
    expect(mongoDbHelper.getPbmAgents('rs101'), 'pbm status').toEqual({
      'rs101:27017': expect.objectContaining({ agent: `v${versions.current}`, ok: true }),
      'rs102:27017': expect.objectContaining({ agent: `v${versions.current}`, ok: true }),
      'rs103:27017': expect.objectContaining({ agent: '', role: 'A' }),
    });
  },
);

import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';

pmmTest.describe('MongoDB replica set filter and Environment', () => {
  pmmTest.beforeEach(async ({ api, grafanaHelper }) => {
    for (const service of await api.inventoryApi.getServiceNamesByRegex('^(rs10[1-3]_|pcsm-tgt-)')) {
      await api.grafanaApi.waitForMetric(`mongodb_up{service_name="${service}"}`, Timeouts.TWO_MINUTES);
    }

    await grafanaHelper.authorize();
  });

  pmmTest(
    "Verify the Replication Set filter on MongoDB Collections Overview lists only the selected environment's replica sets, and every one for All @pmm-pcsm-psmdb-integration",
    async ({ dashboard, page, urlHelper }) => {
      const { url } = dashboard.mongo.collectionsOverview;

      await pmmTest.step('Select Environment psmdb-dev: Replication Set lists only rs', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(url, {
            cluster: '$__all',
            environment: 'psmdb-dev',
            from: 'now-15m',
            to: 'now',
          }),
        );
        await dashboard.waitForDashboardToLoad();
        await expect
          .poll(() => dashboard.getVariableValues('Replication Set'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(['All', 'rs']);
      });

      await pmmTest.step('Select rs: MongoDB Node lists only its members', async () => {
        await dashboard.selectVariableValue('Replication Set', 'rs');
        await expect
          .poll(() => dashboard.getVariableValues('MongoDB Node'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual([
            expect.stringMatching(/^rs101/),
            expect.stringMatching(/^rs102/),
            expect.stringMatching(/^rs103/),
          ]);
      });

      await pmmTest.step('Select Environment All: Replication Set lists every replica set', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(url, {
            cluster: '$__all',
            environment: '$__all',
            from: 'now-15m',
            to: 'now',
          }),
        );
        await dashboard.waitForDashboardToLoad();
        await expect
          .poll(() => dashboard.getVariableValues('Replication Set'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(expect.arrayContaining(['All', 'rs', 'rs-tgt']));
      });
    },
  );

  pmmTest(
    "Verify the Replication Set filter on MongoDB Unused Indexes lists only the selected environment's replica sets, and every one for All @pmm-pcsm-psmdb-integration",
    async ({ dashboard, page, urlHelper }) => {
      const { url } = dashboard.mongo.unusedIndexes;

      await pmmTest.step('Select Environment psmdb-dev: Replication Set lists only rs', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(url, {
            cluster: '$__all',
            environment: 'psmdb-dev',
            from: 'now-15m',
            to: 'now',
          }),
        );
        await dashboard.waitForDashboardToLoad();
        await expect
          .poll(() => dashboard.getVariableValues('Replication Set'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(['All', 'rs']);
      });

      await pmmTest.step('Select rs: MongoDB Node lists only its members', async () => {
        await dashboard.selectVariableValue('Replication Set', 'rs');
        await expect
          .poll(() => dashboard.getVariableValues('MongoDB Node'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual([
            'All',
            expect.stringMatching(/^rs101/),
            expect.stringMatching(/^rs102/),
            expect.stringMatching(/^rs103/),
          ]);
      });

      await pmmTest.step('Select Environment All: Replication Set lists every replica set', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(url, {
            cluster: '$__all',
            environment: '$__all',
            from: 'now-15m',
            to: 'now',
          }),
        );
        await dashboard.waitForDashboardToLoad();
        await expect
          .poll(() => dashboard.getVariableValues('Replication Set'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(expect.arrayContaining(['All', 'rs', 'rs-tgt']));
      });
    },
  );

  pmmTest(
    "Verify the Replica Set filter on MongoDB Oplog Details lists only the selected environment's replica sets, and every one for All @pmm-pcsm-psmdb-integration",
    async ({ dashboard, page, urlHelper }) => {
      const { url } = dashboard.mongo.oplogDetails;

      await pmmTest.step('Select Environment psmdb-dev: Replica Set lists only rs', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(url, { environment: 'psmdb-dev', from: 'now-15m', to: 'now' }),
        );
        await dashboard.waitForDashboardToLoad();
        await expect
          .poll(() => dashboard.getVariableValues('Replica Set'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(['All', 'rs']);
      });

      await pmmTest.step('Select rs: MongoDB Node lists only its members', async () => {
        await dashboard.selectVariableValue('Replica Set', 'rs');
        await expect
          .poll(() => dashboard.getVariableValues('MongoDB Node'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual([
            expect.stringMatching(/^rs101/),
            expect.stringMatching(/^rs102/),
            expect.stringMatching(/^rs103/),
          ]);
      });

      await pmmTest.step('Select Environment All: Replica Set lists every replica set', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(url, {
            cluster: ['replicaset', 'rs-tgt'],
            environment: '$__all',
            from: 'now-15m',
            to: 'now',
          }),
        );
        await dashboard.waitForDashboardToLoad();
        await expect
          .poll(() => dashboard.getVariableValues('Replica Set'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(expect.arrayContaining(['All', 'rs', 'rs-tgt']));
      });
    },
  );

  pmmTest(
    "PMM-T3031 - Verify the Environment filter on MongoDB Instance Summary lists only the selected environment's clusters and services @pmm-pcsm-psmdb-integration",
    async ({ api, dashboard, page, urlHelper }) => {
      const replicaSetServices = await api.inventoryApi.getServiceNamesByEnvironment('psmdb-dev');

      expect(replicaSetServices, 'the replica set adds three services').toHaveLength(3);
      await page.goto(
        urlHelper.buildUrlWithParameters(dashboard.mongo.instanceSummary.url, { from: 'now-15m', to: 'now' }),
      );
      await dashboard.verifyEnvironmentFilterPosition(dashboard.mongo.instanceSummary.title, 'Cluster');
      await expect
        .poll(() => dashboard.getVariableValues('Environment'), { timeout: Timeouts.ONE_MINUTE })
        .toEqual(['All', 'pcsm-dev', 'psmdb-dev']);

      await pmmTest.step('Select psmdb-dev: Cluster and Service Name list only the replica set', async () => {
        await dashboard.selectVariableValue('Environment', 'psmdb-dev');
        await expect
          .poll(() => dashboard.getVariableValues('Cluster'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(['All', 'replicaset']);
        await expect
          .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(replicaSetServices);
      });

      await pmmTest.step('Select only pcsm-dev: Cluster lists only the PCSM target', async () => {
        await dashboard.selectVariableValue('Environment', 'All');
        await dashboard.selectVariableValue('Environment', 'pcsm-dev');
        await expect
          .poll(() => dashboard.getVariableValues('Cluster'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(['All', 'rs-tgt']);
      });

      await pmmTest.step('Set Environment to All: Cluster lists both clusters', async () => {
        await dashboard.selectVariableValue('Environment', 'All');
        await expect
          .poll(() => dashboard.getVariableValues('Cluster'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(['All', 'replicaset', 'rs-tgt']);
      });
    },
  );

  pmmTest(
    "PMM-T3031 - Verify the Environment filter on MongoDB MMAPv1 Details lists only the selected environment's clusters @pmm-pcsm-psmdb-integration",
    async ({ dashboard, page, urlHelper }) => {
      await page.goto(
        urlHelper.buildUrlWithParameters(dashboard.mongo.mmapv1Details.url, { from: 'now-15m', to: 'now' }),
      );
      await dashboard.verifyEnvironmentFilterPosition(dashboard.mongo.mmapv1Details.title, 'Cluster');

      await pmmTest.step('Select psmdb-dev: Cluster lists only the replica set', async () => {
        await dashboard.selectVariableValue('Environment', 'psmdb-dev');
        await expect
          .poll(() => dashboard.getVariableValues('Cluster'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(['All', 'replicaset']);
      });

      await pmmTest.step('Set Environment to All: Cluster lists both clusters', async () => {
        await dashboard.selectVariableValue('Environment', 'All');
        await expect
          .poll(() => dashboard.getVariableValues('Cluster'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(['All', 'replicaset', 'rs-tgt']);
      });
    },
  );
});

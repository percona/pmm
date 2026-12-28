import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';

pmmTest.describe('MongoDB replica set filter and Environment', () => {
  pmmTest.beforeEach(async ({ grafanaHelper }) => {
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
});

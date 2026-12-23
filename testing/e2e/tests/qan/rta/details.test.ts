import pmmTest from '@fixtures/pmmTest';
import { Timeouts } from '@helpers/timeouts';
import { expect } from '@playwright/test';

pmmTest.beforeEach(async ({ api, grafanaHelper, page, queryAnalytics }) => {
  await grafanaHelper.authorize();

  const service = await api.inventoryApi.getServiceDetailsByRegex('^rs101_');

  await api.realTimeAnalyticsApi.startRealTimeAnalytics(service.service_id);
  await page.goto(queryAnalytics.rta.getUrlWithServices([service.service_id]));
});

pmmTest(
  'PMM-T2192 verify user is able to open query details @rta',
  async ({ mongoDbHelper, queryAnalytics }) => {
    const queryLabel = 'rta-details-view';

    await pmmTest.step('Simulate long running query', async () => {
      await mongoDbHelper.ensureCollectionHasDocuments('test', 'admin', 6);
      void mongoDbHelper.simulateLongRunningQuery({
        delayMs: Timeouts.THIRTY_SECONDS,
        queryLabel,
      });

      await expect(queryAnalytics.rta.builders.rowByQueryText(queryLabel)).toBeVisible({
        timeout: Timeouts.TEN_SECONDS,
      });
    });

    await pmmTest.step('Pause RTA and filter query list', async () => {
      await queryAnalytics.rta.buttons.pauseRealTimeAnalytics.click();
      await queryAnalytics.rta.filterQueriesByText(queryLabel);
    });

    const operationId = await queryAnalytics.rta.getOperationIdByRow('1');

    await pmmTest.step('Open query details and verify selected query data', async () => {
      await queryAnalytics.rta.openDetailsForRow('1');

      await expect(queryAnalytics.rta.elements.detailsOperationId).toHaveText(operationId);
      await expect(queryAnalytics.rta.builders.detailsPaneCodeByText(queryLabel)).toBeVisible();
      await expect(queryAnalytics.rta.buttons.detailsPreviousQuery).toBeVisible();
      await expect(queryAnalytics.rta.buttons.detailsNextQuery).toBeVisible();
    });

    await pmmTest.step('Close details pane', async () => {
      await queryAnalytics.rta.buttons.closeDetailsPane.click();
      await expect(queryAnalytics.rta.elements.detailsPane).toBeHidden();
    });
  },
);

pmmTest(
  'PMM-T2230 Verify RTA query details arrow navigation respects filters @rta',
  async ({ mongoDbHelper, page, queryAnalytics }) => {
    const filteredQueryLabel = 'rta-details-filtered';
    const queryLabels = [`${filteredQueryLabel}-1`, `${filteredQueryLabel}-2`, `${filteredQueryLabel}-3`];

    await pmmTest.step('Simulate filtered and unfiltered long running queries', async () => {
      await mongoDbHelper.ensureCollectionHasDocuments('test', 'admin', 6);

      for (const queryLabel of [...queryLabels, 'rta-details-not-filtered']) {
        void mongoDbHelper.simulateLongRunningQuery({
          delayMs: Timeouts.THIRTY_SECONDS,
          queryLabel,
        });

        // eslint-disable-next-line playwright/no-wait-for-timeout -- stagger query start time for predictable row order
        await page.waitForTimeout(500);
      }

      await expect(queryAnalytics.rta.builders.rowByQueryText(filteredQueryLabel)).toHaveCount(3, {
        timeout: Timeouts.TEN_SECONDS,
      });
    });

    await pmmTest.step('Pause RTA and filter queries by partial query text', async () => {
      await queryAnalytics.rta.buttons.pauseRealTimeAnalytics.click();
      await queryAnalytics.rta.filterQueriesByText(filteredQueryLabel);

      await expect(queryAnalytics.rta.builders.rowByQueryText(filteredQueryLabel)).toHaveCount(3);
      await expect(queryAnalytics.rta.builders.rowByQueryText('rta-details-not-filtered')).toHaveCount(0);
    });

    const firstQueryOperationId = await queryAnalytics.rta.getOperationIdByRow('1');
    const secondQueryOperationId = await queryAnalytics.rta.getOperationIdByRow('2');
    const thirdQueryOperationId = await queryAnalytics.rta.getOperationIdByRow('3');

    await pmmTest.step('Open details for the first filtered query', async () => {
      await queryAnalytics.rta.openDetailsForRow('1');

      await expect(queryAnalytics.rta.buttons.detailsPreviousQuery).toBeDisabled();
      await expect(queryAnalytics.rta.elements.detailsOperationId).toHaveText(firstQueryOperationId);
      await expect(queryAnalytics.rta.builders.detailsPaneCodeByText(filteredQueryLabel)).toBeVisible();
    });

    await pmmTest.step('Navigate forward only through filtered queries', async () => {
      await queryAnalytics.rta.buttons.detailsNextQuery.click();
      await expect(queryAnalytics.rta.elements.detailsOperationId).toHaveText(secondQueryOperationId);
      await expect(queryAnalytics.rta.builders.detailsPaneCodeByText(filteredQueryLabel)).toBeVisible();

      await queryAnalytics.rta.buttons.detailsNextQuery.click();
      await expect(queryAnalytics.rta.elements.detailsOperationId).toHaveText(thirdQueryOperationId);
      await expect(queryAnalytics.rta.builders.detailsPaneCodeByText(filteredQueryLabel)).toBeVisible();
      await expect(queryAnalytics.rta.buttons.detailsNextQuery).toBeDisabled();
    });

    await pmmTest.step('Navigate backward through filtered queries', async () => {
      await queryAnalytics.rta.buttons.detailsPreviousQuery.click();

      await expect(queryAnalytics.rta.elements.detailsOperationId).toHaveText(secondQueryOperationId);
      await expect(queryAnalytics.rta.builders.detailsPaneCodeByText(filteredQueryLabel)).toBeVisible();
    });
  },
);

pmmTest.describe(() => {
  const collectionName = 'rta_details_auto_refresh';

  pmmTest.afterEach(async ({ mongoDbHelper }) => {
    await mongoDbHelper.dropCollection('admin', collectionName);
  });

  pmmTest(
    'PMM-T2969 - Verify closing Real-Time Analytics query details restores the earlier auto-refresh state and Escape alone does not change it @rta',
    async ({ mongoDbHelper, page, queryAnalytics }) => {
      const labelPrefix = `rta-details-auto-refresh-${Date.now()}`;
      const firstQuery = `${labelPrefix}-1`;
      const secondQuery = `${labelPrefix}-2`;

      await pmmTest.step('Start two labelled long-running queries, the first one earlier', async () => {
        for (const queryLabel of [firstQuery, secondQuery]) {
          void mongoDbHelper.simulateLongRunningQuery({
            collectionName,
            delayMs: Timeouts.FIVE_MINUTES,
            queryLabel,
          });

          await expect(queryAnalytics.rta.builders.rowByQueryText(queryLabel)).toBeVisible({
            timeout: Timeouts.TEN_SECONDS,
          });
        }

        await queryAnalytics.rta.verifyAutoRefreshState('running');
      });

      await pmmTest.step('Filter by the label prefix and verify the row order', async () => {
        await queryAnalytics.rta.filterQueriesByText(labelPrefix);

        await expect(queryAnalytics.rta.elements.realTimeTableRow).toHaveCount(2);
        await expect(queryAnalytics.rta.builders.queryByRowIndex('1')).toContainText(firstQuery);
        await expect(queryAnalytics.rta.builders.queryByRowIndex('2')).toContainText(secondQuery);
      });

      await pmmTest.step('Close details after Next and Previous and verify refresh resumes', async () => {
        await queryAnalytics.rta.openDetailsForRow('1');
        await expect(queryAnalytics.rta.elements.detailsQueryText).toContainText(firstQuery);
        await queryAnalytics.rta.buttons.detailsNextQuery.click();
        await expect(queryAnalytics.rta.elements.detailsQueryText).toContainText(secondQuery);
        await queryAnalytics.rta.buttons.detailsPreviousQuery.click();
        await expect(queryAnalytics.rta.elements.detailsQueryText).toContainText(firstQuery);

        await queryAnalytics.rta.buttons.closeDetailsPane.click();
        await expect(queryAnalytics.rta.elements.detailsPane).toBeHidden();
        await queryAnalytics.rta.verifyAutoRefreshState('running');
        await queryAnalytics.rta.verifyElapsedTimeIncreases(firstQuery);
      });

      await pmmTest.step('Press Escape after Previous and verify auto-refresh resumes', async () => {
        await queryAnalytics.rta.openDetailsForRow('2');
        await expect(queryAnalytics.rta.elements.detailsQueryText).toContainText(secondQuery);
        await queryAnalytics.rta.buttons.detailsPreviousQuery.click();
        await expect(queryAnalytics.rta.elements.detailsQueryText).toContainText(firstQuery);

        await page.keyboard.press('Escape');
        await expect(queryAnalytics.rta.elements.detailsPane).toBeHidden();
        await queryAnalytics.rta.verifyAutoRefreshState('running');
        await queryAnalytics.rta.verifyElapsedTimeIncreases(secondQuery);
      });

      await pmmTest.step('Close details without the arrows and verify refresh stays on', async () => {
        await queryAnalytics.rta.openDetailsForRow('1');
        await expect(queryAnalytics.rta.elements.detailsQueryText).toContainText(firstQuery);

        await queryAnalytics.rta.buttons.closeDetailsPane.click();
        await expect(queryAnalytics.rta.elements.detailsPane).toBeHidden();
        await queryAnalytics.rta.verifyAutoRefreshState('running');
      });

      await pmmTest.step('Pause auto-refresh and verify Escape does not resume it', async () => {
        await queryAnalytics.rta.buttons.pauseRealTimeAnalytics.click();
        await queryAnalytics.rta.verifyAutoRefreshState('paused');

        await page.keyboard.press('Escape');
        await queryAnalytics.rta.verifyAutoRefreshState('paused');
        await queryAnalytics.rta.verifyElapsedTimeUnchanged(firstQuery);
      });

      await pmmTest.step('Close details after Next and verify auto-refresh stays paused', async () => {
        await queryAnalytics.rta.openDetailsForRow('1');
        await expect(queryAnalytics.rta.elements.detailsQueryText).toContainText(firstQuery);
        await queryAnalytics.rta.buttons.detailsNextQuery.click();
        await expect(queryAnalytics.rta.elements.detailsQueryText).toContainText(secondQuery);

        await queryAnalytics.rta.buttons.closeDetailsPane.click();
        await expect(queryAnalytics.rta.elements.detailsPane).toBeHidden();
        await queryAnalytics.rta.verifyAutoRefreshState('paused');
      });

      await pmmTest.step('Resume auto-refresh and verify Escape does not pause it', async () => {
        await queryAnalytics.rta.buttons.resumeRealTimeAnalytics.click();
        await queryAnalytics.rta.verifyAutoRefreshState('running');

        await page.keyboard.press('Escape');
        await queryAnalytics.rta.verifyAutoRefreshState('running');
        await queryAnalytics.rta.verifyElapsedTimeIncreases(firstQuery);
      });
    },
  );
});

import ServerApi from '@api/server.api';
import pmmTest from '@fixtures/pmmTest';
import { Timeouts } from '@helpers/timeouts';
import { getServerVersion, serverVersionBelow } from '@helpers/version.helper';
import { ServiceType } from '@interfaces/inventory';
import { expect } from '@playwright/test';
import { auroraInstanceId, auroraMysql } from '@testdata/remoteInstances';

const auroraServiceName = 'aurora3-mysql-t1295';

pmmTest.describe.configure({ mode: 'serial' });

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorize();
});

pmmTest.afterAll(async ({ api }) => {
  await api.inventoryApi.removeNodesByName([auroraServiceName]);
});

pmmTest(
  `PMM-T1295 - Verify adding Aurora MySQL remote instance @instances | ${auroraServiceName}`,
  async ({ api, page, servicesPage }) => {
    await api.inventoryApi.removeNodesByName([auroraInstanceId, auroraServiceName]);
    await api.remoteInstanceApi.addRemoteInstance({
      rds: {
        ...auroraMysql.rds,
        node_name: auroraServiceName,
        service_name: auroraServiceName,
      },
    });
    await page.goto(servicesPage.url);
    await expect(servicesPage.builders.serviceRow(auroraServiceName)).toBeVisible({
      timeout: Timeouts.THIRTY_SECONDS,
    });
    await api.inventoryApi.getServiceDetailsByRegexAndParameters(`^${auroraServiceName}$`, {
      service_type: ServiceType.mysql,
    });
    await expect
      .poll(() => api.inventoryApi.verifyAgentsAreRunning(auroraServiceName), {
        message: `One or more agents are not running for ${auroraServiceName}`,
        timeout: Timeouts.TWO_MINUTES + Timeouts.ONE_MINUTE,
      })
      .toBe(true);
  },
);

pmmTest(
  `PMM-T1295 - Verify Aurora MySQL instance metrics @instances | ${auroraServiceName}`,
  async ({ api }) => {
    for (const metric of [
      'mysql_global_status_max_used_connections',
      'mysql_global_status_auroradb_commit_latency',
    ]) {
      await api.grafanaApi.waitForMetric(
        `${metric}{service_name="${auroraServiceName}"}`,
        Timeouts.TWO_MINUTES + Timeouts.TEN_SECONDS,
        'now-5m',
      );
    }
  },
);

pmmTest(
  `PMM-T1295 - Verify MySQL Amazon Aurora Details @instances | ${auroraServiceName}`,
  async ({ dashboard, page, request, urlHelper }) => {
    const auroraDetails = dashboard.mysql.mysqlAmazonAuroraDetails;
    const { minPmmVersion, panels } = auroraDetails.extendedMetrics;
    const version = await getServerVersion(new ServerApi(request));

    await page.goto(
      urlHelper.buildUrlWithParameters(auroraDetails.url, {
        from: 'now-5m',
        serviceName: auroraServiceName,
        to: 'now',
      }),
    );
    await dashboard.verifyAllPanelsHaveData(auroraDetails.noDataMetrics, Timeouts.FIVE_MINUTES);
    await dashboard.verifyMetricsPresent(
      serverVersionBelow(version, minPmmVersion)
        ? auroraDetails.metrics
        : [...auroraDetails.metrics, ...panels],
    );
  },
);

pmmTest(
  `PMM-T1295 - Verify dashboard after Aurora MySQL instance is added @instances | ${auroraServiceName}`,
  async ({ dashboard, urlHelper }) => {
    await dashboard.verifyNoDataPanelsAtMost(
      urlHelper.buildUrlWithParameters(dashboard.mysql.mysqlInstanceOverview.url, {
        from: 'now-5m',
        serviceName: auroraServiceName,
        to: 'now',
      }),
      9,
    );
  },
);

pmmTest(
  `PMM-T1295 - Verify QAN after Aurora MySQL instance is added @instances | ${auroraServiceName}`,
  async ({ qanStoredMetrics, urlHelper }) => {
    await expect(async () => {
      await qanStoredMetrics.openFilteredByService(
        urlHelper.buildUrlWithParameters(qanStoredMetrics.url, { from: 'now-5m', to: 'now' }),
        auroraServiceName,
      );
      expect(
        await qanStoredMetrics.getQueryCount(),
        `The queries for service ${auroraServiceName} instance do NOT exist, check QAN Data`,
      ).toBeGreaterThan(0);
    }).toPass({ intervals: [Timeouts.TEN_SECONDS], timeout: Timeouts.TWO_MINUTES });
  },
);

import QanApi from '@api/qan.api';
import pmmTest from '@fixtures/pmmTest';
import { Timeouts } from '@helpers/timeouts';
import { ServiceType } from '@interfaces/inventory';
import { expect } from '@playwright/test';
import { auroraPostgresqlInstances, awsCredentials } from '@testdata/remoteInstances';

pmmTest.describe.configure({ mode: 'serial' });

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorize();
});

pmmTest.afterAll(async ({ api }) => {
  await api.inventoryApi.removeNodesByName(auroraPostgresqlInstances.map(({ serviceName }) => serviceName));
});

for (const instance of auroraPostgresqlInstances) {
  pmmTest(
    `PMM-T2010 - Verify adding Aurora PostgreSQL RDS with specified auto-discovery limit @aws @instances | ${instance.serviceName}`,
    async ({ addInstancePage, api, page, servicesPage }) => {
      await api.inventoryApi.removeNodesByName([instance.instanceId, instance.serviceName]);
      await page.goto(addInstancePage.url);
      await addInstancePage.openDiscoveredRdsInstance(awsCredentials, instance.instanceId);
      await expect(addInstancePage.inputs.username).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await expect(addInstancePage.inputs.serviceName).toHaveValue(instance.instanceId);
      await addInstancePage.fillRdsInstanceForm(instance);

      await pmmTest.step('Add the instance with auto-discovery limit 1', async () => {
        await addInstancePage.setAutoDiscoveryLimit('1');
        await addInstancePage.buttons.skipTlsVerify.check({ timeout: Timeouts.THIRTY_SECONDS });
        expect((await addInstancePage.addService()).status()).toEqual(200);
        await expect(servicesPage.builders.serviceRow(instance.serviceName)).toBeVisible({
          timeout: Timeouts.THIRTY_SECONDS,
        });
      });
    },
  );
}

for (const { serviceName } of auroraPostgresqlInstances) {
  pmmTest(
    `PMM-T2010 - Verify Aurora PostgreSQL RDS with specified auto-discovery limit @aws @instances | ${serviceName}`,
    async ({ agentsPage, api, page }) => {
      const { service_id } = await api.inventoryApi.getServiceDetailsByRegexAndParameters(
        `^${serviceName}$`,
        { service_type: ServiceType.postgresql },
      );

      await page.goto(agentsPage.serviceAgentsUrl(service_id));
      await agentsPage.verifyAgentDetailsLabel('PostgreSQL exporter', 'auto_discovery_limit=1');
    },
  );
}

for (const { serviceName } of auroraPostgresqlInstances) {
  pmmTest(
    `PMM-T2010 - Verify Dashboard for Aurora Postgres RDS added via UI @aws @instances | ${serviceName}`,
    async ({ api, dashboard, urlHelper }) => {
      await expect
        .poll(async () => (await api.qanApi.getQueryIds(serviceName, '', QanApi.period(5 / 60))).length, {
          message: `QAN has no data for ${serviceName}`,
          timeout: Timeouts.TWO_MINUTES + Timeouts.ONE_MINUTE,
        })
        .toBeGreaterThan(0);
      await dashboard.verifyNoDataPanelsAtMost(
        urlHelper.buildUrlWithParameters(dashboard.postgresql.postgresqlInstancesOverview.url, {
          from: 'now-5m',
          serviceName,
          to: 'now',
        }),
        0,
      );
    },
  );
}

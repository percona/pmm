import pmmTest from '@fixtures/pmmTest';
import { Timeouts } from '@helpers/timeouts';
import { ServiceType } from '@interfaces/inventory';
import { expect } from '@playwright/test';
import { azureCredentials, azureDatabases } from '@testdata/remoteInstances';

const azureServices = (
  [
    [azureDatabases[0], 'azure-mysql-t744', ServiceType.mysql],
    [azureDatabases[1], 'azure-postgresql-t744', ServiceType.postgresql],
  ] as const
).map(([database, serviceName, serviceType]) => ({
  ...database,
  environment: `${serviceName} environment`,
  serviceName,
  serviceType,
}));
const [azureMysql] = azureServices;
const azureNodeNames = azureServices.map(({ serviceName }) => serviceName);
let azureDiscoverEnabled: boolean;

pmmTest.describe.configure({ mode: 'serial' });

pmmTest.beforeAll(async ({ api }) => {
  ({ azurediscover_enabled: azureDiscoverEnabled } = (await api.settingsApi.getSettings()).settings);
  await api.inventoryApi.removeNodesByName(azureNodeNames);
});

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorize();
});

pmmTest.afterAll(async ({ api }) => {
  await api.inventoryApi.removeNodesByName(azureNodeNames);
  await api.settingsApi.changeSettings({ enable_azurediscover: azureDiscoverEnabled });
});

for (const database of azureServices) {
  pmmTest(
    `PMM-T744 + PMM-T746 + PMM-T748 - Verify adding monitoring for Azure @instances | ${database.serviceName}`,
    async ({ addInstancePage, api, page, servicesPage }) => {
      await api.settingsApi.changeSettings({ enable_azurediscover: true });
      await page.goto(addInstancePage.url);
      await addInstancePage.openDiscoveredAzureInstance(azureCredentials, database.instanceToMonitor);
      await expect(addInstancePage.inputs.username).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await addInstancePage.selectNode('pmm-server');
      await addInstancePage.fillDiscoveredInstanceFields(database);
      expect((await addInstancePage.addService()).status()).toEqual(200);
      await expect(servicesPage.builders.serviceRow(database.serviceName)).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await api.inventoryApi.getServiceDetailsByRegexAndParameters(`^${database.serviceName}$`, {
        service_type: database.serviceType,
      });
      await expect
        .poll(() => api.inventoryApi.verifyAgentsAreRunning(database.serviceName), {
          message: `One or more agents are not running for ${database.serviceName}`,
          timeout: Timeouts.TWO_MINUTES + Timeouts.ONE_MINUTE,
        })
        .toBe(true);
    },
  );
}

for (const metric of ['azure_memory_percent_average', 'mysql_global_status_max_used_connections']) {
  pmmTest(
    `PMM-T743 - Check metrics from exporters are hitting PMM Server @instances | ${metric}`,
    async ({ api }) => {
      const { service_id } = await api.inventoryApi.getServiceDetailsByRegexAndParameters(
        `^${azureMysql.serviceName}$`,
        { service_type: azureMysql.serviceType },
      );

      await api.grafanaApi.waitForMetric(
        `${metric}{service_id="${service_id}"}`,
        Timeouts.ONE_MINUTE + Timeouts.THIRTY_SECONDS,
        'now-5m',
      );
    },
  );
}

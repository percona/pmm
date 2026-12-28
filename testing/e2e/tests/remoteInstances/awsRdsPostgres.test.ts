import pmmTest from '@fixtures/pmmTest';
import { Timeouts } from '@helpers/timeouts';
import { ServiceType } from '@interfaces/inventory';
import { expect } from '@playwright/test';
import { awsCredentials, rdsPostgresqlInstances } from '@testdata/remoteInstances';

const rdsPostgresql16 = rdsPostgresqlInstances[2];

pmmTest.describe.configure({ mode: 'default' });

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorize();
});

pmmTest.afterAll(async ({ api }) => {
  await api.inventoryApi.removeNodesByName(rdsPostgresqlInstances.map(({ serviceName }) => serviceName));
});

for (const instance of rdsPostgresqlInstances) {
  pmmTest(
    `PMM-T1831 - Verify adding AWS RDS PostgreSQL with specified auto-discovery limit @aws @instances | ${instance.serviceName}`,
    async ({ addInstancePage, agentsPage, api, dockerHelper, page, servicesPage }) => {
      await api.inventoryApi.removeNodesByName([instance.serviceName]);
      await page.goto(addInstancePage.url);
      await addInstancePage.openDiscoveredRdsInstance(awsCredentials, instance.serviceName);
      await expect(addInstancePage.inputs.username).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await expect(addInstancePage.inputs.serviceName).toHaveValue(instance.serviceName);
      await addInstancePage.fillRdsInstanceForm(instance);

      await pmmTest.step('Add the instance with auto-discovery limit 1', async () => {
        await addInstancePage.setAutoDiscoveryLimit('1');
        await addInstancePage.buttons.skipTlsVerify.check({ timeout: Timeouts.THIRTY_SECONDS });
        expect((await addInstancePage.addService()).status()).toEqual(200);
        await expect(servicesPage.builders.serviceRow(instance.serviceName)).toBeVisible({
          timeout: Timeouts.THIRTY_SECONDS,
        });
      });

      const { service_id } = await api.inventoryApi.getServiceDetailsByRegexAndParameters(
        `^${instance.serviceName}$`,
        { service_type: ServiceType.postgresql },
      );

      await page.goto(agentsPage.serviceAgentsUrl(service_id));
      await agentsPage.verifyAgentDetailsLabel('PostgreSQL exporter', 'auto_discovery_limit=1');
      await expect
        .poll(
          async () =>
            (await api.inventoryApi.getServiceExporter(service_id, 'postgres_exporter')).listen_port,
          {
            message: `postgres_exporter of ${instance.serviceName} has a listen port`,
            timeout: Timeouts.ONE_MINUTE,
          },
        )
        .toBeGreaterThan(0);
      await dockerHelper.verifyExporterCommandLine(
        'pmm-server',
        (await api.inventoryApi.getServiceExporter(service_id, 'postgres_exporter')).listen_port,
        { matches: false, pattern: /--auto-discover-databases(\s|$)/ },
      );
    },
  );
}

pmmTest(
  'PMM-T2245 - Verify disable collectors for AWS RDS PostgreSQL @instances',
  async ({ addInstancePage, agentsPage, api, page, servicesPage }) => {
    await api.inventoryApi.removeNodesByName([rdsPostgresql16.serviceName]);
    await page.goto(addInstancePage.url);
    await addInstancePage.fillDiscoveredRdsInstance(awsCredentials, rdsPostgresql16);

    await pmmTest.step('Verify the Disable collectors field and its validation', async () => {
      await expect(addInstancePage.inputs.disableCollectors).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(addInstancePage.elements.disableCollectorsLabel).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(addInstancePage.elements.disableCollectorsLabel).toContainText('Disable collectors');
      await expect(addInstancePage.inputs.disableCollectors).toHaveAttribute('placeholder', /\S/);
      await addInstancePage.inputs.disableCollectors.fill('bad name, collector!');
      await addInstancePage.buttons.addService.click();
      await expect(addInstancePage.messages.disableCollectorsError).toHaveText(
        'Each collector name may contain only letters, numbers, "_", ".", "-", separated by commas',
        { timeout: Timeouts.TEN_SECONDS },
      );
      await addInstancePage.inputs.disableCollectors.clear();
    });

    await pmmTest.step('Add the instance with collectors disabled', async () => {
      await addInstancePage.buttons.skipTlsVerify.check({ timeout: Timeouts.THIRTY_SECONDS });
      await addInstancePage.inputs.disableCollectors.fill('stat_database');
      expect((await addInstancePage.addService()).status()).toEqual(200);
      await expect(servicesPage.builders.serviceRow(rdsPostgresql16.serviceName)).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });
    });

    const { service_id } = await api.inventoryApi.getServiceDetailsByRegexAndParameters(
      `^${rdsPostgresql16.serviceName}$`,
      { service_type: ServiceType.postgresql },
    );

    await page.goto(agentsPage.serviceAgentsUrl(service_id));
    await agentsPage.verifyAgentDetailsLabel('PostgreSQL exporter', 'disabled_collectors=stat_database');
    await api.grafanaApi.waitForMetric(
      `pg_database_size_bytes{service_id="${service_id}"}`,
      Timeouts.ONE_MINUTE,
      'now-5m',
    );
    await api.grafanaApi.waitForMetricAbsent(
      `pg_stat_database_blks_read{service_id="${service_id}"}`,
      'now-5m',
      Timeouts.ONE_MINUTE,
    );
  },
);

for (const instance of rdsPostgresqlInstances) {
  pmmTest(
    `PMM-T716 + PMM-T1596 - Verify adding AWS RDS PostgreSQL via UI logs no rdsadmin connection errors @aws @instances | ${instance.serviceName}`,
    async ({ addInstancePage, api, cliHelper, page, servicesPage }) => {
      await api.inventoryApi.removeNodesByName([instance.serviceName]);
      await page.goto(addInstancePage.url);
      await addInstancePage.openDiscoveredRdsInstance(awsCredentials, instance.serviceName);

      await pmmTest.step('Verify the discovered instance prefills the form', async () => {
        await expect(addInstancePage.inputs.username).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
        await expect(addInstancePage.inputs.host).toHaveValue(new RegExp(`^${instance.serviceName}`));
        await expect(addInstancePage.inputs.serviceName).toHaveValue(instance.serviceName);
      });

      await pmmTest.step('Add the instance', async () => {
        await addInstancePage.fillRdsInstanceForm(instance);
        await addInstancePage.buttons.skipTlsVerify.check({ timeout: Timeouts.THIRTY_SECONDS });
        expect((await addInstancePage.addService()).status()).toEqual(200);
        await expect(servicesPage.builders.serviceRow(instance.serviceName)).toBeVisible({
          timeout: Timeouts.THIRTY_SECONDS,
        });
      });

      const { service_id } = await api.inventoryApi.getServiceDetailsByRegexAndParameters(
        `^${instance.serviceName}$`,
        { service_type: ServiceType.postgresql },
      );

      await api.grafanaApi.waitForMetric(`pg_up{service_id="${service_id}"}`, Timeouts.ONE_MINUTE, 'now-5m');
      expect(
        cliHelper
          .execute(
            "docker exec pmm-server awk '/postgres_exporter/ && /ERRO/ && /opening connection/ && /rdsadmin/' /srv/logs/pmm-agent.log",
          )
          .assertSuccess()
          .stdout.trim(),
        'pmm-agent must log no postgres_exporter errors opening a connection to the rdsadmin database',
      ).toBe('');
    },
  );
}

for (const instance of rdsPostgresqlInstances) {
  pmmTest(
    `PMM-T716 - Verify PostgreSQL Instances Overview dashboard has data for AWS RDS PostgreSQL @aws @instances | ${instance.serviceName}`,
    async ({ api, dashboard, urlHelper }) => {
      await api.managementApi.ensureRds({ ...instance, engine: 'postgresql' }, awsCredentials);
      await dashboard.verifyNoDataPanelsAtMost(
        urlHelper.buildUrlWithParameters(dashboard.postgresql.postgresqlInstancesOverview.url, {
          from: 'now-5m',
          nodeName: instance.serviceName,
          to: 'now',
        }),
        0,
      );
    },
  );
}

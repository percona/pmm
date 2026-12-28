import pmmTest from '@fixtures/pmmTest';
import { Timeouts } from '@helpers/timeouts';
import { ServiceType } from '@interfaces/inventory';
import { expect } from '@playwright/test';
import { awsCredentials, rdsMysql57, rdsMysql80, rdsMysql84 } from '@testdata/remoteInstances';

const rdsMysqlInstances = [rdsMysql57, rdsMysql80, rdsMysql84] as const;

pmmTest.describe.configure({ mode: 'default' });

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorize();
});

pmmTest.afterAll(async ({ api }) => {
  await api.inventoryApi.removeNodesByName(rdsMysqlInstances.map(({ serviceName }) => serviceName));
});

for (const instance of rdsMysqlInstances) {
  pmmTest(
    `PMM-T138 + PMM-T139 + PMM-T9 - Verify adding AWS RDS MySQL instance [critical] @instances | ${instance.serviceName}`,
    async ({ addInstancePage, page, servicesPage }) => {
      await page.goto(addInstancePage.url);
      await addInstancePage.fillDiscoveredRdsInstance(awsCredentials, instance);
      await addInstancePage.configureRemoteInstance('mysql');
      expect((await addInstancePage.addService()).status()).toEqual(200);
      await expect(servicesPage.builders.serviceRow(instance.serviceName)).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });
    },
  );
}

for (const instance of rdsMysqlInstances) {
  pmmTest(
    `PMM-T138 + PMM-T139 + PMM-T9 - Verify AWS RDS MySQL instance has status Running [critical] @instances | ${instance.serviceName}`,
    async ({ agentsPage, api, page, servicesPage }) => {
      await api.managementApi.ensureRds(instance, awsCredentials);
      await page.goto(servicesPage.url);
      await expect(servicesPage.builders.serviceRow(instance.serviceName)).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });

      const { service_id } = await api.inventoryApi.getServiceDetailsByRegexAndParameters(
        `^${instance.serviceName}$`,
        { service_type: ServiceType.mysql },
      );

      await agentsPage.verifyRunningAgents(service_id, 2);
    },
  );
}

pmmTest(
  'PMM-T2244 - Verify disable collectors for AWS RDS MySQL @instances',
  async ({ addInstancePage, agentsPage, api, page, servicesPage }) => {
    const collectors = ['global_status', 'perf_schema.eventsstatements'];

    await api.inventoryApi.removeNodesByName([rdsMysql80.serviceName]);
    await page.goto(addInstancePage.url);
    await addInstancePage.fillDiscoveredRdsInstance(awsCredentials, rdsMysql80);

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
      await addInstancePage.configureRemoteInstance('mysql');
      await addInstancePage.inputs.disableCollectors.fill(collectors.join(', '));
      expect((await addInstancePage.addService()).status()).toEqual(200);
      await expect(servicesPage.builders.serviceRow(rdsMysql80.serviceName)).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });
    });

    const { service_id } = await api.inventoryApi.getServiceDetailsByRegexAndParameters(
      `^${rdsMysql80.serviceName}$`,
      { service_type: ServiceType.mysql },
    );

    await page.goto(agentsPage.serviceAgentsUrl(service_id));
    await agentsPage.verifyAgentDetailsLabel('MySQL exporter', `disabled_collectors=${collectors.join(',')}`);
    await api.grafanaApi.waitForMetric(
      `mysql_exporter_collector_success{service_id="${service_id}"}`,
      Timeouts.ONE_MINUTE,
      'now-5m',
    );
    await api.grafanaApi.waitForMetricAbsent(
      `mysql_global_status_connection_errors_total{service_id="${service_id}"}`,
      'now-5m',
      Timeouts.ONE_MINUTE,
    );
  },
);

// eslint-disable-next-line playwright/no-skipped-test -- PMM-9301: Discover without credentials shows an incorrect error message; unskip once PMM-9301 is fixed.
pmmTest.skip(
  'PMM-T2929 - Verify AWS RDS discovery without credentials shows an error @instances',
  async ({ addInstancePage, page }) => {
    await page.goto(addInstancePage.url);
    await addInstancePage.buttons.rds.click({ timeout: Timeouts.THIRTY_SECONDS });
    await expect(addInstancePage.inputs.accessKey).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await expect(addInstancePage.inputs.secretKey).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await expect(addInstancePage.elements.noDiscoveryResults).toBeVisible({
      timeout: Timeouts.THIRTY_SECONDS,
    });
    await addInstancePage.buttons.discover.click();
    await expect(
      addInstancePage.builders.popUp('No credentials provided and IAM role is not defined'),
    ).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
  },
);

pmmTest(
  'PMM-T117 - Verify QAN filters contain AWS RDS MySQL labels @instances',
  async ({ api, page, qanStoredMetrics, urlHelper }) => {
    await api.managementApi.ensureRds(rdsMysql57, awsCredentials);

    for (const label of [
      rdsMysql57.serviceName,
      rdsMysql57.environment,
      rdsMysql57.replicationSet,
      rdsMysql57.cluster,
    ]) {
      await expect(async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(qanStoredMetrics.url, { from: 'now-5m', to: 'now' }),
        );
        await qanStoredMetrics.waitForLoad();
        await qanStoredMetrics.inputs.filterBy.fill(label);
        await expect(qanStoredMetrics.builders.filterCheckboxContaining(label)).toBeVisible({
          timeout: Timeouts.FIVE_SECONDS,
        });
      }).toPass({ intervals: [Timeouts.TEN_SECONDS], timeout: Timeouts.TWO_MINUTES });
    }
  },
);

for (const instance of rdsMysqlInstances) {
  pmmTest(
    `PMM-T118 - Verify MySQL Instances Overview dashboard has data for AWS RDS MySQL @instances | ${instance.serviceName}`,
    async ({ api, dashboard, urlHelper }) => {
      await api.managementApi.ensureRds(instance, awsCredentials);
      await dashboard.verifyNoDataPanelsAtMost(
        urlHelper.buildUrlWithParameters(dashboard.mysql.mysqlInstanceOverview.url, {
          cluster: instance.cluster,
          from: 'now-5m',
          to: 'now',
        }),
        9,
        Timeouts.FIVE_MINUTES + Timeouts.ONE_MINUTE,
      );
    },
  );
}

pmmTest(
  'PMM-T2928 - Verify MySQL Instances Overview dashboard filters contain AWS RDS MySQL labels @instances',
  async ({ api, dashboard, page, urlHelper }) => {
    for (const instance of rdsMysqlInstances) await api.managementApi.ensureRds(instance, awsCredentials);

    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.mysql.mysqlInstanceOverview.url, {
        from: 'now-2m',
        refresh: '1m',
        to: 'now',
      }),
    );
    await dashboard.waitForDashboardToLoad();

    for (const [variable, label] of [
      ['Service Name', 'serviceName'],
      ['Environment', 'environment'],
      ['Replication Set', 'replicationSet'],
      ['Cluster', 'cluster'],
    ] as const) {
      await expect
        .poll(() => dashboard.getVariableValues(variable), { timeout: Timeouts.THIRTY_SECONDS })
        .toEqual(expect.arrayContaining(rdsMysqlInstances.map((instance) => instance[label])));
    }
  },
);

for (const instance of rdsMysqlInstances) {
  pmmTest(
    `PMM-T603 - Verify MySQL RDS exporter is running in pull mode @instances | ${instance.serviceName}`,
    async ({ api }) => {
      await api.managementApi.ensureRds(instance, awsCredentials);

      const { node_id } = await api.inventoryApi.getServiceDetailsByRegexAndParameters(
        `^${instance.serviceName}$`,
        { service_type: ServiceType.mysql },
      );

      expect(
        (await api.managementApi.getRdsExporter(node_id)).push_metrics,
        'The RDS exporter must run in pull mode',
      ).toBe(false);

      for (const metric of [
        'aws_rds_cpu_credit_usage_average',
        'rdsosmetrics_memory_total',
        'rdsosmetrics_cpuUtilization_total',
      ]) {
        await api.grafanaApi.waitForMetric(`${metric}{node_id="${node_id}"}`, Timeouts.TWO_MINUTES, 'now-5m');
      }
    },
  );
}

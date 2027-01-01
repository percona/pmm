import pmmTest from '@fixtures/pmmTest';
import { Timeouts } from '@helpers/timeouts';
import { AgentStatus, ServiceType } from '@interfaces/inventory';
import { expect } from '@playwright/test';

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorize();
});

pmmTest(
  'PMM-T672 - Verify summary for MongoDB is displayed on Instance Summary dashboard @dashboards @pt-summary-nightly',
  async ({ api, dashboard, page, urlHelper }) => {
    const { service_name } = await api.inventoryApi.getServiceDetailsByTypeAndPartialName(
      ServiceType.mongodb,
      'rs101',
    );

    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.mongo.instanceSummary.url, {
        from: 'now-5m',
        serviceName: service_name,
        to: 'now',
      }),
    );
    await dashboard.loadAllPanels();
    await expect(dashboard.elements.summaryFingerprint).toBeVisible({ timeout: Timeouts.TWO_MINUTES });
    await expect(dashboard.elements.summaryFingerprint).toContainText('Mongo Executable');
  },
);

pmmTest(
  'PMM-T671 + PMM-T666 + PMM-T672 - Verify summary for PS is displayed on Instance Summary dashboard @dashboards @pt-summary-nightly',
  async ({ api, dashboard, page, urlHelper }) => {
    const { service_name } = await api.inventoryApi.getServiceDetailsByTypeAndPartialName(
      ServiceType.mysql,
      'ps_pmm',
    );

    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.mysql.mysqlInstanceSummary.url, {
        from: 'now-15m',
        serviceName: service_name,
        to: 'now',
      }),
    );
    await dashboard.loadAllPanels();
    await expect(dashboard.elements.summaryFingerprint).toBeVisible({ timeout: Timeouts.TWO_MINUTES });
    await expect(dashboard.elements.summaryFingerprint).toContainText('Percona Toolkit MySQL Summary Report');
  },
);

pmmTest(
  'PMM-T666 - Verify summary for PGSQL is displayed on Instance Summary dashboard @dashboards @pt-summary-nightly',
  async ({ api, dashboard, page, urlHelper }) => {
    const { service_name } = await api.inventoryApi.getServiceDetailsByRegex('^pgsql_');

    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.postgresql.postgresqlInstanceSummary.url, {
        from: 'now-15m',
        serviceName: service_name,
        to: 'now',
      }),
    );
    await dashboard.loadAllPanels();
    await expect(dashboard.elements.summaryFingerprint).toBeVisible({ timeout: Timeouts.TWO_MINUTES });
    await expect(dashboard.elements.summaryFingerprint).toContainText('Detected PostgreSQL version:');
  },
);

pmmTest(
  'PMM-T666 - Verify summary for PDPGSQL is displayed on Instance Summary dashboard @dashboards @pt-summary-nightly',
  async ({ api, dashboard, page, urlHelper }) => {
    const { service_name } = await api.inventoryApi.getServiceDetailsByRegex('^pdpgsql_');

    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.postgresql.postgresqlInstanceSummary.url, {
        from: 'now-15m',
        serviceName: service_name,
        to: 'now',
      }),
    );
    await dashboard.loadAllPanels();
    await expect(dashboard.elements.summaryFingerprint).toBeVisible({ timeout: Timeouts.TWO_MINUTES });
    await expect(dashboard.elements.summaryFingerprint).toContainText('Detected PostgreSQL version:');
  },
);

pmmTest.describe('PostgreSQL that accepts only SSL connections', () => {
  let container: string;

  pmmTest.beforeEach(async ({ cliHelper }) => {
    container = cliHelper
      .execSilent("docker ps --filter 'name=^pdpgsql_pgsm_ssl_' --format '{{.Names}}'")
      .assertSuccess()
      .getStdOutLines()[0];

    expect(container, 'pdpgsql_pgsm_ssl docker container should exist').toMatch(/^pdpgsql_pgsm_ssl_\d+$/);
    cliHelper
      .execSilent(
        `docker exec ${container} psql 'host=127.0.0.1 user=pmm password=pmm dbname=postgres sslmode=disable' -c 'SELECT 1'`,
      )
      .assertFailure('no encryption');
  });

  pmmTest(
    'PMM-T2488 - Verify Service Summary shows the PostgreSQL report when the database accepts only SSL connections @dashboards @ssl-postgres',
    async ({ api, dashboard, page, urlHelper }) => {
      const { service_name } = await api.inventoryApi.getServiceDetailsByRegex(`^${container}_ssl_service`);
      const summary = dashboard.postgresql.postgresqlInstanceSummary;

      await pmmTest.step('Open PostgreSQL Instance Summary for the SSL service', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(summary.url, {
            from: 'now-15m',
            serviceName: service_name,
            to: 'now',
          }),
        );
        await dashboard.waitForDashboardToLoad();
        await expect(dashboard.builders.selectedVariableValues('Service Name')).toHaveText(service_name);
      });

      await pmmTest.step('Expand the Service Summary row and wait for the report', async () => {
        await dashboard.expandRow('Service Summary');
        await expect(dashboard.elements.summaryFingerprint).toContainText(
          summary.serviceSummaryReport.portAndDataDirectoryHeading,
          { timeout: Timeouts.TWO_MINUTES },
        );
      });

      for (const database of ['sbtest1', 'sbtest2']) {
        await expect(dashboard.elements.summaryFingerprint).toContainText(
          summary.serviceSummaryReport.databaseRow(database),
        );
      }
    },
  );
});

pmmTest(
  'PMM-T3064 - Verify Service Summary shows the newly selected service without a refresh @dashboards @service-summary | MySQL',
  async ({ api, dashboard, dockerHelper }) => {
    const { serviceSummaryReport: report, url } = dashboard.mysql.mysqlInstanceSummary;
    const ps = await dockerHelper.getFrameworkNode(api, '^ps_pmm_');
    const mysql = await dockerHelper.getFrameworkNode(api, '^mysql_pmm_');

    await dashboard.verifyServiceSummaryFollowsSelection(url, [
      { report: [report.hostname(ps.hostname), report.perconaServerVersion], service: ps.service },
      { report: [report.hostname(mysql.hostname), report.communityServerVersion], service: mysql.service },
    ]);
  },
);

pmmTest(
  'PMM-T3064 - Verify Service Summary shows the newly selected service without a refresh @dashboards @service-summary | MongoDB',
  async ({ api, dashboard, dockerHelper }) => {
    const { serviceSummaryReport: report, url } = dashboard.mongo.instanceSummary;
    const rs101 = await dockerHelper.getFrameworkNode(api, '^rs101_');
    const rs102 = await dockerHelper.getFrameworkNode(api, '^rs102_');

    await dashboard.verifyServiceSummaryFollowsSelection(url, [
      { report: [report.reportOn(rs101.hostname), report.hostname(rs101.hostname)], service: rs101.service },
      { report: [report.reportOn(rs102.hostname), report.hostname(rs102.hostname)], service: rs102.service },
    ]);
  },
);

pmmTest(
  'PMM-T3064 - Verify Service Summary shows the newly selected service without a refresh @dashboards @service-summary | PostgreSQL',
  async ({ api, dashboard }) => {
    const { serviceSummaryReport: report, url } = dashboard.postgresql.postgresqlInstanceSummary;

    await dashboard.verifyServiceSummaryFollowsSelection(url, [
      {
        report: [report.communityVersion],
        service: await api.inventoryApi.getServiceDetailsByRegex('^pgsql_'),
      },
      {
        report: [report.perconaServerVersion],
        service: await api.inventoryApi.getServiceDetailsByRegex('^pdpgsql_pmm_'),
      },
    ]);
  },
);

pmmTest.describe('Percona Server service added again under its name', () => {
  const serviceName = 'ps-service-summary-added-again';
  let container = '';

  pmmTest.afterEach(async ({ cliHelper }) => {
    if (container) cliHelper.removeService(container, ServiceType.mysql, serviceName);
  });

  pmmTest(
    'PMM-T3065 - Verify Service Summary shows a service added again under the same name, also from a link with its old ID @dashboards @service-summary',
    async ({ api, cliHelper, credentials, dashboard, dockerHelper, page, servicesPage, urlHelper }) => {
      const { serviceSummaryReport: report, url } = dashboard.mysql.mysqlInstanceSummary;
      const ps = await dockerHelper.getFrameworkNode(api, '^ps_pmm_');
      const { password, username } = credentials.perconaServer;
      const addService = `docker exec ${ps.container} pmm-admin add mysql --query-source=perfschema --username=${username} --password=${password} ${serviceName} 127.0.0.1:3306`;
      const servicesByName = () => api.inventoryApi.getAllServiceDetailsByRegex(`^${serviceName}$`);

      container = ps.container;

      const oldServiceId = await pmmTest.step(
        'Add a Percona Server service and wait for its metrics',
        async () => {
          cliHelper.execSilent(addService).assertSuccess();

          const services = await servicesByName();

          expect(services, `One service must be named ${serviceName}`).toHaveLength(1);
          await api.grafanaApi.waitForMetric(`up{service_id="${services[0].service_id}"}`);

          return services[0].service_id;
        },
      );

      await pmmTest.step('Remove the service and add it again under the same name', async () => {
        cliHelper.removeService(ps.container, ServiceType.mysql, serviceName);
        expect(cliHelper.execSilent(addService).assertSuccess().stdout).toContain('MySQL Service added.');
      });

      const serviceId = await pmmTest.step('See the service listed once, under a new ID', async () => {
        const services = await servicesByName();

        expect(services, `One service must be named ${serviceName}`).toHaveLength(1);
        expect(services[0].service_id, 'The service added again must have a new ID').not.toEqual(
          oldServiceId,
        );
        await page.goto(servicesPage.url);
        await expect(servicesPage.builders.serviceRow(serviceName)).toHaveCount(1, {
          timeout: Timeouts.THIRTY_SECONDS,
        });

        return services[0].service_id;
      });

      await pmmTest.step('Open MySQL Instance Summary for the service', async () => {
        await api.grafanaApi.waitForMetric(`up{service_id="${serviceId}"}`);
        expect(
          await dashboard.openServiceSummary(
            urlHelper.buildUrlWithParameters(url, { serviceName }),
            serviceId,
          ),
        ).toEqual(200);
        await expect(dashboard.elements.summaryFingerprint).toContainText(report.hostname(ps.hostname), {
          timeout: Timeouts.TWO_MINUTES,
        });
      });

      await pmmTest.step('Open MySQL Instance Summary from a link with the old service ID', async () => {
        expect(
          await dashboard.openServiceSummary(
            urlHelper.buildUrlWithParameters(url, { serviceId: oldServiceId, serviceName }),
            serviceId,
          ),
        ).toEqual(200);
        await expect(dashboard.elements.summaryFingerprint).toContainText(report.hostname(ps.hostname), {
          timeout: Timeouts.TWO_MINUTES,
        });
      });
    },
  );
});

pmmTest.describe('MongoDB exporter disabled', () => {
  let exporter: undefined | { agentId: string; serviceId: string };

  pmmTest.afterEach(async ({ api }) => {
    if (!exporter) return;

    await api.inventoryApi.changeAgent(exporter.agentId, { mongodb_exporter: { enable: true } });
    await api.inventoryApi.waitForExporterRunning(exporter.serviceId, 'mongodb_exporter');
  });

  pmmTest(
    "PMM-T3066 - Verify Service Summary still shows the report while the service's exporter is down @dashboards @service-summary",
    async ({ api, dashboard, dockerHelper, urlHelper }) => {
      const { serviceSummaryReport: report, url } = dashboard.mongo.instanceSummary;
      const rs103 = await dockerHelper.getFrameworkNode(api, '^rs103_');
      const { service_id: serviceId, service_name: serviceName } = rs103.service;
      const summaryUrl = urlHelper.buildUrlWithParameters(url, { serviceName });

      await pmmTest.step('Open MongoDB Instance Summary for rs103 and expand Service Summary', async () => {
        expect(await dashboard.openServiceSummary(summaryUrl, serviceId)).toEqual(200);

        for (const line of [report.reportOn(rs103.hostname), report.hostname(rs103.hostname)]) {
          await expect(dashboard.elements.summaryFingerprint).toContainText(line, {
            timeout: Timeouts.TWO_MINUTES,
          });
        }
      });

      await pmmTest.step(
        'Disable the MongoDB exporter and wait out 5 minutes without its metrics',
        async () => {
          const { agent_id, status } = await api.inventoryApi.getServiceExporter(
            serviceId,
            'mongodb_exporter',
          );

          expect(status, 'The MongoDB exporter must run before the test disables it').toEqual(
            AgentStatus.running,
          );
          exporter = { agentId: agent_id, serviceId };
          await api.inventoryApi.changeAgent(agent_id, { mongodb_exporter: { enable: false } });
          await expect
            .poll(
              async () => (await api.inventoryApi.getServiceExporter(serviceId, 'mongodb_exporter')).status,
              {
                message: 'The disabled MongoDB exporter must be done',
                timeout: Timeouts.THIRTY_SECONDS,
              },
            )
            .toEqual(AgentStatus.done);
          await api.grafanaApi.waitForMetricAbsent(
            `mongodb_up{service_id="${serviceId}"}`,
            'now-5m',
            Timeouts.TEN_MINUTES,
          );
        },
      );

      await pmmTest.step('Open MongoDB Instance Summary for rs103 again', async () => {
        expect(await dashboard.openServiceSummary(summaryUrl, serviceId)).toEqual(200);
        await expect(dashboard.elements.summaryFingerprint).toContainText(report.hostname(rs103.hostname), {
          timeout: Timeouts.TWO_MINUTES,
        });
      });
    },
  );
});

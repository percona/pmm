import pmmTest from '@fixtures/pmmTest';
import { Timeouts } from '@helpers/timeouts';
import { expect } from '@playwright/test';

const environment = 'pdpgsql_replication_environment';

pmmTest.beforeEach(async ({ api, grafanaHelper }) => {
  for (const service of await api.inventoryApi.getServiceNamesByRegex(
    '^(pdpgsql_pmm_replication_|pgsql_pgss_pmm_)',
  )) {
    await api.grafanaApi.waitForMetric(`pg_up{service_name="${service}"}`, Timeouts.TWO_MINUTES);
  }

  await grafanaHelper.authorize();
});

pmmTest(
  'PMM-T3030 - Verify the Environment and Cluster filters on PostgreSQL Instance Summary narrow Service Name, and All keeps services with no environment @pgss-pmm-integration',
  async ({ api, dashboard, page, urlHelper }) => {
    const replicationServices = await api.inventoryApi.getServiceNamesByEnvironment(environment);
    const { service_name } = await api.inventoryApi.getServiceDetailsByRegex('^pgsql_pgss_pmm_');
    const allServices = [...replicationServices, service_name, 'pmm-server-postgresql'].sort();

    expect(replicationServices, 'the replication setup adds two services').toHaveLength(2);
    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.postgresql.postgresqlInstanceSummary.url, {
        from: 'now-15m',
        to: 'now',
      }),
    );
    await dashboard.verifyEnvironmentFilterPosition(
      dashboard.postgresql.postgresqlInstanceSummary.title,
      'Cluster',
    );
    await expect
      .poll(() => dashboard.getVariableValues('Environment'), { timeout: Timeouts.ONE_MINUTE })
      .toEqual(['All', environment]);

    await pmmTest.step(
      `Select ${environment}: Cluster and Service Name list only the replication setup`,
      async () => {
        await dashboard.selectVariableValue('Environment', environment);
        await expect
          .poll(() => dashboard.getVariableValues('Cluster'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(['All', 'pdpgsql_replication_cluster']);
        await expect
          .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(replicationServices);
      },
    );

    await pmmTest.step(
      'Set Environment to All: Service Name also lists the services with no environment',
      async () => {
        await dashboard.selectVariableValue('Environment', 'All');
        await expect
          .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(expect.arrayContaining(allServices));
      },
    );

    await pmmTest.step(
      'Select pdpgsql_replication_cluster: Service Name lists only the replication setup',
      async () => {
        await dashboard.selectVariableValue('Cluster', 'pdpgsql_replication_cluster');
        await expect
          .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(replicationServices);
      },
    );

    await pmmTest.step('Set Cluster to All: Service Name lists all four PostgreSQL services', async () => {
      await dashboard.selectVariableValue('Cluster', 'All');
      await expect
        .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
        .toEqual(allServices);
    });
  },
);

pmmTest(
  'PMM-T3030 - Verify the Environment filter on PostgreSQL Instances Compare narrows Node Name, and All keeps nodes with no environment @pgss-pmm-integration',
  async ({ api, dashboard, page, urlHelper }) => {
    const replicationNodes = (await api.inventoryApi.getAllServiceDetailsByRegex('^pdpgsql_pmm_replication_'))
      .map(({ node_name }) => node_name)
      .sort();
    const { node_name } = await api.inventoryApi.getServiceDetailsByRegex('^pgsql_pgss_pmm_');

    expect(replicationNodes, 'the replication setup adds two nodes').toHaveLength(2);
    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.postgresql.postgresqlInstancesCompare.url, {
        from: 'now-15m',
        to: 'now',
      }),
    );
    await dashboard.verifyEnvironmentFilterPosition(
      dashboard.postgresql.postgresqlInstancesCompare.title,
      'Node Name',
    );

    await pmmTest.step(`Select ${environment}: Node Name lists only the replication nodes`, async () => {
      await dashboard.selectVariableValue('Environment', environment);
      await expect
        .poll(() => dashboard.getVariableValues('Node Name'), { timeout: Timeouts.ONE_MINUTE })
        .toEqual(['All', ...replicationNodes]);
    });

    await pmmTest.step(
      'Set Environment to All: Node Name also lists the nodes with no environment',
      async () => {
        await dashboard.selectVariableValue('Environment', 'All');
        await expect
          .poll(() => dashboard.getVariableValues('Node Name'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(expect.arrayContaining(['All', ...replicationNodes, node_name, 'pmm-server']));
      },
    );
  },
);

pmmTest(
  'PMM-T3030 - Verify the Environment filter on PostgreSQL Checkpoints, Buffers and WAL Usage narrows Service Name, and All keeps services with no environment @pgss-pmm-integration',
  async ({ api, dashboard, page, urlHelper }) => {
    const replicationServices = await api.inventoryApi.getServiceNamesByEnvironment(environment);
    const { service_name } = await api.inventoryApi.getServiceDetailsByRegex('^pgsql_pgss_pmm_');

    expect(replicationServices, 'the replication setup adds two services').toHaveLength(2);
    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.postgresql.postgresqlCheckpointsOverview.url, {
        from: 'now-15m',
        to: 'now',
      }),
    );
    await dashboard.verifyEnvironmentFilterPosition(
      dashboard.postgresql.postgresqlCheckpointsOverview.title,
      'Service Name',
    );

    await pmmTest.step(`Select ${environment}: Service Name lists only the replication setup`, async () => {
      await dashboard.selectVariableValue('Environment', environment);
      await expect
        .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
        .toEqual(replicationServices);
    });

    await pmmTest.step(
      'Set Environment to All: Service Name also lists the services with no environment',
      async () => {
        await dashboard.selectVariableValue('Environment', 'All');
        await expect
          .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(expect.arrayContaining([...replicationServices, service_name, 'pmm-server-postgresql']));
      },
    );
  },
);

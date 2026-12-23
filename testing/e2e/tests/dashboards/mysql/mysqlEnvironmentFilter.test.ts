import pmmTest from '@fixtures/pmmTest';
import { installQueryResponseTime, uninstallQueryResponseTime } from '@helpers/mysql.helper';
import { Timeouts } from '@helpers/timeouts';
import { ServiceType } from '@interfaces/inventory';
import { expect } from '@playwright/test';

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorize();
});

pmmTest.describe('MySQL dashboards Environment filter', () => {
  pmmTest.beforeEach(async ({ api }) => {
    for (const service of await api.inventoryApi.getServiceNamesByRegex('^(ps|mariadb)_pmm_')) {
      await api.grafanaApi.waitForMetric(`mysql_up{service_name="${service}"}`, Timeouts.TWO_MINUTES);
    }
  });

  for (const { environment, name, options, services = '^(ps|mariadb)_pmm_' } of [
    { environment: 'ps-gr-dev', name: 'mysqlInnodbDetails', options: [] },
    { environment: 'ps-replication-dev', name: 'mysqlInnodbCompressionDetails', options: [] },
    { environment: 'ps-replication-dev', name: 'mysqlMyisamAriaDetails', options: [] },
    { environment: 'ps-gr-dev', name: 'mysqlPerformanceSchemaDetails', options: [] },
    { environment: 'ps-gr-dev', name: 'mysqlWaitEventAnalysesDetails', options: [] },
    { environment: 'ps-replication-dev', name: 'mysqlTableDetails', options: ['All'] },
    { environment: 'ps-gr-dev', name: 'mysqlUserDetails', options: [], services: '^ps_pmm_' },
    { environment: 'ps-replication-dev', name: 'mysqlCommandHandlerCountersCompare', options: [] },
    { environment: 'ps-gr-dev', name: 'mysqlInstancesCompare', options: [] },
  ] as const) {
    pmmTest(
      `PMM-T3029 - Verify the Environment filter on MySQL dashboards lists only the selected environment's services, and every one for All @pmm-ps-integration | ${name}`,
      async ({ api, dashboard, page, urlHelper }) => {
        const allServices = await api.inventoryApi.getServiceNamesByRegex(services);
        const environmentServices = await api.inventoryApi.getServiceNamesByEnvironment(environment);

        expect(environmentServices, `${environment} has services of its own`).not.toHaveLength(0);
        await page.goto(
          urlHelper.buildUrlWithParameters(dashboard.mysql[name].url, { from: 'now-15m', to: 'now' }),
        );
        await dashboard.verifyEnvironmentFilterPosition(dashboard.mysql[name].title, 'Service Name');
        await expect(dashboard.builders.selectedVariableValues('Environment')).toHaveText('All');
        await expect
          .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual([...options, ...allServices]);

        await pmmTest.step(`Select ${environment}: Service Name lists only its services`, async () => {
          await dashboard.selectVariableValue('Environment', environment);
          await expect
            .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
            .toEqual([...options, ...environmentServices]);
        });

        await pmmTest.step(
          'Set Environment back to All: Service Name lists every service again',
          async () => {
            await dashboard.selectVariableValue('Environment', 'All');
            await expect
              .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
              .toEqual([...options, ...allServices]);
          },
        );
      },
    );
  }

  pmmTest(
    'PMM-T3029 - Verify the Environment filter on MySQL MyRocks Details offers only the environment of the MyRocks services @pmm-ps-integration',
    async ({ api, dashboard, page, urlHelper }) => {
      const myRocksServices = await api.inventoryApi.getServiceNamesByEnvironment('ps-replication-dev');

      await page.goto(
        urlHelper.buildUrlWithParameters(dashboard.mysql.mysqlMyRocksDetails.url, {
          from: 'now-15m',
          to: 'now',
        }),
      );
      await dashboard.verifyEnvironmentFilterPosition(
        dashboard.mysql.mysqlMyRocksDetails.title,
        'Service Name',
      );
      await expect
        .poll(() => dashboard.getVariableValues('Environment'), { timeout: Timeouts.ONE_MINUTE })
        .toEqual(['All', 'ps-replication-dev']);

      await pmmTest.step(
        'Select ps-replication-dev: Service Name lists only the replication services',
        async () => {
          await dashboard.selectVariableValue('Environment', 'ps-replication-dev');
          await expect
            .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
            .toEqual(myRocksServices);
        },
      );
    },
  );

  pmmTest.describe(() => {
    let container: string;

    pmmTest.beforeEach(({ dockerHelper }) => {
      container = dockerHelper.getContainerName('^mariadb_pmm_');
    });

    pmmTest.afterEach(({ credentials }) => {
      if (!container) return;

      uninstallQueryResponseTime(container, credentials.perconaServer.password);
    });

    pmmTest(
      'PMM-T3029 - Verify the Environment filter on MySQL Query Response Time Details offers only the environment of the MariaDB service @pmm-ps-integration',
      async ({ api, credentials, dashboard, page, urlHelper }) => {
        const { service_name } = await api.inventoryApi.getServiceDetailsByRegex('^mariadb_pmm_');

        await pmmTest.step('Install the query response time plugin on MariaDB', async () => {
          installQueryResponseTime(container, credentials.perconaServer.password);
          await api.grafanaApi.waitForMetric(
            `mysql_info_schema_query_response_time_seconds_sum{service_name="${service_name}"}`,
            Timeouts.TWO_MINUTES,
          );
        });

        await page.goto(
          urlHelper.buildUrlWithParameters(dashboard.mysql.mysqlQueryResponseTimeDetails.url, {
            from: 'now-15m',
            to: 'now',
          }),
        );
        await dashboard.verifyEnvironmentFilterPosition(
          dashboard.mysql.mysqlQueryResponseTimeDetails.title,
          'Service Name',
        );
        await expect
          .poll(() => dashboard.getVariableValues('Environment'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(['All', 'mariadb-dev']);

        await pmmTest.step('Select mariadb-dev: Service Name lists only the MariaDB service', async () => {
          await dashboard.selectVariableValue('Environment', 'mariadb-dev');
          await expect
            .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
            .toEqual([service_name]);
        });

        await pmmTest.step(
          'Set Environment to All: Service Name still lists only the MariaDB service',
          async () => {
            await dashboard.selectVariableValue('Environment', 'All');
            await expect
              .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
              .toEqual([service_name]);
          },
        );
      },
    );
  });

  pmmTest.describe(() => {
    const stagingService = 'ps_gr_staging_t3029';
    const servicePanel = 'Group Replication Service States';
    let container: string;

    pmmTest.beforeEach(({ dockerHelper }) => {
      container = dockerHelper.getContainerName('^ps_pmm_gr_.*_1$');
    });

    pmmTest.afterEach(({ cliHelper }) => {
      if (!container) return;

      cliHelper.removeService(container, ServiceType.mysql, stagingService);
    });

    pmmTest(
      'PMM-T3029 - Verify the Environment filter on MySQL Group Replication Summary keeps the members of each environment apart @pmm-ps-integration',
      async ({ api, cliHelper, credentials, dashboard, page, urlHelper }) => {
        const { password, username } = credentials.perconaServer.ps_84;
        const groupMembers = await api.inventoryApi.getServiceNamesByEnvironment('ps-gr-dev');

        expect(groupMembers, 'ps-gr-dev has the group replication members').not.toHaveLength(0);

        await pmmTest.step('Add group replication member 1 again in environment ps-gr-staging', async () => {
          cliHelper.addService(
            container,
            ServiceType.mysql,
            `--username=${username} --password=${password} --query-source=none --environment=ps-gr-staging --cluster=ps-gr-staging-cluster --replication-set=ps-gr-replication ${stagingService} 127.0.0.1:3306`,
          );
          await expect
            .poll(() => api.inventoryApi.verifyAgentsAreRunning(stagingService), {
              message: `The agents of ${stagingService} must be Running`,
              timeout: Timeouts.TWO_MINUTES,
            })
            .toBe(true);
          await api.grafanaApi.waitForMetric(
            `mysql_perf_schema_replication_group_member_info{service_name="${stagingService}"}`,
            Timeouts.TWO_MINUTES,
          );
        });

        await page.goto(
          urlHelper.buildUrlWithParameters(dashboard.mysql.mysqlGroupReplicationSummary.url, {
            from: 'now-15m',
            to: 'now',
          }),
        );
        await dashboard.verifyEnvironmentFilterPosition(
          dashboard.mysql.mysqlGroupReplicationSummary.title,
          'Replication Set',
        );
        await expect
          .poll(() => dashboard.getVariableValues('Environment'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(['All', 'ps-gr-dev', 'ps-gr-staging']);

        await pmmTest.step(
          'Select ps-gr-dev and ps-gr-replication: only its three members are shown',
          async () => {
            await dashboard.selectVariableValue('Environment', 'ps-gr-dev');
            await dashboard.selectVariableValue('Replication Set', 'ps-gr-replication');
            await expect
              .poll(() => dashboard.getVariableValues('Replication Set'), { timeout: Timeouts.ONE_MINUTE })
              .toEqual(['All', 'ps-gr-replication']);
            await expect
              .poll(() => dashboard.getStateTimelineRows(servicePanel), { timeout: Timeouts.ONE_MINUTE })
              .toEqual(groupMembers);
          },
        );

        await pmmTest.step('Select only ps-gr-staging: only the service added again is shown', async () => {
          await dashboard.selectVariableValue('Environment', 'All');
          await dashboard.selectVariableValue('Environment', 'ps-gr-staging');
          await expect
            .poll(() => dashboard.getStateTimelineRows(servicePanel), { timeout: Timeouts.ONE_MINUTE })
            .toEqual([stagingService]);
        });

        await pmmTest.step('Set Environment to All: all four services are shown', async () => {
          await dashboard.selectVariableValue('Environment', 'All');
          await expect
            .poll(() => dashboard.getStateTimelineRows(servicePanel), { timeout: Timeouts.ONE_MINUTE })
            .toEqual([...groupMembers, stagingService].sort());
        });
      },
    );
  });
});

pmmTest.describe('PXC/Galera, HAProxy and ProxySQL dashboards Environment filter', () => {
  const pxcStagingService = 'pxc_staging_t3032';
  const haproxyStagingService = 'haproxy_staging_t3032';
  let haproxyContainer: string;
  let pxcContainer: string;

  pmmTest.describe.configure({ mode: 'default' });

  pmmTest.beforeAll(async ({ api, cliHelper, credentials, dockerHelper }) => {
    haproxyContainer = dockerHelper.getContainerName('^haproxy_pmm$');
    pxcContainer = dockerHelper.getContainerName('^pxc_proxysql_pmm_');
    cliHelper.removeService(pxcContainer, ServiceType.mysql, pxcStagingService);
    cliHelper.removeService(haproxyContainer, ServiceType.haproxy, haproxyStagingService);
    cliHelper.addService(
      pxcContainer,
      ServiceType.mysql,
      `--username=${credentials.pxc.username} --password=${credentials.pxc.password} --query-source=none --environment=pxc-staging --cluster=pxc-staging-cluster ${pxcStagingService} 127.0.0.1:3306`,
    );
    cliHelper.addService(
      haproxyContainer,
      ServiceType.haproxy,
      `--listen-port=42100 --environment=haproxy-staging ${haproxyStagingService}`,
    );

    for (const service of [pxcStagingService, haproxyStagingService]) {
      await expect
        .poll(() => api.inventoryApi.verifyAgentsAreRunning(service), {
          message: `The agents of ${service} must be Running`,
          timeout: Timeouts.TWO_MINUTES,
        })
        .toBe(true);
    }

    for (const service of await api.inventoryApi.getServiceNamesByRegex('^(pxc_node__|pxc_staging_t3032$)')) {
      await api.grafanaApi.waitForMetric(
        `mysql_galera_variables_info{service_name="${service}"}`,
        Timeouts.TWO_MINUTES,
      );
    }

    for (const service of await api.inventoryApi.getServiceNamesByRegex('^haproxy_')) {
      await api.grafanaApi.waitForMetric(
        `haproxy_server_status{service_name="${service}"}`,
        Timeouts.TWO_MINUTES,
      );
    }
  });

  pmmTest.afterAll(({ cliHelper }) => {
    cliHelper.removeService(pxcContainer, ServiceType.mysql, pxcStagingService);
    cliHelper.removeService(haproxyContainer, ServiceType.haproxy, haproxyStagingService);
  });

  pmmTest(
    "PMM-T3032 - Verify the Environment filter on PXC/Galera Node Summary lists only the selected environment's nodes @pmm-ps-pxc-haproxy-integration",
    async ({ api, dashboard, page, urlHelper }) => {
      const pxcNodes = await api.inventoryApi.getServiceNamesByEnvironment('pxc-dev');

      expect(pxcNodes, 'the PXC setup adds three node services').toHaveLength(3);
      await page.goto(
        urlHelper.buildUrlWithParameters(dashboard.mysql.pxcGaleraNodeSummary.url, {
          from: 'now-15m',
          to: 'now',
        }),
      );
      await dashboard.verifyEnvironmentFilterPosition(dashboard.mysql.pxcGaleraNodeSummary.title, 'Cluster');
      await expect
        .poll(() => dashboard.getVariableValues('Environment'), { timeout: Timeouts.ONE_MINUTE })
        .toEqual(['All', 'pxc-dev', 'pxc-staging']);

      await pmmTest.step('Select pxc-staging: Service Name lists only the node added again', async () => {
        await dashboard.selectVariableValue('Environment', 'pxc-staging');
        await expect
          .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual([pxcStagingService]);
      });

      await pmmTest.step('Select only pxc-dev: Service Name lists only the three PXC nodes', async () => {
        await dashboard.selectVariableValue('Environment', 'All');
        await dashboard.selectVariableValue('Environment', 'pxc-dev');
        await expect
          .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual(pxcNodes);
      });

      await pmmTest.step('Set Environment to All: Service Name lists all four PXC services', async () => {
        await dashboard.selectVariableValue('Environment', 'All');
        await expect
          .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual([...pxcNodes, pxcStagingService].sort());
      });
    },
  );

  pmmTest(
    "PMM-T3032 - Verify the Environment filter on PXC/Galera Nodes Compare lists only the selected environment's nodes @pmm-ps-pxc-haproxy-integration",
    async ({ api, dashboard, page, urlHelper }) => {
      const pxcNodes = await api.inventoryApi.getServiceNamesByEnvironment('pxc-dev');

      expect(pxcNodes, 'the PXC setup adds three node services').toHaveLength(3);
      await page.goto(
        urlHelper.buildUrlWithParameters(dashboard.mysql.pxcGaleraNodesCompare.url, {
          from: 'now-15m',
          to: 'now',
        }),
      );
      await dashboard.verifyEnvironmentFilterPosition(dashboard.mysql.pxcGaleraNodesCompare.title, 'Cluster');

      await pmmTest.step(
        'Select pxc-staging: Service Name lists All and only the node added again',
        async () => {
          await dashboard.selectVariableValue('Environment', 'pxc-staging');
          await expect
            .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
            .toEqual(['All', pxcStagingService]);
        },
      );

      await pmmTest.step(
        'Set Environment to All: Service Name lists All and all four PXC services',
        async () => {
          await dashboard.selectVariableValue('Environment', 'All');
          await expect
            .poll(() => dashboard.getVariableValues('Service Name'), { timeout: Timeouts.ONE_MINUTE })
            .toEqual(['All', ...[...pxcNodes, pxcStagingService].sort()]);
        },
      );
    },
  );

  pmmTest(
    'PMM-T3032 - Verify the Environment filter on PXC/Galera Cluster Summary keeps the nodes of each environment apart in a shared Galera cluster @pmm-ps-pxc-haproxy-integration',
    async ({ api, dashboard, page, urlHelper }) => {
      const latencyPanel = 'Average Galera Replication Latency';
      const pxcNodes = await api.inventoryApi.getServiceNamesByEnvironment('pxc-dev');

      expect(pxcNodes, 'the PXC setup adds three node services').toHaveLength(3);
      await page.goto(
        urlHelper.buildUrlWithParameters(dashboard.mysql.pxcGaleraClusterSummary.url, {
          from: 'now-15m',
          to: 'now',
        }),
      );
      await dashboard.verifyEnvironmentFilterPosition(
        dashboard.mysql.pxcGaleraClusterSummary.title,
        'Cluster',
      );
      await dashboard.loadAllPanels();

      await pmmTest.step('Select pxc-dev: the latency legend lists only the three PXC nodes', async () => {
        await dashboard.selectVariableValue('Environment', 'pxc-dev');
        await dashboard.verifyLegendSeries(
          latencyPanel,
          pxcNodes.map((node) => `${node} - Latency Average`),
        );
      });

      await pmmTest.step(
        'Select only pxc-staging: the latency legend lists only the node added again',
        async () => {
          await dashboard.selectVariableValue('Environment', 'All');
          await dashboard.selectVariableValue('Environment', 'pxc-staging');
          await dashboard.verifyLegendSeries(latencyPanel, [`${pxcStagingService} - Latency Average`]);
        },
      );
    },
  );

  pmmTest(
    "PMM-T3032 - Verify the Environment filter on HAProxy Instance Summary lists only the selected environment's instances @pmm-ps-pxc-haproxy-integration",
    async ({ api, dashboard, page, urlHelper }) => {
      const haproxyServices = await api.inventoryApi.getServiceNamesByEnvironment('haproxy');

      expect(haproxyServices, 'the HAProxy setup adds one service').toHaveLength(1);
      await page.goto(
        urlHelper.buildUrlWithParameters(dashboard.mysql.haproxyInstanceSummary.url, {
          from: 'now-15m',
          to: 'now',
        }),
      );
      await dashboard.verifyEnvironmentFilterPosition(
        dashboard.mysql.haproxyInstanceSummary.title,
        'HAProxy Instance',
      );
      await expect
        .poll(() => dashboard.getVariableValues('Environment'), { timeout: Timeouts.ONE_MINUTE })
        .toEqual(['All', 'haproxy', 'haproxy-staging']);

      await pmmTest.step(
        'Select haproxy-staging: HAProxy Instance lists only the service added again',
        async () => {
          await dashboard.selectVariableValue('Environment', 'haproxy-staging');
          await expect
            .poll(() => dashboard.getVariableValues('HAProxy Instance'), { timeout: Timeouts.ONE_MINUTE })
            .toEqual([haproxyStagingService]);
        },
      );

      await pmmTest.step(
        'Select only haproxy: HAProxy Instance lists only the pmm-framework service',
        async () => {
          await dashboard.selectVariableValue('Environment', 'All');
          await dashboard.selectVariableValue('Environment', 'haproxy');
          await expect
            .poll(() => dashboard.getVariableValues('HAProxy Instance'), { timeout: Timeouts.ONE_MINUTE })
            .toEqual(haproxyServices);
        },
      );

      await pmmTest.step('Set Environment to All: HAProxy Instance lists both services', async () => {
        await dashboard.selectVariableValue('Environment', 'All');
        await expect
          .poll(() => dashboard.getVariableValues('HAProxy Instance'), { timeout: Timeouts.ONE_MINUTE })
          .toEqual([...haproxyServices, haproxyStagingService].sort());
      });
    },
  );

  pmmTest(
    'PMM-T3032 - Verify the Environment filter on ProxySQL Instance Summary keeps the ProxySQL service that has no environment @pmm-ps-pxc-haproxy-integration',
    async ({ api, dashboard, page, urlHelper }) => {
      const [{ node_name }] = await api.inventoryApi.getServicesByType(ServiceType.proxysql);

      await page.goto(
        urlHelper.buildUrlWithParameters(dashboard.mysql.proxysqlInstanceSummary.url, {
          from: 'now-15m',
          to: 'now',
        }),
      );
      await dashboard.verifyEnvironmentFilterPosition(
        dashboard.mysql.proxysqlInstanceSummary.title,
        'ProxySQL Instance',
      );
      await expect
        .poll(() => dashboard.getVariableValues('Environment'), { timeout: Timeouts.ONE_MINUTE })
        .toEqual(['All']);
      await expect
        .poll(() => dashboard.getVariableValues('ProxySQL Instance'), { timeout: Timeouts.ONE_MINUTE })
        .toEqual([node_name]);
    },
  );
});

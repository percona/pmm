import pmmTest from '@fixtures/pmmTest';
import {
  addPostgresqlCommand,
  addPostgresqlService,
  exporterCollectors,
  postgresExporter,
  updatePostgresqlCommand,
  updatePostgresqlService,
} from '@helpers/serviceCollectors.helper';
import { Timeouts } from '@helpers/timeouts';
import { minPmmVersionAnnotation } from '@helpers/versionGates';
import { AgentStatus, ServiceType } from '@interfaces/inventory';
import { expect } from '@playwright/test';

const offByDefault = '--enable-collectors=long_running_transactions,wal';
let container: string;
const nodeIds: string[] = [];
const roles: string[] = [];
const serviceIds: string[] = [];

pmmTest.describe.configure({ mode: 'default' });

pmmTest.beforeEach(async ({ dockerHelper, grafanaHelper }) => {
  container = dockerHelper.getContainerName('^pgsql_pgss_pmm_');
  await grafanaHelper.authorize();
});

// afterEach also runs for a test the versionGate fixture skips, which never reaches beforeEach,
// so it empties the ids as it removes them instead of relying on beforeEach to reset them.
// Each removal runs even when another fails; the roles go once their services are removed.
pmmTest.afterEach(async ({ api, postgresqlHelper }) => {
  const removals = await Promise.allSettled([
    ...nodeIds.splice(0).map((nodeId) => api.inventoryApi.deleteNode(nodeId, true)),
    ...serviceIds.splice(0).map((serviceId) => api.managementApi.removeService(serviceId)),
  ]);
  const drops = await Promise.allSettled(
    roles.splice(0).map(async (role) => postgresqlHelper.query(container, `DROP ROLE IF EXISTS ${role}`)),
  );
  const errors = [...removals, ...drops].flatMap((result) =>
    result.status === 'rejected' ? [result.reason] : [],
  );

  expect(errors, 'Cleaning up after the test failed').toEqual([]);
});

pmmTest(
  'PMM-T2994 - Verify PostgreSQL collectors that are off by default collect metrics when enabled on a new service @pgss-pmm-integration',
  async ({ api, cliHelper, dockerHelper, page, postgresqlHelper, servicesPage }) => {
    const enabledName = 'pg-collectors-on-t2994';
    const defaultName = 'pg-collectors-default-t2994';
    const enabledId = addPostgresqlService(cliHelper, container, enabledName, offByDefault);

    serviceIds.push(enabledId);

    const defaultId = addPostgresqlService(cliHelper, container, defaultName);

    serviceIds.push(defaultId);

    await pmmTest.step('Both services are Up on the Inventory page', async () => {
      await page.goto(servicesPage.url);
      await expect(servicesPage.builders.statusByServiceName(enabledName)).toHaveText('Up', {
        timeout: Timeouts.TWO_MINUTES,
      });
      await expect(servicesPage.builders.statusByServiceName(defaultName)).toHaveText('Up', {
        timeout: Timeouts.TWO_MINUTES,
      });
    });

    await pmmTest.step('Only the service with the collectors enabled has their metrics', async () => {
      await api.grafanaApi.waitForMetric(
        `pg_long_running_transactions{service_name="${enabledName}",service_id="${enabledId}"}`,
        Timeouts.TWO_MINUTES,
      );
      await api.grafanaApi.waitForMetric(
        `pg_wal_segments{service_name="${enabledName}",service_id="${enabledId}"}`,
        Timeouts.TWO_MINUTES,
      );
      await api.grafanaApi.waitForMetric(
        `pg_database_wraparound_age_datfrozenxid_seconds{service_name="${defaultName}",service_id="${defaultId}"}`,
        Timeouts.TWO_MINUTES,
      );
      await api.grafanaApi.waitForMetricAbsent(
        `{__name__=~"pg_long_running_transactions|pg_wal_segments",service_name="${defaultName}",service_id="${defaultId}"}`,
        'now-5m',
      );
    });

    await pmmTest.step('The WAL metrics equal the WAL segment files PostgreSQL lists', async () => {
      await expect(async () => {
        const [{ segments, size }] = postgresqlHelper.queryRows<{ segments: number; size: number }>(
          container,
          "SELECT count(*) AS segments, sum(size) AS size FROM pg_ls_waldir() WHERE name ~ '^[0-9A-F]{24}$'",
        );

        expect(segments).toBeGreaterThan(0);
        expect([
          await api.prometheusApi.instantQueryValue(`pg_wal_segments{service_id="${enabledId}"}`),
          await api.prometheusApi.instantQueryValue(`pg_wal_size_bytes{service_id="${enabledId}"}`),
        ]).toEqual([segments, size]);
      }).toPass({ timeout: Timeouts.TWO_MINUTES });
    });

    await expect
      .poll(() => exporterCollectors(api, dockerHelper, container, enabledId), {
        message: `the exporter of ${enabledName} runs with both collectors turned on`,
        timeout: Timeouts.ONE_MINUTE,
      })
      .toEqual({
        flags: ['--collector.long_running_transactions', '--collector.wal'],
        status: AgentStatus.running,
      });
    await expect
      .poll(() => exporterCollectors(api, dockerHelper, container, defaultId), {
        message: `the exporter of ${defaultName} runs with no collector option`,
        timeout: Timeouts.ONE_MINUTE,
      })
      .toEqual({ flags: [], status: AgentStatus.running });
  },
);

pmmTest(
  'PMM-T2995 - Verify the enabled collectors of a PostgreSQL service can be replaced, kept and cleared @pgss-pmm-integration',
  async ({ api, cliHelper, dockerHelper, editServicePage }) => {
    const serviceName = 'pg-collectors-kept-t2995';
    const serviceId = addPostgresqlService(cliHelper, container, serviceName, offByDefault);

    serviceIds.push(serviceId);
    await expect
      .poll(() => exporterCollectors(api, dockerHelper, container, serviceId), {
        message: 'the exporter starts with both collectors turned on',
        timeout: Timeouts.ONE_MINUTE,
      })
      .toEqual({
        flags: ['--collector.long_running_transactions', '--collector.wal'],
        status: AgentStatus.running,
      });

    await pmmTest.step('Replace the enabled collectors with pmm-admin', async () => {
      expect(
        updatePostgresqlService(
          cliHelper,
          container,
          `${serviceName} --enable-collectors=stat_io,postmaster`,
        ),
      ).toContain('--enable-collectors=stat_io,postmaster (was long_running_transactions,wal)');
      await api.grafanaApi.waitForMetric(
        `pg_stat_io_reads_total{service_name="${serviceName}",service_id="${serviceId}"}`,
        Timeouts.TWO_MINUTES,
      );
      await expect
        .poll(() => exporterCollectors(api, dockerHelper, container, serviceId), {
          message: 'the exporter runs with the new collectors only',
          timeout: Timeouts.ONE_MINUTE,
        })
        .toEqual({ flags: ['--collector.postmaster', '--collector.stat_io'], status: AgentStatus.running });
    });

    await pmmTest.step('Disable a collector on the Edit service page', async () => {
      await editServicePage.openFromServicesList(serviceName);
      await expect(editServicePage.inputs.disableCollectors).toHaveValue('');
      await editServicePage.inputs.disableCollectors.fill('locks');
      await editServicePage.verifySaved(await editServicePage.saveChanges(serviceId));
      await expect(editServicePage.builders.successMessage(serviceName)).toBeVisible();
      await expect
        .poll(() => exporterCollectors(api, dockerHelper, container, serviceId), {
          message: 'the exporter keeps the enabled collectors beside the disabled one',
          timeout: Timeouts.ONE_MINUTE,
        })
        .toEqual({
          flags: ['--collector.postmaster', '--collector.stat_io', '--no-collector.locks'],
          status: AgentStatus.running,
        });
      expect(updatePostgresqlService(cliHelper, container, serviceName)).toEqual(
        expect.arrayContaining(['--disable-collectors=locks', '--enable-collectors=stat_io,postmaster']),
      );
    });

    await pmmTest.step('Clear the enabled collectors with pmm-admin', async () => {
      expect(updatePostgresqlService(cliHelper, container, `${serviceName} --enable-collectors=`)).toContain(
        '--enable-collectors= (was stat_io,postmaster)',
      );
      await expect
        .poll(() => exporterCollectors(api, dockerHelper, container, serviceId), {
          message: 'the exporter runs with no collector turned on and locks still off',
          timeout: Timeouts.ONE_MINUTE,
        })
        .toEqual({ flags: ['--no-collector.locks'], status: AgentStatus.running });
    });
  },
);

pmmTest(
  'PMM-T2996 - Verify an unknown collector and a collector that is also disabled are refused @pgss-pmm-integration',
  async ({ api, cliHelper, dockerHelper, editServicePage, page, servicesPage }) => {
    // Checked in two parts: PMM 3.12.0 changed the words between them.
    const unknownCollector = "unknown postgres_exporter collector 'no_such_collector'";
    const knownCollectors =
      'database, database_wraparound, extensions, locks, long_running_transactions, postmaster, process_idle, replication, replication_slot, stat_activity_autovacuum, stat_bgwriter, stat_database, stat_io, stat_statements, stat_user_tables, stat_wal_receiver, statio_user_indexes, statio_user_tables, wal';
    const serviceName = 'pg-collectors-valid-t2996';
    const refusedName = 'pg-collectors-refused-t2996';
    const serviceId = addPostgresqlService(cliHelper, container, serviceName, offByDefault);

    serviceIds.push(serviceId);

    await pmmTest.step('pmm-admin add refuses both and adds no service', async () => {
      cliHelper
        .execute(addPostgresqlCommand(container, refusedName, '--enable-collectors=no_such_collector'))
        .assertFailure(unknownCollector)
        .assertFailure(knownCollectors);
      cliHelper
        .execute(
          addPostgresqlCommand(
            container,
            refusedName,
            '--enable-collectors=locks --disable-collectors=locks',
          ),
        )
        .assertFailure('collector locks is both enabled and disabled');
      serviceIds.push(
        ...(await api.inventoryApi.getServices()).services
          .filter(({ service_name }) => service_name === refusedName)
          .map(({ service_id }) => service_id),
      );
      expect(serviceIds, 'a refused add registers no service').toEqual([serviceId]);
      await page.goto(servicesPage.url);
      await expect(servicesPage.builders.serviceRow(serviceName)).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(servicesPage.builders.serviceRow(refusedName)).toBeHidden();
    });

    await pmmTest.step('pmm-admin update refuses both', async () => {
      cliHelper
        .execute(updatePostgresqlCommand(container, `${serviceName} --enable-collectors=no_such_collector`))
        .assertFailure(unknownCollector)
        .assertFailure(knownCollectors);
      cliHelper
        .execute(updatePostgresqlCommand(container, `${serviceName} --disable-collectors=wal`))
        .assertFailure('collector wal is both enabled and disabled');
    });

    await pmmTest.step('The Edit service page refuses to disable an enabled collector', async () => {
      await editServicePage.openFromServicesList(serviceName);
      await expect(editServicePage.inputs.disableCollectors).toHaveValue('');
      await editServicePage.inputs.disableCollectors.fill('wal');
      await editServicePage.verifyRefused(
        await editServicePage.saveChanges(serviceId),
        serviceId,
        'a collector cannot be both enabled and disabled',
      );
      await expect(editServicePage.builders.text('collector wal is both enabled and disabled')).toBeVisible();
      await expect(editServicePage.builders.title(serviceName)).toBeVisible();
    });

    expect(updatePostgresqlService(cliHelper, container, serviceName)).toEqual(
      expect.arrayContaining([
        'No settings changed.',
        '--disable-collectors=',
        '--enable-collectors=long_running_transactions,wal',
      ]),
    );
    await expect
      .poll(() => exporterCollectors(api, dockerHelper, container, serviceId), {
        message: 'the exporter still runs with both collectors turned on',
        timeout: Timeouts.ONE_MINUTE,
      })
      .toEqual({
        flags: ['--collector.long_running_transactions', '--collector.wal'],
        status: AgentStatus.running,
      });
  },
);

pmmTest(
  'PMM-T2998 - Verify a remote PostgreSQL service added through the API collects the enabled collectors @pgss-pmm-integration',
  async ({ api, page, servicesPage }) => {
    const serviceName = 'pg-collectors-remote-t2998';
    const nodeName = 'pg-collectors-node-t2998';
    const { postgresql } = await api.managementApi.addService({
      postgresql: {
        add_node: { node_name: nodeName, node_type: 'NODE_TYPE_REMOTE_NODE' },
        address: container,
        enable_collectors: ['wal', 'stat_io'],
        password: 'pmm',
        pmm_agent_id: 'pmm-server',
        port: 5_432,
        service_name: serviceName,
        username: 'pmm',
      },
    });
    const serviceId = postgresql?.service.service_id ?? '';

    nodeIds.push(postgresql?.service.node_id ?? '');
    expect(serviceId, 'the reply carries the ID of the new service').not.toEqual('');
    expect(postgresql?.postgres_exporter?.enabled_collectors).toEqual(['wal', 'stat_io']);

    await pmmTest.step('The remote service is Up and has the metrics of both collectors', async () => {
      await page.goto(servicesPage.url);
      await expect(servicesPage.builders.statusByServiceName(serviceName)).toHaveText('Up', {
        timeout: Timeouts.TWO_MINUTES,
      });
      await expect(servicesPage.builders.nodeNameByServiceName(serviceName)).toHaveText(nodeName);
      await api.grafanaApi.waitForMetric(
        `pg_wal_segments{service_name="${serviceName}",service_id="${serviceId}"}`,
        Timeouts.TWO_MINUTES,
      );
      await api.grafanaApi.waitForMetric(
        `pg_stat_io_reads_total{service_name="${serviceName}",service_id="${serviceId}"}`,
        Timeouts.TWO_MINUTES,
      );
    });

    await pmmTest.step('Replace the enabled collectors through the API', async () => {
      const { after } = await api.inventoryApi.updateService(serviceId, ServiceType.postgresql, {
        enable_collectors: { values: ['long_running_transactions'] },
      });

      expect(after.agents.map(({ enabled_collectors }) => enabled_collectors)).toEqual([
        ['long_running_transactions'],
      ]);
      await api.grafanaApi.waitForMetric(
        `pg_long_running_transactions{service_name="${serviceName}",service_id="${serviceId}"}`,
        Timeouts.TWO_MINUTES,
      );
      await api.inventoryApi.waitForExporterRunning(serviceId, postgresExporter);
    });

    await pmmTest.step('Clear the enabled collectors through the API', async () => {
      const { after } = await api.inventoryApi.updateService(serviceId, ServiceType.postgresql, {
        enable_collectors: { values: [] },
      });

      expect(after.agents.map(({ enabled_collectors }) => enabled_collectors)).toEqual([[]]);
      await expect
        .poll(
          async () =>
            (await api.inventoryApi.getServiceAgents(serviceId)).map(({ enabled_collectors, status }) => ({
              enabled_collectors,
              status,
            })),
          {
            message: 'the exporter of the remote service runs with no enabled collector',
            timeout: Timeouts.ONE_MINUTE,
          },
        )
        .toEqual([{ enabled_collectors: [], status: AgentStatus.running }]);
    });
  },
);

pmmTest(
  'PMM-T2999 - Verify enabled collectors are kept after a PMM Client restart and add no option when they already run @pgss-pmm-integration',
  async ({ api, cliHelper, dockerHelper, page, servicesPage }) => {
    const serviceName = 'pg-collectors-restart-t2999';
    const serviceId = addPostgresqlService(
      cliHelper,
      container,
      serviceName,
      '--enable-collectors=locks,wal',
    );

    serviceIds.push(serviceId);

    await pmmTest.step('Only the collector that is off by default gets an option', async () => {
      await expect
        .poll(() => exporterCollectors(api, dockerHelper, container, serviceId), {
          message: 'the exporter runs with the WAL collector option only',
          timeout: Timeouts.ONE_MINUTE,
        })
        .toEqual({ flags: ['--collector.wal'], status: AgentStatus.running });
      await api.grafanaApi.waitForMetric(
        `pg_locks_count{service_name="${serviceName}",service_id="${serviceId}"}`,
        Timeouts.TWO_MINUTES,
      );
      await api.grafanaApi.waitForMetric(
        `pg_wal_segments{service_name="${serviceName}",service_id="${serviceId}"}`,
        Timeouts.TWO_MINUTES,
      );
    });

    await pmmTest.step('The WAL collector stays turned on after a PMM Client restart', async () => {
      cliHelper.execute(`docker exec ${container} systemctl restart pmm-agent`).assertSuccess();
      await expect
        .poll(() => cliHelper.execSilent(`docker exec ${container} pmm-admin status`).stdout, {
          message: 'PMM Client is connected to PMM Server again',
          timeout: Timeouts.ONE_MINUTE,
        })
        .toMatch(/Connected\s*:\s*true/);
      await cliHelper.verifyAgentsHealthy([container], Timeouts.TWO_MINUTES);
      await expect
        .poll(() => exporterCollectors(api, dockerHelper, container, serviceId), {
          message: 'the restarted exporter runs with the WAL collector option',
          timeout: Timeouts.ONE_MINUTE,
        })
        .toEqual({ flags: ['--collector.wal'], status: AgentStatus.running });
      await api.prometheusApi.waitForNewSample(`pg_wal_segments{service_id="${serviceId}"}`);
    });

    await pmmTest.step('Clear the enabled collectors and disable the WAL collector', async () => {
      expect(
        updatePostgresqlService(
          cliHelper,
          container,
          `${serviceName} --enable-collectors= --disable-collectors=wal`,
        ),
      ).toEqual(
        expect.arrayContaining([
          '--disable-collectors=wal (was empty)',
          '--enable-collectors= (was locks,wal)',
        ]),
      );
      await expect
        .poll(() => exporterCollectors(api, dockerHelper, container, serviceId), {
          message: 'the exporter runs with no option for the WAL collector',
          timeout: Timeouts.ONE_MINUTE,
        })
        .toEqual({ flags: [], status: AgentStatus.running });
      await api.grafanaApi.waitForMetricAbsent(
        `pg_wal_segments{service_id="${serviceId}"}`,
        'now-1m',
        Timeouts.TWO_MINUTES,
      );
      await page.goto(servicesPage.url);
      await expect(servicesPage.builders.statusByServiceName(serviceName)).toHaveText('Up', {
        timeout: Timeouts.TWO_MINUTES,
      });
    });
  },
);

pmmTest(
  'Verify enabling WAL collection for a monitoring user without pg_monitor keeps other PostgreSQL metrics flowing @pgss-pmm-integration',
  { annotation: { description: '3.12.0', type: minPmmVersionAnnotation } },
  async ({ api, cliHelper, dockerHelper, postgresqlHelper }) => {
    const serviceName = 'pg-wal-no-monitor';
    const user = { password: 'pmm_wal_no_monitor', username: 'pmm_wal_no_monitor' };

    postgresqlHelper.query(container, `CREATE ROLE ${user.username} LOGIN PASSWORD '${user.password}'`);
    roles.push(user.username);

    const serviceId = addPostgresqlService(
      cliHelper,
      container,
      serviceName,
      '--enable-collectors=wal',
      user,
    );

    serviceIds.push(serviceId);

    await pmmTest.step('Only the WAL collector fails, the other collectors keep collecting', async () => {
      await expect
        .poll(() => exporterCollectors(api, dockerHelper, container, serviceId), {
          message: 'the exporter runs with the WAL collector option',
          timeout: Timeouts.ONE_MINUTE,
        })
        .toEqual({ flags: ['--collector.wal'], status: AgentStatus.running });
      await expect(async () => {
        const collectors = await api.prometheusApi.instantQuery(
          `pg_scrape_collector_success{service_id="${serviceId}"}`,
        );

        expect(collectors.map(({ metric }) => metric.collector)).toEqual(
          expect.arrayContaining(['database', 'locks', 'stat_database', 'wal']),
        );
        expect(
          collectors.filter(({ value }) => value[1] !== '1').map(({ metric }) => metric.collector),
        ).toEqual(['wal']);
      }).toPass({ timeout: Timeouts.TWO_MINUTES });
      await expect
        .poll(() => api.prometheusApi.instantQueryValue(`min(pg_up{service_id="${serviceId}"})`), {
          message: 'PostgreSQL is reported up',
          timeout: Timeouts.ONE_MINUTE,
        })
        .toEqual(1);
      await api.grafanaApi.waitForMetric(
        `pg_stat_database_xact_commit{service_id="${serviceId}"}`,
        Timeouts.ONE_MINUTE,
      );
      await api.grafanaApi.waitForMetricAbsent(`pg_wal_segments{service_id="${serviceId}"}`, 'now-5m');
    });

    await pmmTest.step('Granting pg_monitor turns WAL collection on with no change in PMM', async () => {
      postgresqlHelper.query(container, `GRANT pg_monitor TO ${user.username}`);
      await api.prometheusApi.waitForNewValue(
        `pg_scrape_collector_success{service_id="${serviceId}",collector="wal"}`,
        1,
      );
      await api.grafanaApi.waitForMetric(
        `pg_wal_segments{service_name="${serviceName}",service_id="${serviceId}"}`,
        Timeouts.ONE_MINUTE,
      );
    });
  },
);

import { expect, requirePmmClient, test } from '@helpers/test';
import * as cli from '@helpers/cli-helper';
import * as pmmAdmin from '@helpers/pmm-admin';
import * as pmmApi from '@helpers/pmm-api-helper';
import * as pmmCli from '@helpers/pmm-cli-helper';
import * as pg from '@helpers/postgresql';

const newUsername = 'new_pmmm_username';
const newPassword = 'new_pmm_user_password';
const agentPassword = 'newAgentPassword';
const pmmAgentConfig = '/usr/local/percona/pmm/config/pmm-agent.yaml';
const pmmAgentLog = '/var/log/pmm-agent.log';
const qanType = pmmAdmin.ChangeAgentType.QanPostgresqlPgstatmonitorAgent;
let containerName: string;

test.describe('pmm-admin inventory change agent for postgres_exporter and QAN pg_stat_monitor agent', { tag: '@pdpgsql-change-agent' }, () => {
  test.use({ pmmClientContainer: async ({}, use) => use(containerName) });

  let serviceName: string;
  let exporterId: string;
  let pgstatmonitorId: string;
  let socketExporterId: string;
  let socketPgstatmonitorId: string;

  const change = (flags: string) => pg.changePgAgents(containerName, qanType, exporterId, pgstatmonitorId, flags);
  const changeSocket = (flags: string) => pg.changePgAgents(containerName, qanType, socketExporterId, socketPgstatmonitorId, flags);

  test.beforeAll(async ({}) => {
    const result = await cli.exec('docker ps --format \'{{.Names}}\' | grep \'^pdpgsql_pmm_\' | head -1');
    await result.outContains('pdpgsql_pmm', 'PDPGSQL docker container should exist. please run pmm-framework with --database pdpgsql');
    containerName = result.stdout.trim();
    await requirePmmClient(containerName, '3.7.0');

    // pmm-framework registers the TCP service as <container>_<suffix> and the socket service as socket_<container>_<suffix>.
    const services = await pmmAdmin.listServices(containerName);
    const service = services.find((item) => item.service_name.startsWith(`${containerName}_`));
    const socketService = services.find((item) => item.service_name.startsWith(`socket_${containerName}_`));
    expect(service, `TCP service of ${containerName} not found`).toBeTruthy();
    expect(socketService, `Socket service of ${containerName} not found`).toBeTruthy();
    serviceName = service!.service_name;

    ({ exporterId, pgstatmonitorId } = await pmmAdmin.pgAgentIds(containerName, service!.service_id));
    ({ exporterId: socketExporterId, pgstatmonitorId: socketPgstatmonitorId } = await pmmAdmin.pgAgentIds(containerName, socketService!.service_id));
    expect(exporterId, `postgres_exporter of ${serviceName} not found`).toBeTruthy();
    expect(pgstatmonitorId, `postgresql_pgstatmonitor_agent of ${serviceName} not found`).toBeTruthy();
    expect(socketExporterId, `postgres_exporter of ${socketService!.service_name} not found`).toBeTruthy();
    expect(socketPgstatmonitorId, `postgresql_pgstatmonitor_agent of ${socketService!.service_name} not found`).toBeTruthy();

    await (await pg.psql(
      containerName,
      `DROP ROLE IF EXISTS ${newUsername}`,
      `CREATE ROLE ${newUsername} WITH LOGIN PASSWORD '${newPassword}' IN ROLE pg_monitor`,
    )).assertSuccess();
  });

  test.afterAll(async ({}) => {
    if (![exporterId, pgstatmonitorId, socketExporterId, socketPgstatmonitorId].every(Boolean)) return;

    // The other pdpgsql specs run on this container next.
    await pmmCli.runEach([
      () => pg.restoreHba(containerName),
      () => cli.execUntilPersisted(
        [...change('--username=pmm --password=pmm --tls=false'), ...changeSocket('--username=pmm --password=pmm')],
        [],
        async () => {
          for (const agentId of [exporterId, pgstatmonitorId, socketExporterId, socketPgstatmonitorId]) {
            const agent = await pmmApi.getServerAgent(agentId);
            expect(agent.username, `Username was not reset on ${agentId}`).toEqual('pmm');
            expect(agent.tls, `TLS was not turned off on ${agentId}`).toBe(false);
          }
        },
      ),
      async () => (await pg.psql(containerName, `DROP ROLE IF EXISTS ${newUsername}`)).assertSuccess(),
    ]);
  });

  test('PMM-T2270 - Verify Change agent username and password for postgres-exporter and qan-postgresql-pgstatmonitor-agent', async ({}) => {
    test.setTimeout(3 * 60_000);
    await (await pg.psql(containerName, `ALTER ROLE ${newUsername} WITH PASSWORD '${newPassword}-wrong'`)).assertSuccess();

    const agentIds = [exporterId, pgstatmonitorId, socketExporterId, socketPgstatmonitorId];
    const credentials = `--username=${newUsername} --password=${newPassword}`;
    const commands = [...change(credentials), ...changeSocket(credentials)];

    for (const command of commands) {
      await cli.expectFailure(await cli.exec(command), 'password authentication failed for user');
    }

    await (await pg.psql(containerName, `ALTER ROLE ${newUsername} WITH PASSWORD '${newPassword}'`)).assertSuccess();

    await cli.execUntilPersisted(commands, [], async () => {
      for (const agentId of agentIds) {
        expect((await pmmApi.getServerAgent(agentId)).username, `Username was not changed on ${agentId}`).toEqual(newUsername);
      }
    });
    await pmmAdmin.expectAgentsRunning(containerName, agentIds, true);
  });

  // Runs before the custom labels change: the unlabelled pg_up series would keep the service UP for the 5-minute lookback.
  test('PMM-T2273 - Verify Change agent TLS for postgres-exporter and qan-postgresql-pgstatmonitor-agent', async ({}) => {
    test.setTimeout(10 * 60_000);

    try {
      const tls = await pg.enableServerTls(containerName);
      await pmmApi.waitForServiceStatus(serviceName, 'STATUS_DOWN', 60_000);

      // Credentials go with the TLS flags: a change saved while an agent restarts can be reverted (PMM-15835).
      await cli.execUntilPersisted(
        change(`--username=${newUsername} --password=${newPassword} --tls --tls-skip-verify --tls-ca-file=${tls.ca} --tls-cert-file=${tls.cert} --tls-key-file=${tls.key}`),
        [],
        async () => {
          for (const agentId of [exporterId, pgstatmonitorId]) {
            expect((await pmmApi.getServerAgent(agentId)).tls, `TLS was not persisted on ${agentId}`).toBe(true);
          }
        },
        120_000,
      );
      // Service status follows the exporter only; the QAN agent is checked while only SSL connections are accepted.
      await pmmAdmin.expectAgentsRunning(containerName, [exporterId, pgstatmonitorId], true, 120_000);
      await pmmApi.waitForServiceStatus(serviceName, 'STATUS_UP', 120_000);
    } finally {
      await pg.restoreHba(containerName);
    }
  });

  test('PMM-T2271 - Verify Change agent custom labels for postgres-exporter and qan-postgresql-pgstatmonitor-agent', async ({}) => {
    const labels = { [exporterId]: 'qa_testing_pgexporter', [pgstatmonitorId]: 'qa_testing_pgstatmonitor' };

    await cli.execUntilPersisted(
      [
        pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.PostgresExporter, exporterId, `--custom-labels=env=${labels[exporterId]}`),
        pmmAdmin.inventoryChangeAgent(containerName, qanType, pgstatmonitorId, `--custom-labels=env=${labels[pgstatmonitorId]}`),
      ],
      ['- updated custom labels'],
      async () => {
        for (const [agentId, env] of Object.entries(labels)) {
          expect((await pmmApi.getServerAgent(agentId)).custom_labels, `Custom labels were not persisted on ${agentId}`).toEqual({ env });
        }
      },
    );
  });

  test('PMM-T2272 - Verify Change agent log level, debug, trace and json flags for postgres-exporter and qan-postgresql-pgstatmonitor-agent', async ({}) => {
    await cli.execUntilPersisted(
      change('--log-level=debug'),
      ['- changed log level to debug'],
      async () => {
        for (const agentId of [exporterId, pgstatmonitorId]) {
          expect((await pmmApi.getServerAgent(agentId)).log_level, `Log level was not persisted on ${agentId}`).toEqual('LOG_LEVEL_DEBUG');
        }
      },
    );

    for (const command of change('--debug --trace --json')) {
      await (await cli.exec(command)).assertSuccess();
    }
  });

  test('PMM-T2274 - Verify Change agent enable and disable for postgres-exporter and qan-postgresql-pgstatmonitor-agent', async ({}) => {
    // Four 120 s changes and two 60 s re-enables: the finally keeps its time even when every change runs out.
    test.setTimeout(11 * 60_000);
    const enableCases = [
      {
        flag: '--enable=false', response: '- disabled agent', running: false,
      },
      {
        flag: '--enable=true', response: '- enabled agent', running: true,
      },
      {
        flag: '--enable=false', response: '- disabled agent', running: false,
      },
      {
        flag: '--enable', response: '- enabled agent', running: true,
      },
    ];
    const agents = [
      { type: pmmAdmin.ChangeAgentType.PostgresExporter, id: exporterId },
      { type: qanType, id: pgstatmonitorId },
    ];

    try {
      for (const enableCase of enableCases) {
        await pmmAdmin.setEnabledUntilPersisted(containerName, agents, enableCase.flag, enableCase.response, enableCase.running);
      }
    } finally {
      // The later tests change these agents and expect them running.
      await pmmCli.runEach(agents.map(({ type, id }) => () => pmmAdmin.enableUntilPersisted(containerName, type, id)));
    }
  });

  test('PMM-T2275 - Verify Change agent agent password for postgres-exporter', async ({}) => {
    test.setTimeout(3 * 60_000);

    await cli.execUntilPersisted(
      [pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.PostgresExporter, exporterId, `--agent-password=${agentPassword}`)],
      [],
      async () => {
        await expect(async () => {
          await (await pmmCli.scrapeExporter(containerName, exporterId, agentPassword)).outContains('pg_up');
        }).toPass({ intervals: [2_000], timeout: 30_000 });
      },
      120_000,
    );
  });

  test('PMM-T2276 - Verify Change agent expose exporter for postgres-exporter', async ({}) => {
    test.setTimeout(3 * 60_000);

    await cli.execUntilPersisted(
      [pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.PostgresExporter, exporterId, '--expose-exporter')],
      ['- enabled expose exporter'],
      async () => {
        expect((await pmmApi.getServerAgent(exporterId)).expose_exporter, 'Expose exporter was not persisted on the postgres_exporter agent').toBe(true);
      },
    );

    await expect(async () => {
      const metrics = await pmmCli.scrapeExporterFromPmmServer(containerName, exporterId, agentPassword);
      await metrics.assertSuccess();
      await metrics.outContains('pg_up');
    }).toPass({ intervals: [2_000], timeout: 60_000 });
  });

  test('PMM-T2277 - Verify Change agent push metrics for postgres-exporter', async ({}) => {
    test.setTimeout(8 * 60_000);
    let logStart = 0;

    // pmm-framework's metrics mode auto already pushes, so pull goes first to make the push change a real one.
    for (const push of [false, true]) {
      const agentId = exporterId;
      const container = containerName;
      logStart = await pmmCli.countLogLines(container, pmmAgentLog);
      const since = new Date();

      await cli.execUntilPersisted(
        [pmmAdmin.inventoryChangeAgent(container, pmmAdmin.ChangeAgentType.PostgresExporter, agentId, `--push-metrics=${push}`)],
        [`- ${push ? 'enabled' : 'disabled'} push metrics`],
        async () => {
          expect((await pmmApi.getServerAgent(agentId)).push_metrics_enabled, `Push metrics was not set to ${push} on the postgres_exporter agent`).toBe(push);
        },
      );
      await expect(async () => {
        const line = (await cli.exec(`docker exec ${container} pmm-admin list`)).getStdOutLines().find((item) => item.includes(agentId));
        expect(line).toContain(push ? 'push' : 'pull');
      }).toPass({ intervals: [3_000], timeout: 30_000 });
      await pmmApi.expectSampleSince(`pg_up{service_name="${serviceName}"}`, since);
    }

    await (await pmmCli.vmAgentErrorsSince(containerName, logStart, pmmAgentLog)).outEquals('');
    await pmmAdmin.expectAgentsRunning(containerName, [exporterId], true);
  });

  test('PMM-T2278 - Verify Change agent disable collectors for postgres-exporter', async ({}) => {
    const collectorsToDisable = ['stat_statements', 'locks'];

    await cli.execUntilPersisted(
      [pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.PostgresExporter, exporterId, `--disable-collectors=${collectorsToDisable.join(',')}`)],
      [`- updated disabled collectors: [${collectorsToDisable.join(' ')}]`],
      async () => {
        expect((await pmmApi.getServerAgent(exporterId)).disabled_collectors, 'Disabled collectors were not persisted on the postgres_exporter agent')
          .toEqual(collectorsToDisable);
      },
    );
  });

  test('PMM-T2279 - Verify Change agent max exporter connections for postgres-exporter', async ({}) => {
    await cli.execUntilPersisted(
      [pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.PostgresExporter, exporterId, '--max-exporter-connections=10')],
      ['- changed max exporter connections to 10'],
      async () => {
        expect((await pmmApi.getServerAgent(exporterId)).max_exporter_connections, 'Max exporter connections were not persisted on the postgres_exporter agent').toEqual(10);
      },
    );

    await expect(async () => {
      expect(await pmmCli.getExporterArgs(containerName, exporterId)).toContain('--max-connections=10');
    }).toPass({ intervals: [3_000], timeout: 60_000 });
  });

  test('PMM-T2958 - Verify Change agent auto-discovery limit for postgres-exporter', async ({}) => {
    const autoDiscoveryLimit = 25;

    await cli.execUntilPersisted(
      [pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.PostgresExporter, exporterId, `--auto-discovery-limit=${autoDiscoveryLimit}`)],
      [`- changed auto-discovery limit to ${autoDiscoveryLimit}`],
      async () => {
        expect((await pmmApi.getServerAgent(exporterId)).auto_discovery_limit, 'Auto-discovery limit was not persisted on the postgres_exporter agent')
          .toEqual(autoDiscoveryLimit);
      },
    );
  });

  test('PMM-T2959 - Verify Change agent comments parsing for qan-postgresql-pgstatmonitor-agent', async ({}) => {
    const commentsParsingCases = [
      {
        disabled: false, response: '- enabled comments parsing', value: 'on',
      },
      {
        disabled: true, response: '- disabled comments parsing', value: 'off',
      },
    ];

    for (const commentsParsingCase of commentsParsingCases) {
      const agentId = pgstatmonitorId;

      await cli.execUntilPersisted(
        [pmmAdmin.inventoryChangeAgent(containerName, qanType, agentId, `--comments-parsing=${commentsParsingCase.value}`)],
        [commentsParsingCase.response],
        async () => {
          expect(
            (await pmmApi.getServerAgent(agentId)).disable_comments_parsing ?? false,
            `Comments parsing '${commentsParsingCase.value}' was not persisted on the qan_postgresql_pgstatmonitor_agent`,
          ).toEqual(commentsParsingCase.disabled);
        },
      );
    }
  });

  test('PMM-T2960 - Verify Change agent disable query examples for qan-postgresql-pgstatmonitor-agent', async ({}) => {
    await cli.execUntilPersisted(
      [pmmAdmin.inventoryChangeAgent(containerName, qanType, pgstatmonitorId, '--disable-query-examples')],
      ['- disabled query examples'],
      async () => {
        expect((await pmmApi.getServerAgent(pgstatmonitorId)).query_examples_disabled, 'Query examples were not disabled on the qan_postgresql_pgstatmonitor_agent')
          .toEqual(true);
      },
    );
  });

  test('PMM-T2961 - Verify Change agent max query length for qan-postgresql-pgstatmonitor-agent', async ({}) => {
    const maxQueryLength = 2_048;

    await cli.execUntilPersisted(
      [pmmAdmin.inventoryChangeAgent(containerName, qanType, pgstatmonitorId, `--max-query-length=${maxQueryLength}`)],
      [`- changed max query length to ${maxQueryLength}`],
      async () => {
        expect((await pmmApi.getServerAgent(pgstatmonitorId)).max_query_length, 'Max query length was not persisted on the qan_postgresql_pgstatmonitor_agent')
          .toEqual(maxQueryLength);
      },
    );
  });

  test('PMM-T2962 - Verify Change agent skip connection check for postgres-exporter and qan-postgresql-pgstatmonitor-agent', async ({}) => {
    test.setTimeout(5 * 60_000);

    // The exporter keeps running without a database connection; the QAN agent waits for one.
    await cli.execUntilPersisted(
      change('--password=invalid_skip_check_password --skip-connection-check'),
      ['agent configuration updated.'],
      async () => {
        await expect(async () => {
          const status = (await cli.exec(`docker exec ${containerName} pmm-admin status`)).getStdOutLines().find((line) => line.includes(pgstatmonitorId));
          expect(status, `pmm-agent does not report ${pgstatmonitorId}`).toBeTruthy();
          expect(status, 'The QAN agent still runs with the invalid password').not.toContain('Running');
        }).toPass({ intervals: [2_000], timeout: 30_000 });
      },
      90_000,
    );

    await cli.execUntilPersisted(
      change(`--username=${newUsername} --password=${newPassword}`),
      [],
      () => pmmAdmin.expectAgentsRunning(containerName, [exporterId, pgstatmonitorId], true, 30_000),
      150_000,
    );
  });

  test('PMM-T2280 - Verify Change agent pmm-agent listen port for postgres-exporter and qan-postgresql-pgstatmonitor-agent', async ({}) => {
    test.setTimeout(4 * 60_000);

    try {
      await (await cli.exec(`docker exec ${containerName} sed -i 's/listen-port: 7777/listen-port: 7778/' ${pmmAgentConfig}`)).assertSuccess();
      // pmm-framework runs pmm-agent as a systemd unit in the PDPGSQL image.
      await (await cli.exec(`docker exec ${containerName} systemctl restart pmm-agent`)).assertSuccess();

      await expect(async () => {
        for (const command of change('--pmm-agent-listen-port=7778')) {
          await (await cli.exec(command)).assertSuccess();
        }
      }).toPass({ intervals: [5_000], timeout: 120_000 });
    } finally {
      await (await cli.exec(`docker exec ${containerName} sed -i 's/listen-port: 7778/listen-port: 7777/' ${pmmAgentConfig}`)).assertSuccess();
      await (await cli.exec(`docker exec ${containerName} systemctl restart pmm-agent`)).assertSuccess();
      await pmmAdmin.expectAgentsRunning(containerName, [exporterId, pgstatmonitorId], true, 120_000);
    }
  });

  test('PMM-T2963 - Verify Change agent server URL and server insecure TLS for postgres-exporter and qan-postgresql-pgstatmonitor-agent', async ({}) => {
    const adminPassword = process.env.ADMIN_PASSWORD || 'admin';
    const serverUrl = cli.shellQuote(`https://admin:${encodeURIComponent(adminPassword)}@pmm-server:8443/`);

    for (const command of change(`--server-url=${serverUrl}`)) {
      await cli.expectFailure(await cli.exec(command), 'tls: failed to verify certificate:');
    }

    for (const command of change(`--server-url=${serverUrl} --server-insecure-tls`)) {
      const output = await cli.exec(command);
      await output.assertSuccess();
      await output.outContains('agent configuration updated.');
    }
  });
});

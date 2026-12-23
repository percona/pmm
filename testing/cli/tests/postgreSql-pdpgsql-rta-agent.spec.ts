import { expect, requirePmmClient, test } from '@helpers/test';
import * as cli from '@helpers/cli-helper';
import * as pmmAdmin from '@helpers/pmm-admin';
import * as pmmApi from '@helpers/pmm-api-helper';
import * as pmmCli from '@helpers/pmm-cli-helper';
import * as pg from '@helpers/postgresql';

let containerName: string;

// pmm-admin has no add or change agent command for the RTA PostgreSQL agent (a documented Technical Preview limitation):
// PMM Server creates it when the service's RTA session starts, and changes of the service's other agents reach it.
test.describe('PD PostgreSQL RTA PostgreSQL agent in pmm-admin', { tag: '@pdpgsql-rta-agent' }, () => {
  test.describe.configure({ mode: 'serial' });
  test.use({ pmmClientContainer: async ({}, use) => use(containerName) });

  const serviceName = 'pdpgsql_rta_agent_service';
  const firstUser = { username: 'rta_pg_first_user', password: 'rta_pg_first_password' };
  const secondUser = { username: 'rta_pg_second_user', password: 'rta_pg_second_password' };
  const thirdUser = { username: 'rta_pg_third_user', password: 'rta_pg_third_password' };

  let setupStarted = false;
  let serviceId: string;
  let exporterId: string;
  let pgstatmonitorId: string;
  let rtaAgentId: string;

  const rtaAgent = () => pmmApi.getServerAgent(rtaAgentId);
  const rtaSession = async () => (await pmmApi.listRtaSessions()).find((session) => session.service_id === serviceId);
  const rtaAgentsOfService = async () => (await pmmAdmin.listAgents(containerName))
    .filter((agent) => agent.service_id === serviceId && agent.agent_type === 'AGENT_TYPE_RTA_POSTGRESQL_AGENT')
    .map((agent) => agent.agent_id);
  const changeExporter = (flags: string) => pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.PostgresExporter, exporterId, flags);
  const changeQan = (flags: string) => pmmAdmin.inventoryChangeAgent(
    containerName,
    pmmAdmin.ChangeAgentType.QanPostgresqlPgstatmonitorAgent,
    pgstatmonitorId,
    flags,
  );

  test.beforeAll(async ({}) => {
    test.setTimeout(4 * 60_000);
    const result = await cli.exec('docker ps --format \'{{.Names}}\' | grep \'^pdpgsql_pmm_\' | head -1');
    await result.outContains('pdpgsql_pmm', 'PDPGSQL docker container should exist. please run pmm-framework with --database pdpgsql');
    containerName = result.stdout.trim();
    await requirePmmClient(containerName, '3.12.0');

    setupStarted = true;
    await (await pg.psql(
      containerName,
      ...[firstUser, secondUser, thirdUser].flatMap(({ username, password }) => [
        `DROP ROLE IF EXISTS ${username}`,
        `CREATE ROLE ${username} WITH LOGIN PASSWORD '${password}' IN ROLE pg_monitor`,
      ]),
    )).assertSuccess();
    await (await cli.exec(`docker exec ${containerName} pmm-admin remove postgresql ${serviceName} || true`)).assertSuccess();
    const output = await cli.exec(
      `docker exec ${containerName} pmm-admin add postgresql --query-source=pgstatmonitor --username=${firstUser.username} --password=${firstUser.password} ${serviceName} 127.0.0.1:5432`,
    );
    await output.assertSuccess();
    serviceId = output.stdout.match(/Service ID\s*:\s*(\S+)/)?.[1] ?? '';
    expect(serviceId, `Service ID not found in: ${output.stdout}`).toBeTruthy();
    ({ exporterId, pgstatmonitorId } = await pmmAdmin.pgAgentIds(containerName, serviceId));
    expect(exporterId, `postgres_exporter of ${serviceName} not found`).toBeTruthy();
    expect(pgstatmonitorId, `postgresql_pgstatmonitor_agent of ${serviceName} not found`).toBeTruthy();
  });

  // The other pdpgsql specs run on this container next.
  test.afterAll(async ({}) => {
    if (!setupStarted) return;

    await pmmCli.runEach([
      async () => {
        if (serviceId) await pmmApi.stopRtaSession(serviceId);
      },
      () => pg.restoreHba(containerName),
      async () => {
        if ((await pmmAdmin.listServices(containerName)).some((service) => service.service_name === serviceName)) {
          await pmmAdmin.removePGService(containerName, serviceName);
        }
      },
      async () => (await pg.psql(containerName, ...[firstUser, secondUser, thirdUser].map(({ username }) => `DROP ROLE IF EXISTS ${username}`))).assertSuccess(),
    ]);
  });

  test('PMM-T3022 - Verify an RTA session creates a running RTA PostgreSQL agent that pmm-admin lists', async ({}) => {
    test.setTimeout(4 * 60_000);
    expect(await rtaAgentsOfService(), `${serviceName} has an RTA agent before its first session`).toEqual([]);

    const session = await pmmApi.startRtaSession(serviceId);
    expect(session.service_type).toEqual('SERVICE_TYPE_POSTGRESQL_SERVICE');

    await expect(async () => {
      [rtaAgentId] = await rtaAgentsOfService();
      expect(rtaAgentId, `pmm-admin list shows no rta_postgresql_agent for ${serviceName}`).toBeTruthy();
    }).toPass({ intervals: [2_000], timeout: 30_000 });
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId]);

    for (const agentType of ['rta-postgresql-agent', 'rta_postgresql_agent', 'AGENT_TYPE_RTA_POSTGRESQL_AGENT']) {
      const service = serviceId;
      const output = await cli.exec(`docker exec ${containerName} pmm-admin inventory list agents --service-id=${service} --agent-type=${agentType}`);
      await output.assertSuccess();
      const rows = output.getStdOutLines().filter((line) => line.includes(service));
      expect(rows, `--agent-type=${agentType} lists the RTA agent alone`).toHaveLength(1);
      expect(rows[0]).toMatch(new RegExp(`^rta_postgresql_agent\\s+Running\\s+${rtaAgentId}\\b`));
    }

    const agent = await rtaAgent();
    expect(agent.username, 'The rta_postgresql_agent did not take the service\'s credentials').toEqual(firstUser.username);
    // The collect interval is fixed for PostgreSQL.
    expect((agent.rta_options as { collect_interval?: string }).collect_interval).toEqual('2s');
    expect(session.collect_interval).toEqual('2s');
    await pg.expectRtaConnectedAs(containerName, serviceId, firstUser.username);
  });

  test('PMM-T3023 - Verify stopping and starting the RTA session disables and enables the same RTA PostgreSQL agent', async ({}) => {
    test.setTimeout(4 * 60_000);
    await pmmApi.stopRtaSession(serviceId);
    await pmmAdmin.expectAgentsRunning(containerName, [rtaAgentId], false);
    expect((await rtaAgent()).disabled, 'Stopping the session did not disable the rta_postgresql_agent').toBe(true);
    expect(await rtaSession(), 'A stopped session is still listed').toBeUndefined();

    await pmmApi.startRtaSession(serviceId);
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId]);
    expect(await rtaAgentsOfService(), 'Starting the session again created another RTA agent').toEqual([rtaAgentId]);
    await pg.expectRtaConnectedAs(containerName, serviceId, firstUser.username);
  });

  test('PMM-T3024 - Verify Change agent username and password of postgres-exporter also changes the RTA PostgreSQL agent', async ({}) => {
    test.setTimeout(4 * 60_000);
    await cli.expectFailure(
      await cli.exec(changeExporter(`--username=${secondUser.username} --password=${secondUser.password}-wrong`)),
      'password authentication failed for user',
    );
    expect((await rtaAgent()).username, 'A rejected change replaced the username of the rta_postgresql_agent').toEqual(firstUser.username);

    // PMM Server moves an RTA agent along only while its username and password equal the ones the exporter had.
    await cli.execUntilPersisted(
      [changeExporter(`--username=${secondUser.username} --password=${secondUser.password}`)],
      ['- updated username', '- updated password'],
      async () => {
        expect((await pmmApi.getServerAgent(exporterId)).username, 'Username was not persisted on the postgres_exporter').toEqual(secondUser.username);
        expect((await rtaAgent()).username, 'Username did not reach the rta_postgresql_agent').toEqual(secondUser.username);
      },
    );
    expect((await pmmApi.getServerAgent(pgstatmonitorId)).username, 'The exporter change reached the QAN agent').toEqual(firstUser.username);
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [exporterId, rtaAgentId]);
    await pg.expectRtaConnectedAs(containerName, serviceId, secondUser.username);

    // The QAN agent has other credentials than the RTA agent now, so changing them leaves the RTA agent alone.
    for (const user of [thirdUser, secondUser]) {
      const qanId = pgstatmonitorId;

      await cli.execUntilPersisted(
        [changeQan(`--username=${user.username} --password=${user.password}`)],
        ['- updated username'],
        async () => {
          expect((await pmmApi.getServerAgent(qanId)).username, 'Username was not persisted on the QAN agent').toEqual(user.username);
        },
      );
      expect((await rtaAgent()).username, `The QAN agent change to ${user.username} reached the rta_postgresql_agent`).toEqual(secondUser.username);
    }
    await pg.expectRtaConnectedAs(containerName, serviceId, secondUser.username);
  });

  test('PMM-T3025 - Verify a password rotated with Change agent of the QAN agent recovers a failed RTA PostgreSQL session', async ({}) => {
    test.setTimeout(5 * 60_000);
    const rotatedPassword = 'rta_pg_rotated_password';

    // A session started again reconnects, so it fails on the password rotated in the database.
    await pmmApi.stopRtaSession(serviceId);
    await pmmAdmin.expectAgentsRunning(containerName, [rtaAgentId], false);
    await (await pg.psql(containerName, `ALTER ROLE ${secondUser.username} PASSWORD '${rotatedPassword}'`)).assertSuccess();
    await pmmApi.startRtaSession(serviceId);
    await expect(async () => {
      const session = await rtaSession();
      expect(session?.status, `RTA session of ${serviceName}`).toEqual('SESSION_STATUS_ERROR');
      expect(session?.status_message).toContain('password authentication failed for user');
    }).toPass({ intervals: [2_000], timeout: 60_000 });

    // The RTA agent shares the QAN agent's credentials since PMM-T3024, so the QAN change reaches it.
    await cli.execUntilPersisted(
      [changeQan(`--password=${rotatedPassword}`)],
      ['- updated password'],
      () => pg.expectRtaConnectedAs(containerName, serviceId, secondUser.username),
      120_000,
    );
    secondUser.password = rotatedPassword;

    await cli.execUntilPersisted(
      [changeExporter(`--password=${rotatedPassword}`)],
      ['- updated password'],
      () => pmmAdmin.expectAgentsRunning(containerName, [exporterId], true, 30_000),
      120_000,
    );
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [exporterId, pgstatmonitorId, rtaAgentId]);
  });

  test('PMM-T3026 - Verify pmm-admin update postgresql gives the RTA PostgreSQL agent TLS and log level', async ({}) => {
    test.setTimeout(12 * 60_000);
    let untrustedCertificate = false;
    const restartRtaSession = async () => {
      await pmmApi.stopRtaSession(serviceId);
      await pmmAdmin.expectAgentsRunning(containerName, [rtaAgentId], false);
      await pmmApi.startRtaSession(serviceId);
    };

    try {
      const tls = await pg.enableServerTls(containerName);
      await expect(async () => {
        expect((await rtaSession())?.status, 'The RTA session kept running without TLS on a TLS-only server').toEqual('SESSION_STATUS_ERROR');
      }).toPass({ intervals: [3_000], timeout: 120_000 });

      await pmmAdmin.updateServiceUntilPersisted(
        containerName,
        'postgresql',
        `--service-id=${serviceId} --tls --tls-skip-verify --tls-ca-file=${tls.ca} --tls-cert-file=${tls.cert} --tls-key-file=${tls.key} --log-level=debug`,
        async () => {
          for (const agentId of [exporterId, pgstatmonitorId]) {
            expect((await pmmApi.getServerAgent(agentId)).tls, `TLS was not persisted on ${agentId}`).toBe(true);
          }
          const agent = await rtaAgent();
          expect(agent.tls, 'TLS did not reach the rta_postgresql_agent').toBe(true);
          expect(agent.tls_skip_verify, 'TLS skip verification did not reach the rta_postgresql_agent').toBe(true);
          // Stored only: pmm-agent runs the RTA agent at its own log level.
          expect(agent.log_level, 'Log level did not reach the rta_postgresql_agent').toEqual('LOG_LEVEL_DEBUG');
        },
      );
      await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [exporterId, pgstatmonitorId, rtaAgentId], 120_000);
      await pg.expectRtaConnectedAs(containerName, serviceId, secondUser.username);

      // Without skip verification the agents connect with sslmode=verify-ca, so the CA file has to verify the server.
      await pmmAdmin.updateServiceUntilPersisted(containerName, 'postgresql', `--service-id=${serviceId} --tls-skip-verify=false`, async () => {
        expect((await rtaAgent()).tls_skip_verify, 'TLS skip verification is still on for the rta_postgresql_agent').toBe(false);
      });
      await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [exporterId, pgstatmonitorId, rtaAgentId], 120_000);
      await pg.expectRtaConnectedAs(containerName, serviceId, secondUser.username);

      // A reconnection passes with the right CA whether or not the agent verifies, so the server switches to a certificate it cannot.
      untrustedCertificate = true;
      await pg.serveServerCertificate(containerName, false);
      await restartRtaSession();
      await expect(async () => {
        const session = await rtaSession();
        expect(session?.status, `RTA session of ${serviceName} on a server certificate its CA does not verify`).toEqual('SESSION_STATUS_ERROR');
        expect(session?.status_message).toContain('certificate signed by unknown authority');
      }).toPass({ intervals: [2_000], timeout: 60_000 });

      await pg.serveServerCertificate(containerName, true);
      untrustedCertificate = false;
      await restartRtaSession();
      await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId], 120_000);
      await pg.expectRtaConnectedAs(containerName, serviceId, secondUser.username);
    } finally {
      await pmmCli.runEach([
        async () => {
          if (untrustedCertificate) await pg.serveServerCertificate(containerName, true);
        },
        () => pg.restoreHba(containerName),
        () => pmmAdmin.updateServiceUntilPersisted(containerName, 'postgresql', `--service-id=${serviceId} --tls=false --tls-skip-verify=false`, async () => {
          expect((await rtaAgent()).tls, 'TLS is still on for the rta_postgresql_agent').toBe(false);
        }),
      ]);
    }

    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId], 120_000);
  });

  test('PMM-T3034 - Verify pmm-admin update postgresql changes the credentials of the RTA PostgreSQL agent', async ({}) => {
    test.setTimeout(5 * 60_000);
    await pmmAdmin.updateServiceUntilPersisted(
      containerName,
      'postgresql',
      `--service-id=${serviceId} --username=${thirdUser.username} --password=${thirdUser.password}`,
      async () => {
        for (const agentId of [exporterId, pgstatmonitorId]) {
          expect((await pmmApi.getServerAgent(agentId)).username, `Username was not persisted on ${agentId}`).toEqual(thirdUser.username);
        }
        expect((await rtaAgent()).username, 'Username did not reach the rta_postgresql_agent').toEqual(thirdUser.username);
      },
    );
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [exporterId, pgstatmonitorId, rtaAgentId]);
    await pg.expectRtaConnectedAs(containerName, serviceId, thirdUser.username);
  });

  test('PMM-T3035 - Verify Change agent of postgres-exporter with skip connection check passes a refused password to the RTA PostgreSQL agent until a valid one is set', async ({}) => {
    test.setTimeout(5 * 60_000);
    await cli.execUntilPersisted(
      [changeExporter('--password=rta_pg_refused_password --skip-connection-check')],
      ['- updated password'],
      async () => {
        await expect(async () => {
          const session = await rtaSession();
          expect(session?.status, `RTA session of ${serviceName}`).toEqual('SESSION_STATUS_ERROR');
          expect(session?.status_message).toContain(`password authentication failed for user "${thirdUser.username}"`);
        }).toPass({ intervals: [2_000], timeout: 60_000 });
      },
      120_000,
    );

    // The RTA agent still has the exporter's previous password, so the valid one reaches it too.
    await cli.execUntilPersisted(
      [changeExporter(`--password=${thirdUser.password}`)],
      ['- updated password'],
      () => pg.expectRtaConnectedAs(containerName, serviceId, thirdUser.username),
      150_000,
    );
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [exporterId, rtaAgentId]);
  });

  test('PMM-T3027 - Verify pmm-admin inventory change agent has no command for the RTA PostgreSQL agent and refuses its ID for other agent types', async ({}) => {
    const before = await rtaAgent();

    const output = await cli.exec(`docker exec ${containerName} pmm-admin inventory change agent rta-postgresql-agent ${rtaAgentId} --log-level=info`);
    expect(output.code, 'Kong usage errors exit with 80').toEqual(80);
    expect(output.stderr.text).toContain('pmm-admin: error: unexpected argument rta-postgresql-agent');

    for (const { type, expected } of [
      { type: pmmAdmin.ChangeAgentType.PostgresExporter, expected: 'postgres_exporter' },
      { type: pmmAdmin.ChangeAgentType.RtaMysqlAgent, expected: 'rta-mysql-agent' },
    ]) {
      await cli.expectFailure(
        await cli.exec(pmmAdmin.inventoryChangeAgent(containerName, type, rtaAgentId, '--log-level=info')),
        `Agent with ID ${rtaAgentId} has type rta-postgresql-agent, expected ${expected}.`,
      );
    }

    expect(await rtaAgent(), 'A rejected change altered the rta_postgresql_agent').toEqual(before);
  });

  test('PMM-T3028 - Verify pmm-admin inventory remove agent removes the RTA PostgreSQL agent and the next session creates a new one', async ({}) => {
    test.setTimeout(4 * 60_000);
    const output = await cli.exec(`docker exec ${containerName} pmm-admin inventory remove agent ${rtaAgentId}`);
    await output.assertSuccess();
    await output.outContains('Agent removed.');

    expect(await rtaAgentsOfService(), 'The removed agent is still listed').toEqual([]);
    expect(await rtaSession(), 'The session of the removed agent is still listed').toBeUndefined();

    const removedAgentId = rtaAgentId;
    await pmmApi.startRtaSession(serviceId);
    await expect(async () => {
      [rtaAgentId] = await rtaAgentsOfService();
      expect(rtaAgentId, 'The new session created no rta_postgresql_agent').toBeTruthy();
    }).toPass({ intervals: [2_000], timeout: 30_000 });
    expect(rtaAgentId, 'The new session brought back the removed agent').not.toEqual(removedAgentId);
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId]);
    expect((await rtaAgent()).username, 'The new agent did not take the current credentials').toEqual(thirdUser.username);
    await pg.expectRtaConnectedAs(containerName, serviceId, thirdUser.username);
  });
});

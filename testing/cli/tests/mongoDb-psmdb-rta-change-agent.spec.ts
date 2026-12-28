import { setTimeout as sleep } from 'node:timers/promises';
import { expect, requirePmmClient, test } from '@helpers/test';
import * as cli from '@helpers/cli-helper';
import * as pmmAdmin from '@helpers/pmm-admin';
import * as mongo from '@helpers/mongo';
import * as pmmApi from '@helpers/pmm-api-helper';
import * as pmmCli from '@helpers/pmm-cli-helper';
import { clientCredentialsFlags, gssapi, mongoConnection } from '@helpers/constants';
import { versionBelow } from '@helpers/versionGates';

const containerName = 'rs101';
const replIpPort = 'rs101:27017';
const mongoUri = 'mongodb://root:root@localhost:27017/?authSource=admin&directConnection=true';

test.describe('PSMDB pmm-admin inventory change agent for the RTA MongoDB agent', { tag: '@psmdb' }, () => {
  test.describe.configure({ mode: 'serial' });
  test.use({ pmmClientContainer: containerName });

  const serviceName = 'mongo_rta_change_agent_service';
  const newUsername = 'new_rta_username';
  const newPassword = 'new_rta_user_password';
  const adminPassword = process.env.ADMIN_PASSWORD || 'admin';
  const mongodSysconfigBackup = '/tmp/mongod.sysconfig.rta.orig';
  const dropNewUser = `if (db.getSiblingDB("admin").getUser("${newUsername}")) db.getSiblingDB("admin").dropUser("${newUsername}");`;

  let setupStarted = false;
  let rtaAgentId: string;
  let mongodTlsEnabled = false;
  let pmmAgentListenPortChanged = false;

  const change = (flags: string) => pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.RtaMongodbAgent, rtaAgentId, flags);

  test.beforeAll(async ({}) => {
    test.skip(gssapi.enabled === 'true', 'Changes the agent to SCRAM users and TLS, which the GSSAPI setup does not use');

    const result = await cli.exec(`docker ps | grep ${containerName} | awk '{print $NF}'`);
    await result.outContains(containerName, 'PSMDB rs101 docker container should exist. please run pmm-framework with --database psmdb,SETUP_TYPE=pss');
    await requirePmmClient(containerName, '3.7.0');

    setupStarted = true;
    await pmmAdmin.addMongoServiceAgents(containerName, `${clientCredentialsFlags} --query-source=none`, serviceName, replIpPort);
    const serviceId = await pmmAdmin.getServiceId(containerName, serviceName);
    const pmmAgentId = (await pmmAdmin.listAgents(containerName)).find((agent) => agent.agent_type === 'AGENT_TYPE_PMM_AGENT')?.agent_id;
    expect(pmmAgentId, `pmm-agent of ${containerName} not found`).toBeTruthy();

    const output = await cli.exec(`docker exec ${containerName} pmm-admin inventory add agent rta-mongodb-agent ${pmmAgentId} ${serviceId} ${mongoConnection.username} --password=${mongoConnection.password}`);
    await output.assertSuccess();
    rtaAgentId = output.stdout.match(/^Agent ID\s*:\s*(\S+)/m)?.[1] ?? '';
    expect(rtaAgentId, `Agent ID not found in: ${output.stdout}`).toBeTruthy();
    await pmmAdmin.expectAgentsRunning(containerName, [rtaAgentId], true);
  });

  test.afterAll(async ({}) => {
    if (!setupStarted) return;

    await pmmCli.runEach([
      async () => {
        if (pmmAgentListenPortChanged) await pmmCli.setPmmAgentListenPort(containerName, 7778, 7777);
      },
      async () => {
        if (mongodTlsEnabled) await mongo.restoreMongodOptions(containerName, mongoUri, mongodSysconfigBackup);
      },
      async () => {
        if ((await pmmAdmin.listServices(containerName)).some((service) => service.service_name === serviceName)) {
          await pmmAdmin.removeMongoService(containerName, serviceName);
        }
      },
      () => mongo.runOnPrimary(containerName, mongoUri, dropNewUser),
    ]);
  });

  test('PMM-T2311 - Verify RTA Change agent username and password', async ({}) => {
    const monitoringRoles = '[ { role: "explainRole", db: "admin" }, { role: "clusterMonitor", db: "admin" }, { role: "read", db: "local" } ]';

    await mongo.runOnPrimary(containerName, mongoUri, `${dropNewUser} db.getSiblingDB("admin").createUser({ user: "${newUsername}", pwd: "${newPassword}-wrong", roles: ${monitoringRoles} })`);

    await test.step('A wrong password is rejected', async (step) => {
      // The client version stands in for PMM Server's, which is never older than its client.
      step.skip(versionBelow(await pmmAdmin.getPmmAdminVersion(containerName), '3.9.0'), 'PMM Server checks the connection on change from 3.9.0');
      await cli.expectFailure(await cli.exec(change(`--username=${newUsername} --password=${newPassword}`)), 'Authentication failed');
    });

    await mongo.runOnPrimary(containerName, mongoUri, `db.getSiblingDB("admin").changeUserPassword("${newUsername}", "${newPassword}")`);
    await cli.execUntilPersisted(
      [change(`--username=${newUsername} --password=${newPassword}`)],
      ['- updated username', '- updated password'],
      async () => {
        expect((await pmmApi.getServerAgent(rtaAgentId)).username, 'Username was not persisted on the rta_mongodb_agent').toEqual(newUsername);
      },
    );

    await pmmAdmin.expectAgentsRunning(containerName, [rtaAgentId], true);
  });

  test('PMM-T2312 - Verify RTA Change agent custom labels', async ({}) => {
    await cli.execUntilPersisted(
      [change('--custom-labels=env=qa_testing_rta,team=pmm_qa')],
      ['Custom labels : env=qa_testing_rta, team=pmm_qa', '- updated custom labels'],
      async () => {
        expect((await pmmApi.getServerAgent(rtaAgentId)).custom_labels, 'Custom labels were not persisted on the rta_mongodb_agent')
          .toEqual({ env: 'qa_testing_rta', team: 'pmm_qa' });
      },
    );

    await cli.execUntilPersisted(
      [change('--custom-labels=')],
      ['Custom labels : (none)', '- custom labels are removed'],
      async () => {
        expect((await pmmApi.getServerAgent(rtaAgentId)).custom_labels ?? {}, 'Custom labels were not removed from the rta_mongodb_agent').toEqual({});
      },
    );
  });

  test('PMM-T2313 - Verify RTA Change agent log level', async ({}) => {
    // Unlike the exporters, the RTA agent also takes the fatal log level.
    for (const level of ['fatal', 'debug']) {
      const agentId = rtaAgentId;

      await cli.execUntilPersisted(
        [change(`--log-level=${level}`)],
        [`- changed log level to ${level}`],
        async () => {
          expect((await pmmApi.getServerAgent(agentId)).log_level, `Log level ${level} was not persisted on the rta_mongodb_agent`).toEqual(`LOG_LEVEL_${level.toUpperCase()}`);
        },
      );
    }
  });

  test('PMM-T2314 - Verify RTA Change agent debug trace and json', async ({}) => {
    const output = await cli.exec(change('--debug --trace --json'));
    await output.assertSuccess();
    await output.outContains(rtaAgentId);
  });

  test('PMM-T2315 - Verify RTA Change agent enable true false', async ({}) => {
    test.setTimeout(9 * 60_000);
    const agents = [{ type: pmmAdmin.ChangeAgentType.RtaMongodbAgent, id: rtaAgentId }];

    for (const flag of ['--enable=false', '--enable=true', '--enable=false', '--enable']) {
      const running = flag !== '--enable=false';
      await pmmAdmin.setEnabledUntilPersisted(containerName, agents, flag, running ? '- enabled agent' : '- disabled agent', running);
    }
  });

  test('PMM-T2316 - Verify RTA Change agent collect interval', async ({}) => {
    const collectInterval = '5s';

    await cli.execUntilPersisted(
      [change(`--collect-interval=${collectInterval}`)],
      [`Collect interval : ${collectInterval}`, `- changed collect interval to ${collectInterval}`],
      async () => {
        const rtaOptions = (await pmmApi.getServerAgent(rtaAgentId)).rta_options as { collect_interval?: string } | undefined;
        expect(rtaOptions?.collect_interval, 'Collect interval was not persisted on the rta_mongodb_agent').toEqual(collectInterval);
      },
    );

    await pmmAdmin.expectAgentsRunning(containerName, [rtaAgentId], true);
  });

  test('PMM-T2317 - Verify RTA Change agent skip connection check', async ({}) => {
    test.setTimeout(5 * 60_000);
    const rtaStatus = async () => {
      const line = (await cli.exec(`docker exec ${containerName} pmm-admin status`)).getStdOutLines().find((item) => item.includes(rtaAgentId));
      expect(line, `pmm-agent does not report ${rtaAgentId}`).toBeTruthy();

      return line!;
    };
    // The agent pings MongoDB once when it starts and ends when that fails, and Done clears its status.
    const active = /\b(Starting|Running|Stopping|Waiting)\b/;

    await cli.execUntilPersisted(
      [change('--password=invalid_skip_check_password --skip-connection-check')],
      ['agent configuration updated.'],
      async () => {
        await expect(async () => {
          expect(await rtaStatus(), 'The RTA agent did not end on the invalid password').not.toMatch(active);
        }).toPass({ intervals: [2_000], timeout: 30_000 });
        // A restart with a working password only passes through no status on its way to Running.
        await sleep(5_000);
        expect(await rtaStatus(), 'The RTA agent started again, so its password still works').not.toMatch(active);
      },
      90_000,
    );

    await cli.execUntilPersisted(
      [change(`--username=${newUsername} --password=${newPassword}`)],
      ['- updated password'],
      () => pmmAdmin.expectAgentsRunning(containerName, [rtaAgentId], true, 30_000),
      150_000,
    );
  });

  test('PMM-T2318 - Verify RTA Change agent tls', async ({}) => {
    test.setTimeout(12 * 60_000);
    mongodTlsEnabled = true;
    await mongo.requireMongodTls(containerName, mongoUri, mongodSysconfigBackup);

    // The client key is unencrypted, so the driver ignores --tls-certificate-key-file-password and the connection check still passes.
    const tlsFlags = '--tls --tls-skip-verify --tls-certificate-key-file=/certs/client.pem --tls-certificate-key-file-password=client_key_password --tls-ca-file=/certs/ca-certs.pem';

    // rs101 has just restarted and is cut off from the replica set, so auth can briefly fail; the retry covers that too.
    await cli.execUntilPersisted(
      [change(tlsFlags)],
      ['TLS enabled : true', '- updated TLS certificate key password'],
      async () => {
        expect((await pmmApi.getServerAgent(rtaAgentId)).tls, 'TLS was not persisted on the rta_mongodb_agent').toBe(true);
      },
      120_000,
    );
    await pmmAdmin.expectAgentsRunning(containerName, [rtaAgentId], true, 120_000);

    // The server certificate names rs101, so the agent can also verify it against the CA.
    await cli.execUntilPersisted(
      [change('--tls-skip-verify=false')],
      ['- disabled TLS skip verification'],
      async () => {
        expect((await pmmApi.getServerAgent(rtaAgentId)).tls_skip_verify, 'TLS skip verification is still on for the rta_mongodb_agent').toBe(false);
      },
      120_000,
    );
    await pmmAdmin.expectAgentsRunning(containerName, [rtaAgentId], true, 120_000);

    // SCRAM-SHA-256 is not in the server's authenticationMechanisms, so only check the flag is accepted, then reset it.
    const authMechanism = 'SCRAM-SHA-256';
    const output = await cli.exec(change(`--authentication-mechanism=${authMechanism} --skip-connection-check`));
    await output.assertSuccess();
    await output.outContains(`- changed authentication mechanism to ${authMechanism}`);

    await (await cli.exec(change('--authentication-mechanism= --skip-connection-check'))).assertSuccess();
    await pmmAdmin.expectAgentsRunning(containerName, [rtaAgentId], true, 120_000);
  });

  test('PMM-T2988 - Verify RTA Change agent pmm-agent listen port', async ({}) => {
    pmmAgentListenPortChanged = true;
    await pmmCli.setPmmAgentListenPort(containerName, 7777, 7778);

    await cli.execUntilPersisted(
      [change('--log-level=info --pmm-agent-listen-port=7778')],
      ['- changed log level to info'],
      async () => {
        expect((await pmmApi.getServerAgent(rtaAgentId)).log_level, 'Log level was not persisted on the rta_mongodb_agent').toEqual('LOG_LEVEL_INFO');
      },
    );
  });

  test('PMM-T2987 - Verify RTA Change agent server URL and server insecure TLS', async ({}) => {
    const serverUrl = cli.shellQuote(`https://admin:${encodeURIComponent(adminPassword)}@pmm-server:8443/`);

    await cli.expectFailure(await cli.exec(change(`--server-url=${serverUrl} --pmm-agent-listen-port=7778`)), 'tls: failed to verify certificate:');

    const output = await cli.exec(change(`--server-url=${serverUrl} --server-insecure-tls --pmm-agent-listen-port=7778`));
    await output.assertSuccess();
    await output.outContains('agent configuration updated.');
  });
});

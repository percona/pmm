import { expect, requirePmmClient, test } from '@helpers/test';
import * as cli from '@helpers/cli-helper';
import { psConnection } from '@helpers/constants';
import * as mysql from '@helpers/mysql';
import * as pmmAdmin from '@helpers/pmm-admin';
import * as pmmApi from '@helpers/pmm-api-helper';
import * as pmmCli from '@helpers/pmm-cli-helper';

let containerName: string;

test.describe('MySQL pmm-admin inventory change agent for the RTA MySQL agent', { tag: '@mysql-rta-change-agent' }, () => {
  test.describe.configure({ mode: 'serial' });
  test.use({ pmmClientContainer: async ({}, use) => use(containerName) });

  const serviceName = 'mysql_rta_change_agent_service';
  const newUsername = 'new_rta_mysql_username';
  const newPassword = 'new_rta_mysql_user_password';
  const sharedUsername = 'rta_mysql_shared_username';
  const sharedPassword = 'rta_mysql_shared_user_password';
  const x509Username = 'rta_mysql_x509_username';
  const x509Password = 'rta_mysql_x509_user_password';
  const adminPassword = process.env.ADMIN_PASSWORD || 'admin';

  let setupStarted = false;
  let serviceId: string;
  let exporterId: string;
  let rtaAgentId: string;
  let secureTransportRequired = false;
  let pmmAgentListenPortChanged = false;

  const change = (flags: string) => pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.RtaMysqlAgent, rtaAgentId, flags);
  const changeExporter = (flags: string) => pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.MysqldExporter, exporterId, flags);
  const rtaAgent = () => pmmApi.getServerAgent(rtaAgentId);
  const rtaSession = async () => (await pmmApi.listRtaSessions()).find((session) => session.service_id === serviceId);

  test.beforeAll(async ({}) => {
    test.setTimeout(4 * 60_000);
    const result = await cli.exec('docker ps --format \'{{.Names}}\' | grep mysql_pmm_ | head -1');
    await result.outContains('mysql_pmm', 'MySQL docker container should exist. please run pmm-framework with --database mysql');
    containerName = result.stdout.trim();
    await requirePmmClient(containerName, '3.12.0');

    setupStarted = true;
    serviceId = await pmmAdmin.addMySQLService(containerName, serviceName, 'perfschema', () => {});
    exporterId = (await pmmAdmin.mysqlAgentIds(containerName, serviceId)).exporterId;
    expect(exporterId, `mysqld_exporter of ${serviceName} not found`).toBeTruthy();
    const pmmAgentId = (await pmmAdmin.listAgents(containerName)).find((agent) => agent.agent_type === 'AGENT_TYPE_PMM_AGENT')?.agent_id;
    expect(pmmAgentId, `pmm-agent of ${containerName} not found`).toBeTruthy();

    const output = await cli.exec(`docker exec ${containerName} pmm-admin inventory add agent rta-mysql-agent ${pmmAgentId} ${serviceId} root --password=${psConnection.password}`);
    await output.assertSuccess();
    await output.outContains('Real-Time Analytics MySQL agent added.');
    rtaAgentId = output.stdout.match(/^Agent ID\s*:\s*(\S+)/m)?.[1] ?? '';
    expect(rtaAgentId, `Agent ID not found in: ${output.stdout}`).toBeTruthy();
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId]);

    await mysql.createRtaUser(containerName, sharedUsername, sharedPassword);
  });

  // The other @mysql specs run on this container next.
  test.afterAll(async ({}) => {
    if (!setupStarted) return;

    await pmmCli.runEach([
      async () => {
        if (pmmAgentListenPortChanged) await pmmCli.setPmmAgentListenPort(containerName, 7778, 7777);
      },
      async () => {
        if (secureTransportRequired) await (await mysql.query(containerName, 'SET GLOBAL require_secure_transport=OFF;')).assertSuccess();
      },
      async () => {
        if ((await pmmAdmin.listServices(containerName)).some((service) => service.service_name === serviceName)) {
          await pmmAdmin.removeMySQLService(containerName, serviceName);
        }
      },
      async () => (await mysql.query(containerName, [newUsername, sharedUsername, x509Username].map((username) => `DROP USER IF EXISTS '${username}'@'%';`).join(' '))).assertSuccess(),
    ]);
  });

  test('PMM-T3007 - Verify Change agent username and password of mysqld-exporter also changes the RTA MySQL agent that shares them', async ({}) => {
    test.setTimeout(4 * 60_000);
    // PMM Server moves an RTA agent along only while its username and password equal the ones the exporter had.
    // One change only: a status report of the restart it causes can revert a second change's update of the RTA agent (PMM-15835).
    await cli.execUntilPersisted(
      [changeExporter(`--username=${sharedUsername} --password=${sharedPassword}`)],
      ['- updated username', '- updated password'],
      async () => {
        expect((await pmmApi.getServerAgent(exporterId)).username, 'Username was not persisted on the mysqld_exporter').toEqual(sharedUsername);
        expect((await rtaAgent()).username, 'Username did not reach the rta_mysql_agent').toEqual(sharedUsername);
      },
    );
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [exporterId, rtaAgentId]);
    await mysql.expectRtaConnectedAs(containerName, sharedUsername, 'TCP/IP');
    await mysql.expectRtaCollects(containerName, serviceId, 'pmm_qa_rta_exporter_credentials');
  });

  test('PMM-T3036 - Verify pmm-admin update mysql changes the credentials of the RTA MySQL agent that shares them', async ({}) => {
    test.setTimeout(4 * 60_000);
    await pmmAdmin.updateServiceUntilPersisted(
      containerName,
      'mysql',
      `--service-id=${serviceId} --username=root --password=${psConnection.password}`,
      async () => {
        expect((await pmmApi.getServerAgent(exporterId)).username, 'Username was not persisted on the mysqld_exporter').toEqual('root');
        expect((await rtaAgent()).username, 'Username did not reach the rta_mysql_agent').toEqual('root');
      },
    );
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [exporterId, rtaAgentId]);
    await mysql.expectRtaConnectedAs(containerName, 'root', 'TCP/IP');
  });

  test('PMM-T3008 - Verify RTA MySQL Change agent username and password', async ({}) => {
    test.setTimeout(4 * 60_000);
    await mysql.createRtaUser(containerName, newUsername, `${newPassword}-wrong`);
    await cli.expectFailure(await cli.exec(change(`--username=${newUsername} --password=${newPassword}`)), `Access denied for user '${newUsername}'`);
    expect((await rtaAgent()).username, 'A rejected change replaced the username').toEqual('root');

    await (await mysql.query(containerName, `ALTER USER '${newUsername}'@'%' IDENTIFIED BY '${newPassword}';`)).assertSuccess();
    await cli.execUntilPersisted(
      [change(`--username=${newUsername} --password=${newPassword}`)],
      ['Real-Time Analytics MySQL agent configuration updated.', `Username : ${newUsername}`, '- updated username', '- updated password'],
      async () => {
        expect((await rtaAgent()).username, 'Username was not persisted on the rta_mysql_agent').toEqual(newUsername);
      },
    );
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId]);
    await mysql.expectRtaConnectedAs(containerName, newUsername, 'TCP/IP');
    await mysql.expectRtaCollects(containerName, serviceId, 'pmm_qa_rta_new_credentials');

    await test.step('The RTA agent keeps its own credentials when the exporter\'s change', async () => {
      await cli.execUntilPersisted(
        [changeExporter(`--username=${sharedUsername} --password=${sharedPassword}`)],
        ['- updated username'],
        async () => {
          expect((await pmmApi.getServerAgent(exporterId)).username, 'Username was not persisted on the mysqld_exporter').toEqual(sharedUsername);
        },
      );
      expect((await rtaAgent()).username, 'The exporter change replaced the credentials of the rta_mysql_agent').toEqual(newUsername);
      await mysql.expectRtaConnectedAs(containerName, newUsername, 'TCP/IP');
    });
  });

  test('PMM-T3009 - Verify RTA MySQL Change agent output does not print the password', async ({}) => {
    for (const json of ['', ' --json']) {
      const output = await cli.exec(change(`--password=${newPassword}${json}`));
      await output.assertSuccess();

      expect(`${output.stdout}${output.stderr.text}`, `Output${json} prints the password`).not.toContain(newPassword);
    }
  });

  test('PMM-T3038 - Verify RTA MySQL Change agent debug and trace output does not print the password', async ({}) => {
    test.skip(true, 'Skipping this test, bug https://perconadev.atlassian.net/browse/PMM-15836');

    for (const mode of ['--debug', '--trace']) {
      const output = await cli.exec(change(`--password=${newPassword} ${mode}`));
      await output.assertSuccess();

      expect(`${output.stdout}${output.stderr.text}`, `${mode} output prints the password`).not.toContain(newPassword);
    }
  });

  // Custom labels and the log level are only stored: the RTA agent runs inside pmm-agent and logs at its level.
  test('PMM-T3010 - Verify RTA MySQL Change agent custom labels are added, overwritten and removed', async ({}) => {
    await cli.execUntilPersisted(
      [change('--custom-labels=env=qa_testing_rta,team=pmm_qa')],
      ['Custom labels : env=qa_testing_rta, team=pmm_qa', '- updated custom labels'],
      async () => {
        expect((await rtaAgent()).custom_labels, 'Custom labels were not persisted on the rta_mysql_agent').toEqual({ env: 'qa_testing_rta', team: 'pmm_qa' });
      },
    );

    await cli.execUntilPersisted(
      [change('--custom-labels=env=qa_overwritten')],
      ['Custom labels : env=qa_overwritten', '- updated custom labels'],
      async () => {
        expect((await rtaAgent()).custom_labels, 'Custom labels were not overwritten on the rta_mysql_agent').toEqual({ env: 'qa_overwritten' });
      },
    );

    await cli.execUntilPersisted(
      [change('--custom-labels=')],
      ['Custom labels : (none)', '- custom labels are removed'],
      async () => {
        expect((await rtaAgent()).custom_labels ?? {}, 'Custom labels were not removed from the rta_mysql_agent').toEqual({});
      },
    );
  });

  test('PMM-T3011 - Verify RTA MySQL Change agent log level', async ({}) => {
    test.setTimeout(4 * 60_000);
    // Unlike mysqld_exporter, the RTA agent also takes the fatal log level.
    for (const level of ['fatal', 'debug']) {
      await cli.execUntilPersisted(
        [change(`--log-level=${level}`)],
        [`Log level : ${level}`, `- changed log level to ${level}`],
        async () => {
          expect((await rtaAgent()).log_level, `Log level ${level} was not persisted on the rta_mysql_agent`).toEqual(`LOG_LEVEL_${level.toUpperCase()}`);
        },
      );
    }

    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId]);
  });

  test('PMM-T3012 - Verify RTA MySQL Change agent debug trace and json', async ({}) => {
    const output = await cli.exec(change('--debug --trace --json'));
    await output.assertSuccess();

    // Debug and trace logs go to stderr, so stdout is the JSON result alone.
    const json = JSON.parse(output.stdout) as { rta_mysql_agent?: { agent_id?: string } };
    expect(json.rta_mysql_agent?.agent_id, `--json output: ${output.stdout}`).toEqual(rtaAgentId);
  });

  test('PMM-T3013 - Verify RTA MySQL Change agent collect interval', async ({}) => {
    test.setTimeout(4 * 60_000);
    const collectInterval = async () => ((await rtaAgent()).rta_options as { collect_interval?: string } | undefined)?.collect_interval;

    // pmm-admin prints the change with Go's duration format and sends PMM Server whole seconds.
    await cli.execUntilPersisted(
      [change('--collect-interval=1m')],
      ['Collect interval : 60s', '- changed collect interval to 1m0s'],
      async () => {
        expect(await collectInterval(), 'Collect interval 1m was not persisted on the rta_mysql_agent').toEqual('60s');
      },
    );

    await cli.execUntilPersisted(
      [change('--collect-interval=5s')],
      ['Collect interval : 5s', '- changed collect interval to 5s'],
      async () => {
        expect(await collectInterval(), 'Collect interval 5s was not persisted on the rta_mysql_agent').toEqual('5s');
      },
    );
    expect((await rtaSession())?.collect_interval, `RTA session of ${serviceName}`).toEqual('5s');

    for (const value of ['0s', '-1s']) {
      await cli.expectFailure(await cli.exec(change(`--collect-interval=${value}`)), 'value must be greater than or equal to 1s');
    }
    await cli.expectFailure(await cli.exec(change('--collect-interval=abc')), '--collect-interval: expected duration but got "abc"');
    expect(await collectInterval(), 'A rejected interval replaced the stored one').toEqual('5s');

    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId]);
  });

  test('PMM-T3014 - Verify RTA MySQL Change agent leaves fields that are not passed unchanged', async ({}) => {
    const ignored = ['log_level', 'status'];
    const without = (agent: Record<string, unknown>) => Object.fromEntries(Object.entries(agent).filter(([key]) => !ignored.includes(key)));
    const before = without(await rtaAgent());

    await cli.execUntilPersisted(
      [change('--log-level=error')],
      ['- changed log level to error'],
      async () => {
        expect((await rtaAgent()).log_level).toEqual('LOG_LEVEL_ERROR');
      },
    );
    expect(without(await rtaAgent()), 'rta_mysql_agent fields changed').toEqual(before);

    const output = await cli.exec(change(''));
    await output.assertSuccess();
    await output.outContains('Real-Time Analytics MySQL agent configuration updated.');
    await output.outNotContains('Configuration changes applied:');
    expect(without(await rtaAgent()), 'A change without flags changed rta_mysql_agent fields').toEqual(before);
  });

  test('PMM-T3015 - Verify RTA MySQL Change agent rejects an unknown agent ID, the wrong agent type and invalid values', async ({}) => {
    const unknownId = '00000000-0000-0000-0000-000000000000';
    const before = await rtaAgent();

    await cli.expectFailure(
      await cli.exec(pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.RtaMysqlAgent, unknownId, '--log-level=info')),
      `Agent with ID ${unknownId} not found.`,
    );
    await cli.expectFailure(
      await cli.exec(pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.RtaMysqlAgent, exporterId, '--log-level=info')),
      `Agent with ID ${exporterId} has type mysqld_exporter, expected rta-mysql-agent.`,
    );
    for (const { type, expected } of [
      { type: pmmAdmin.ChangeAgentType.MysqldExporter, expected: 'mysqld_exporter' },
      { type: pmmAdmin.ChangeAgentType.RtaMongodbAgent, expected: 'rta-mongodb-agent' },
    ]) {
      await cli.expectFailure(
        await cli.exec(pmmAdmin.inventoryChangeAgent(containerName, type, rtaAgentId, '--log-level=info')),
        `Agent with ID ${rtaAgentId} has type rta-mysql-agent, expected ${expected}.`,
      );
    }
    await cli.expectFailure(await cli.exec(change('--log-level=foo')), '--log-level must be one of "debug","info","warn","error","fatal" but got "foo"');
    await cli.expectFailure(await cli.exec(change('--tls --tls-ca-file=/nonexistent/ca.pem')), 'failed to read TLS CA file');

    expect(await rtaAgent(), 'A rejected change altered the rta_mysql_agent').toEqual(before);
  });

  test('PMM-T3016 - Verify RTA MySQL Change agent enable true false', async ({}) => {
    test.setTimeout(9 * 60_000);
    const agents = [{ type: pmmAdmin.ChangeAgentType.RtaMysqlAgent, id: rtaAgentId }];
    let lastStart = (await rtaSession())?.start_time;
    expect(lastStart, `RTA session of ${serviceName} has no start time`).toBeTruthy();

    for (const flag of ['--enable=false', '--enable=true', '--enable=false', '--enable']) {
      const running = flag !== '--enable=false';
      await pmmAdmin.setEnabledUntilPersisted(containerName, agents, flag, running ? '- enabled agent' : '- disabled agent', running);

      // An enabled RTA agent is its service's session, a disabled one is no session.
      await expect(async () => {
        expect((await rtaSession())?.status, `RTA session of ${serviceName} after ${flag}`).toEqual(running ? 'SESSION_STATUS_RUNNING' : undefined);
      }).toPass({ intervals: [2_000], timeout: 30_000 });

      if (running) {
        const start = (await rtaSession())?.start_time;
        expect(Date.parse(start!), `Start time of the RTA session of ${serviceName} after ${flag}`).toBeGreaterThan(Date.parse(lastStart!));
        lastStart = start;
      }
    }
  });

  test('PMM-T3017 - Verify RTA session start and stop reuse the RTA MySQL agent that pmm-admin added and changed', async ({}) => {
    test.setTimeout(5 * 60_000);
    const rtaAgentsOfService = async () => (await pmmAdmin.listAgents(containerName))
      .filter((agent) => agent.service_id === serviceId && agent.agent_type === 'AGENT_TYPE_RTA_MYSQL_AGENT')
      .map((agent) => agent.agent_id);
    const { username, log_level: logLevel } = await rtaAgent();

    await pmmApi.stopRtaSession(serviceId);
    await pmmAdmin.expectAgentsRunning(containerName, [rtaAgentId], false);
    expect((await rtaAgent()).disabled, 'Stopping the session did not disable the rta_mysql_agent').toBe(true);

    const session = await pmmApi.startRtaSession(serviceId);
    expect(session.collect_interval, 'The session lost the collect interval set by change agent').toEqual('5s');
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId]);
    expect(await rtaAgentsOfService(), 'Starting the session created another RTA agent').toEqual([rtaAgentId]);
    const agent = await rtaAgent();
    expect(agent.username, 'Starting the session replaced the credentials set by change agent').toEqual(username);
    expect(agent.log_level, 'Starting the session replaced the log level set by change agent').toEqual(logLevel);
  });

  test('PMM-T3018 - Verify RTA MySQL Change agent skip connection check', async ({}) => {
    test.setTimeout(5 * 60_000);
    const invalidPassword = 'invalid_skip_check_password';

    await cli.expectFailure(await cli.exec(change(`--password=${invalidPassword}`)), `Access denied for user '${newUsername}'`);

    // Unlike the MongoDB one, the RTA MySQL agent keeps its initialization error rather than ending Done.
    await cli.execUntilPersisted(
      [change(`--password=${invalidPassword} --skip-connection-check`)],
      ['agent configuration updated.', '- updated password'],
      async () => {
        await expect(async () => {
          expect((await rtaAgent()).status, 'The RTA agent did not fail on the invalid password').toEqual('AGENT_STATUS_INITIALIZATION_ERROR');
          const session = await rtaSession();
          expect(session?.status, `RTA session of ${serviceName}`).toEqual('SESSION_STATUS_ERROR');
          expect(session?.status_message).toContain('Cannot connect to MySQL');
          expect(session?.status_message).toContain(`Access denied for user '${newUsername}'`);
        }).toPass({ intervals: [2_000], timeout: 60_000 });
      },
      120_000,
    );

    await cli.execUntilPersisted(
      [change(`--password=${newPassword}`)],
      ['- updated password'],
      () => pmmAdmin.expectAgentsRunning(containerName, [rtaAgentId], true, 30_000),
      150_000,
    );
    await mysql.expectRtaConnectedAs(containerName, newUsername, 'TCP/IP');
    await expect(async () => {
      expect((await rtaSession())?.status, `RTA session of ${serviceName}`).toEqual('SESSION_STATUS_RUNNING');
    }).toPass({ intervals: [2_000], timeout: 30_000 });
  });

  test('PMM-T3019 - Verify RTA MySQL Change agent tls', async ({}) => {
    test.setTimeout(10 * 60_000);
    // mysqld generates its own CA and client certificates in the datadir on first start. Their PEM files
    // carry a NUL byte, which change agent, unlike add, does not strip, so the CA fails to save (22P05).
    await (await cli.exec(`docker exec ${containerName} sh -c "mkdir -p /certs && for f in ca client-cert client-key; do tr -d '\\000' < /var/lib/mysql/\\$f.pem > /certs/\\$f.pem; done"`)).assertSuccess();
    const tlsFlags = '--tls --tls-skip-verify --tls-ca-file=/certs/ca.pem --tls-cert-file=/certs/client-cert.pem --tls-key-file=/certs/client-key.pem';

    secureTransportRequired = true;
    await (await mysql.query(containerName, 'SET GLOBAL require_secure_transport=ON;')).assertSuccess();

    await cli.execUntilPersisted(
      [change(tlsFlags)],
      ['TLS enabled : true', 'Skip TLS verification : true', '- enabled TLS', '- updated TLS CA certificate', '- updated TLS certificate', '- updated TLS key'],
      async () => {
        const agent = await rtaAgent();
        expect(agent.tls, 'TLS was not persisted on the rta_mysql_agent').toBe(true);
        expect(agent.tls_skip_verify, 'TLS skip verification was not persisted on the rta_mysql_agent').toBe(true);
      },
      120_000,
    );
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId], 120_000);
    await mysql.expectRtaConnectedAs(containerName, newUsername, 'SSL/TLS');
    await mysql.expectRtaCollects(containerName, serviceId, 'pmm_qa_rta_tls');

    // With verification on, the agent checks the server certificate, and mysqld's auto-generated one doesn't name 127.0.0.1.
    await cli.expectFailure(await cli.exec(change('--tls-skip-verify=false')), 'tls: failed to verify certificate: x509:');
    expect((await rtaAgent()).tls_skip_verify, 'A rejected change turned TLS skip verification off').toBe(true);

    // The connection check of a change uses the new settings, so mysqld refuses it without TLS.
    await cli.expectFailure(await cli.exec(change('--tls=false')), 'Connections using insecure transport are prohibited');
    expect((await rtaAgent()).tls, 'A rejected change turned TLS off').toBe(true);

    await (await mysql.query(containerName, 'SET GLOBAL require_secure_transport=OFF;')).assertSuccess();
    secureTransportRequired = false;

    await cli.execUntilPersisted(
      [change('--tls=false --tls-skip-verify=false --tls-ca-file= --tls-cert-file= --tls-key-file=')],
      ['TLS enabled : false', '- disabled TLS', '- disabled TLS skip verification', '- updated TLS CA certificate', '- updated TLS certificate', '- updated TLS key'],
      async () => {
        const agent = await rtaAgent();
        expect(agent.tls, 'TLS is still on for the rta_mysql_agent').toBe(false);
        expect(agent.tls_skip_verify, 'TLS skip verification is still on for the rta_mysql_agent').toBe(false);
      },
      120_000,
    );
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId], 120_000);
    await mysql.expectRtaConnectedAs(containerName, newUsername, 'TCP/IP');
  });

  test('PMM-T3037 - Verify RTA MySQL Change agent sends the TLS client certificate for a user that requires X509', async ({}) => {
    test.setTimeout(6 * 60_000);
    await mysql.createRtaUser(containerName, x509Username, x509Password, 'REQUIRE X509');
    const credentials = `--username=${x509Username} --password=${x509Password} --tls --tls-skip-verify --tls-ca-file=/certs/ca.pem`;

    await cli.expectFailure(await cli.exec(change(credentials)), `Access denied for user '${x509Username}'`);
    expect((await rtaAgent()).username, 'A rejected change replaced the username').toEqual(newUsername);

    await cli.execUntilPersisted(
      [change(`${credentials} --tls-cert-file=/certs/client-cert.pem --tls-key-file=/certs/client-key.pem`)],
      ['- updated username', '- updated TLS certificate', '- updated TLS key'],
      async () => {
        expect((await rtaAgent()).username, 'Username was not persisted on the rta_mysql_agent').toEqual(x509Username);
      },
      120_000,
    );
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId], 120_000);
    await mysql.expectRtaConnectedAs(containerName, x509Username, 'SSL/TLS');
    await mysql.expectRtaCollects(containerName, serviceId, 'pmm_qa_rta_x509');

    await cli.execUntilPersisted(
      [change(`--username=${newUsername} --password=${newPassword} --tls=false --tls-skip-verify=false --tls-ca-file= --tls-cert-file= --tls-key-file=`)],
      ['- updated username', '- disabled TLS'],
      async () => {
        const agent = await rtaAgent();
        expect(agent.username, 'Username was not restored on the rta_mysql_agent').toEqual(newUsername);
        expect(agent.tls, 'TLS is still on for the rta_mysql_agent').toBe(false);
      },
      120_000,
    );
    await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [rtaAgentId], 120_000);
    await mysql.expectRtaConnectedAs(containerName, newUsername, 'TCP/IP');
  });

  test('PMM-T3020 - Verify RTA MySQL Change agent pmm-agent listen port', async ({}) => {
    pmmAgentListenPortChanged = true;
    await pmmCli.setPmmAgentListenPort(containerName, 7777, 7778);

    await cli.execUntilPersisted(
      [change('--log-level=info --pmm-agent-listen-port=7778')],
      ['- changed log level to info'],
      async () => {
        expect((await rtaAgent()).log_level, 'Log level was not persisted on the rta_mysql_agent').toEqual('LOG_LEVEL_INFO');
      },
    );
  });

  test('PMM-T3021 - Verify RTA MySQL Change agent server URL and server insecure TLS', async ({}) => {
    const serverUrl = cli.shellQuote(`https://admin:${encodeURIComponent(adminPassword)}@pmm-server:8443/`);

    await cli.expectFailure(await cli.exec(change(`--server-url=${serverUrl} --pmm-agent-listen-port=7778`)), 'tls: failed to verify certificate:');

    const output = await cli.exec(change(`--server-url=${serverUrl} --server-insecure-tls --pmm-agent-listen-port=7778`));
    await output.assertSuccess();
    await output.outContains('agent configuration updated.');
  });
});

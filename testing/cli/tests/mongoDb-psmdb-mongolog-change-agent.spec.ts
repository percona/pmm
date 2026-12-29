import { test, expect } from '@helpers/test';
import * as cli from '@helpers/cli-helper';
import * as pmmAdmin from '@helpers/pmm-admin';
import * as mongo from '@helpers/mongo';
import * as api from '@helpers/pmm-api-helper';
import * as pmmCli from '@helpers/pmm-cli-helper';
import { getPmmAdminVersion, removeMongoService } from '@helpers/pmm-admin';
import { clientCredentialsFlags, gssapi } from '@helpers/constants';
import { versionBelow } from '@helpers/versionGates';

const containerName = 'rs101';
const replIpPort = 'rs101:27017';
const serviceName = 'mongo_mongolog_change_agent_service';
const newUsername = 'new_pmm_username';
const newPassword = 'new_pmm_user_password';
const changedAgentPassword = 'newAgentPassword';
const adminPassword = process.env.ADMIN_PASSWORD || 'admin';
const mongoUri = 'mongodb://root:root@localhost:27017/?authSource=admin&directConnection=true';
const pmmAgentConfig = '/usr/local/percona/pmm/config/pmm-agent.yaml';
const mongodSysconfigBackup = '/tmp/mongod.sysconfig.mongolog.orig';
const mongodLogFile = '/var/log/mongo/mongod.log';
const tlsProbe = `docker exec ${containerName} mongo --tls --host localhost --port 27017 --tlsCAFile /certs/ca-certs.pem --tlsCertificateKeyFile /certs/client.pem --tlsAllowInvalidCertificates --quiet --eval 'db.hello()'`;
const plainProbe = `docker exec ${containerName} mongo "${mongoUri}" --quiet --eval 'db.hello()'`;

let adminVersion: string;
let exporterId: string;
let mongologId: string;
let frameworkAgentIds: string[] = [];
let agentPassword = 'mypass';
let mongodTlsEnabled = false;
let pmmAgentListenPortChanged = false;
let serviceAdded = false;

const dropNewUser = `if (db.getSiblingDB("admin").getUser("${newUsername}")) db.getSiblingDB("admin").dropUser("${newUsername}");`;

test.describe('PSMDB pmm-admin inventory change agent for mongodb_exporter and QAN mongolog agent', { tag: '@shard-psmdb' }, () => {
  test.describe.configure({ mode: 'serial' });
  test.use({ pmmClientContainer: containerName });

  test.beforeAll(async ({}) => {
    test.skip(gssapi.enabled === 'true', 'Changes the agents to SCRAM users and TLS, which the GSSAPI setup does not use');

    const result = await cli.exec(`docker ps | grep ${containerName} | awk '{print $NF}'`);
    await result.outContains(containerName, 'PSMDB rs101 docker container should exist. please run pmm-framework with --database psmdb,SETUP_TYPE=sharding');
    adminVersion = await getPmmAdminVersion(containerName);
    test.skip(versionBelow(adminVersion, '3.7.0'), 'pmm-admin inventory change agent requires pmm-client 3.7.0+');

    // mongolog tails the file mongod reports as systemLog.path.
    const logPath = await cli.exec(mongo.mongoEval(containerName, mongoUri, 'print(db.adminCommand({ getCmdLineOpts: 1 }).parsed.systemLog.path)'));
    await logPath.outContains(mongodLogFile, 'mongod on rs101 should log to a file. please run pmm-framework with --database psmdb,SETUP_TYPE=sharding,QUERY_SOURCE=mongolog');

    await (await cli.exec(`docker exec ${containerName} pmm-admin remove mongodb ${serviceName} || true`)).assertSuccess();
    frameworkAgentIds = (await pmmAdmin.listAgents(containerName))
      .filter((agent) => ['AGENT_TYPE_MONGODB_EXPORTER', 'AGENT_TYPE_QAN_MONGODB_MONGOLOG_AGENT'].includes(agent.agent_type))
      .map((agent) => agent.agent_id);
    const output = await cli.exec(`docker exec ${containerName} pmm-admin add mongodb ${clientCredentialsFlags} --query-source=mongolog --agent-password=${agentPassword} ${serviceName} ${replIpPort}`);
    await output.assertSuccess();
    serviceAdded = true;
    const serviceId = output.stdout.match(/Service ID\s*:\s*(\S+)/)?.[1];
    expect(serviceId, `Service ID not found in: ${output.stdout}`).toBeTruthy();

    const agents = await pmmAdmin.listAgents(containerName);
    const agentOfType = (type: string) => agents.find((agent) => agent.agent_type === type && agent.service_id === serviceId)?.agent_id ?? '';
    exporterId = agentOfType('AGENT_TYPE_MONGODB_EXPORTER');
    mongologId = agentOfType('AGENT_TYPE_QAN_MONGODB_MONGOLOG_AGENT');
    expect(exporterId, `mongodb_exporter for service ${serviceId} not found`).toBeTruthy();
    expect(mongologId, `mongodb_mongolog_agent for service ${serviceId} not found`).toBeTruthy();
    await pmmAdmin.expectAgentsRunning(containerName, [exporterId, mongologId], true);
  });

  test.afterAll(async ({}) => {
    if (mongodTlsEnabled) {
      await (await cli.exec(`docker exec ${containerName} cp ${mongodSysconfigBackup} /etc/sysconfig/mongod`)).assertSuccess();
      await (await cli.exec(`docker exec ${containerName} systemctl restart mongod`)).assertSuccess();
      await mongo.waitForMongod(containerName, plainProbe);
    }

    // Only once mongod serves again: restarting pmm-agent restarts every agent, and a mongolog agent whose start
    // cannot reach mongod stays Done.
    if (pmmAgentListenPortChanged) {
      await (await cli.exec(`docker exec ${containerName} sed -i 's/listen-port: 7778/listen-port: 7777/' ${pmmAgentConfig}`)).assertSuccess();
      await (await cli.exec(`docker exec ${containerName} systemctl restart pmm-agent`)).assertSuccess();
      await expect(async () => {
        const status = await cli.exec(`docker exec ${containerName} pmm-admin status`);
        await status.assertSuccess();
        // A disconnected agent still exits 0 and prints "Connected : false".
        expect(status.stdout).toMatch(/Connected\s+:\s+true/);
      }).toPass({ intervals: [2_000], timeout: 60_000 });
    }

    if (serviceAdded) {
      await removeMongoService(containerName, serviceName);
      await mongo.runOnPrimary(containerName, mongoUri, dropNewUser);
    }

    await pmmAdmin.expectAgentsRunning(containerName, frameworkAgentIds, true);
  });

  test('PMM-T2439 - Verify Change agent username and password for mongodb-exporter and qan-mongodb-mongolog-agent', async ({}) => {
    const monitoringRoles = '[ { role: "explainRole", db: "admin" }, { role: "clusterMonitor", db: "admin" }, { role: "read", db: "local" } ]';

    await mongo.runOnPrimary(containerName, mongoUri, `${dropNewUser} db.getSiblingDB("admin").createUser({ user: "${newUsername}", pwd: "${newPassword}-wrong", roles: ${monitoringRoles} })`);

    for (const command of mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, `--username=${newUsername} --password=${newPassword}`)) {
      await cli.expectFailure(await cli.exec(command), 'Authentication failed');
    }

    await mongo.runOnPrimary(containerName, mongoUri, `db.getSiblingDB("admin").changeUserPassword("${newUsername}", "${newPassword}")`);

    await cli.execUntilPersisted(
      mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, `--username=${newUsername} --password=${newPassword}`),
      ['- updated username', '- updated password'],
      async () => {
        for (const agentId of [exporterId, mongologId]) {
          expect((await api.getServerAgent(agentId)).username, `Username was not persisted on ${agentId}`).toEqual(newUsername);
        }
      },
    );

    await pmmAdmin.expectAgentsRunning(containerName, [exporterId, mongologId], true);
    await mongo.expectMongoUp(containerName, serviceName, agentPassword);
  });

  test('PMM-T2440 - Verify Change agent custom labels for mongodb-exporter and qan-mongodb-mongolog-agent', async ({}) => {
    const customLabel = { key: 'env', value: 'qa_testing_mongodb' };

    await cli.execUntilPersisted(
      mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, `--custom-labels=${customLabel.key}=${customLabel.value}`),
      [`Custom labels : ${customLabel.key}=${customLabel.value}`, '- updated custom labels'],
      async () => {
        for (const agentId of [exporterId, mongologId]) {
          expect((await api.getServerAgent(agentId)).custom_labels, `Custom labels were not persisted on ${agentId}`)
            .toEqual({ [customLabel.key]: customLabel.value });
        }
      },
    );
  });

  test('PMM-T2441 - Verify Change agent log level for mongodb-exporter and qan-mongodb-mongolog-agent', async ({}) => {
    await cli.execUntilPersisted(
      mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, '--log-level=debug'),
      ['Log level : debug', '- changed log level to debug'],
      async () => {
        for (const agentId of [exporterId, mongologId]) {
          expect((await api.getServerAgent(agentId)).log_level, `Log level was not persisted on ${agentId}`).toEqual('LOG_LEVEL_DEBUG');
        }
      },
    );
  });

  test('PMM-T2442 - Verify Change agent debug, trace and json flags for mongodb-exporter and qan-mongodb-mongolog-agent', async ({}) => {
    for (const [command, agentId] of [[pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.MongodbExporter, exporterId, '--debug --trace --json'), exporterId], [pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.QanMongodbMongologAgent, mongologId, '--debug --trace --json'), mongologId]]) {
      const output = await cli.exec(command);
      await output.assertSuccess();
      await output.outContains(agentId);
    }
  });

  test('PMM-T2443 - Verify Change agent enable and disable for mongodb-exporter and qan-mongodb-mongolog-agent', async ({}) => {
    const disable = { response: '- disabled agent', running: false };
    const enable = { response: '- enabled agent', running: true };
    const enableCommands = [
      { flag: '--enable=false', ...disable },
      { flag: '--enable=true', ...enable },
      { flag: '--enable=false', ...disable },
      { flag: '--enable', ...enable },
    ];

    const agentIds = [exporterId, mongologId];

    for (const { flag, response, running } of enableCommands) {
      await cli.execUntilPersisted(
        mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, flag),
        [response],
        async () => {
          for (const agentId of agentIds) {
            expect((await api.getServerAgent(agentId)).disabled, `Disabled was not persisted on ${agentId}`).toBe(!running);
          }
        },
      );

      await pmmAdmin.expectAgentsRunning(containerName, agentIds, running);
    }
  });

  test('PMM-T2431 - Verify Change agent agent password for mongodb-exporter', async ({}) => {
    await cli.execUntilPersisted(
      [pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.MongodbExporter, exporterId, `--agent-password=${changedAgentPassword}`)],
      ['- updated agent password'],
      async () => {
        await mongo.expectMongoUp(containerName, serviceName, changedAgentPassword, 30_000);
      },
      180_000,
    );
    agentPassword = changedAgentPassword;
  });

  test('PMM-T2432 - Verify Change agent expose exporter for mongodb-exporter', async ({}) => {
    await cli.execUntilPersisted([pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.MongodbExporter, exporterId, '--expose-exporter')], ['- enabled expose exporter'], async () => {
      expect((await api.getServerAgent(exporterId)).expose_exporter, 'Expose exporter was not persisted on the mongodb_exporter agent').toBe(true);
    });

    await expect(async () => {
      const metrics = await pmmCli.scrapeExporterFromPmmServer(containerName, exporterId, agentPassword);
      await metrics.assertSuccess();
      await metrics.outContains('mongodb_up');
    }).toPass({ intervals: [5_000], timeout: 90_000 });
  });

  test('PMM-T2433 - Verify Change agent push metrics for mongodb-exporter', async ({}) => {
    const logStart = await pmmCli.countLogLines(containerName);
    await cli.execUntilPersisted([pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.MongodbExporter, exporterId, '--push-metrics')], ['- enabled push metrics'], async () => {
      expect((await api.getServerAgent(exporterId)).push_metrics_enabled, 'Push metrics was not persisted on the mongodb_exporter agent').toBe(true);
    });

    await expect(async () => {
      const metrics = await pmmCli.scrapeExporterFromPmmServer(containerName, exporterId, agentPassword);
      await metrics.assertSuccess();
      await metrics.outContains('mongodb_up');
      const exporterLine = (await cli.exec(`docker exec ${containerName} pmm-admin list`)).getStdOutLines().find((line) => line.includes(exporterId));
      expect(exporterLine).toContain('Running');
      expect(exporterLine).toContain('push');
    }).toPass({ intervals: [5_000], timeout: 60_000 });

    await (await pmmCli.vmAgentErrorsSince(containerName, logStart)).outEquals('');
  });

  test('PMM-T2444 - Verify Change agent max query length for qan-mongodb-mongolog-agent', async ({}) => {
    const maxQueryLength = 2_048;

    await cli.execUntilPersisted(
      [pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.QanMongodbMongologAgent, mongologId, `--max-query-length=${maxQueryLength}`)],
      [`- changed max query length to ${maxQueryLength}`],
      async () => {
        expect((await api.getServerAgent(mongologId)).max_query_length, 'Max query length was not persisted on the qan-mongodb-mongolog-agent')
          .toEqual(maxQueryLength);
      },
    );
  });

  test('PMM-T2307 - Verify Change agent stats collections for mongodb-exporter', async ({}) => {
    const statsCollections = ['db1.col1', 'db2.col2'];

    await cli.execUntilPersisted(
      [pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.MongodbExporter, exporterId, `--stats-collections=${statsCollections.join(',')}`)],
      [`- updated stats collections: ${statsCollections.join(',')}`],
      async () => {
        expect((await api.getServerAgent(exporterId)).stats_collections, 'Stats collections were not persisted on the mongodb_exporter agent')
          .toEqual(statsCollections);
      },
    );
  });

  test('PMM-T2308 - Verify Change agent collections limit for mongodb-exporter', async ({}) => {
    const collectionsLimit = 100;

    await cli.execUntilPersisted(
      [pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.MongodbExporter, exporterId, `--collections-limit=${collectionsLimit}`)],
      [`- changed collections limit to ${collectionsLimit}`],
      async () => {
        expect((await api.getServerAgent(exporterId)).collections_limit, 'Collections limit was not persisted on the mongodb_exporter agent')
          .toEqual(collectionsLimit);
      },
    );
  });

  test('PMM-T2309 - Verify Change agent enable diagnostic data histograms for mongodb-exporter', async ({}) => {
    await cli.execUntilPersisted(
      [pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.MongodbExporter, exporterId, '--enable-diagnostic-data-histograms')],
      ['- enabled diagnostic data histograms'],
      async () => {
        expect((await api.getServerAgent(exporterId)).enable_diagnostic_data_histograms, 'Diagnostic data histograms were not enabled on the mongodb_exporter agent')
          .toBe(true);
      },
    );
  });

  test('PMM-T2310 - Verify Change agent disable collectors for mongodb-exporter', async ({}) => {
    const agentId = exporterId;

    // The second list replaces the first rather than adding to it.
    for (const collectorsToDisable of [['diagnosticdata', 'replicasetstatus'], ['collstats', 'dbstats']]) {
      await cli.execUntilPersisted(
        [pmmAdmin.inventoryChangeAgent(containerName, pmmAdmin.ChangeAgentType.MongodbExporter, agentId, `--disable-collectors=${collectorsToDisable.join(',')}`)],
        [`- updated disabled collectors: [${collectorsToDisable.join(' ')}]`],
        async () => {
          expect((await api.getServerAgent(agentId)).disabled_collectors, 'Disabled collectors were not persisted on the mongodb_exporter agent')
            .toEqual(collectorsToDisable);
        },
      );
    }
  });

  test('PMM-T2445 - Verify Change agent skip connection check for mongodb-exporter and qan-mongodb-mongolog-agent', async ({}) => {
    for (const command of mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, '--password=invalid_skip_check_password --skip-connection-check')) {
      const output = await cli.exec(command);
      await output.assertSuccess();
      await output.outContains('agent configuration updated.');
    }

    // PMM-15835 can revert the valid credentials right after they are saved, leaving mongolog Done and the exporter with mongodb_up 0.
    // Re-applying credentials that did stick restarts nothing, as pmm-agent skips agents whose parameters are unchanged.
    await expect(async () => {
      for (const command of mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, `--username=${newUsername} --password=${newPassword}`)) {
        await (await cli.exec(command)).assertSuccess();
      }

      await pmmAdmin.expectAgentsRunningResyncingStatus(containerName, [exporterId, mongologId], 30_000);
      await mongo.expectMongoUp(containerName, serviceName, agentPassword, 20_000);
    }).toPass({ intervals: [5_000], timeout: 150_000 });
  });

  test('PMM-T2446 - Verify Change agent TLS for mongodb-exporter and qan-mongodb-mongolog-agent', async ({}) => {
    const ext = 'basicConstraints=CA:FALSE\\nextendedKeyUsage=serverAuth,clientAuth';
    const certCommands = [
      'mkdir -p /certs',
      'openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=pmm-qa-ca -keyout /certs/ca.key -out /certs/ca-certs.pem',
      ...['server', 'client'].flatMap((name) => [
        `openssl req -newkey rsa:2048 -nodes -subj /CN=${name === 'server' ? containerName : 'pmm-test'} -keyout /certs/${name}.key -out /certs/${name}.csr`,
        `printf "${ext}" > /certs/${name}.ext && openssl x509 -req -in /certs/${name}.csr -CA /certs/ca-certs.pem -CAkey /certs/ca.key -CAcreateserial -days 1 -extfile /certs/${name}.ext -out /certs/${name}.crt`,
        `cat /certs/${name}.crt /certs/${name}.key > /certs/${name}.pem`,
      ]),
      'chown mongod:mongod /certs/server.pem /certs/ca-certs.pem && chmod 600 /certs/server.pem && chmod 644 /certs/ca-certs.pem',
    ];

    for (const command of certCommands) {
      await (await cli.exec(`docker exec ${containerName} bash -c '${command}'`)).assertSuccess();
    }

    await (await cli.exec(`docker exec ${containerName} cp /etc/sysconfig/mongod ${mongodSysconfigBackup}`)).assertSuccess();
    mongodTlsEnabled = true;
    // requireTLS would also make mongod use TLS towards the other members, and a shard member cannot start until it
    // reaches the config servers, which do not speak TLS. allowTLS keeps those connections plain while the agents use TLS.
    await (await cli.exec(`docker exec ${containerName} sed -i '/^OPTIONS=/s#"$# --tlsMode allowTLS --tlsCertificateKeyFile /certs/server.pem --tlsCAFile /certs/ca-certs.pem"#' /etc/sysconfig/mongod`)).assertSuccess();
    await (await cli.exec(`docker exec ${containerName} grep -q allowTLS /etc/sysconfig/mongod`)).assertSuccess();
    await (await cli.exec(`docker exec ${containerName} systemctl restart mongod`)).assertSuccess();

    // The unit is Type=simple, so the restart returns before mongod validates the TLS config.
    await mongo.waitForMongod(containerName, tlsProbe);

    // MongoDB agents take a single cert+key PEM via --tls-certificate-key-file. The client key is unencrypted,
    // so the driver ignores --tls-certificate-key-file-password and the connection check still passes.
    const authDatabase = 'admin';
    const tlsFlags = `--tls --tls-skip-verify --tls-certificate-key-file=/certs/client.pem --tls-certificate-key-file-password=client_key_password --tls-ca-file=/certs/ca-certs.pem --authentication-database=${authDatabase}`;

    // rs101 has just restarted, so auth can briefly fail; the retry covers that too.
    await cli.execUntilPersisted(
      mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, tlsFlags),
      ['TLS enabled : true', '- updated TLS certificate key password', `- changed authentication database to ${authDatabase}`],
      async () => {
        for (const agentId of [exporterId, mongologId]) {
          expect((await api.getServerAgent(agentId)).tls, `TLS was not persisted on ${agentId}`).toBe(true);
        }
      },
      120_000,
    );

    await pmmAdmin.expectAgentsRunning(containerName, [exporterId, mongologId], true);
    await mongo.expectMongoUp(containerName, serviceName, agentPassword, 300_000);

    // SCRAM-SHA-256 is not in the server's authenticationMechanisms, so only check the flag is accepted,
    // then reset it to restore default negotiation.
    const authMechanism = 'SCRAM-SHA-256';

    for (const command of mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, `--authentication-mechanism=${authMechanism} --skip-connection-check`)) {
      const output = await cli.exec(command);
      await output.assertSuccess();
      await output.outContains(`- changed authentication mechanism to ${authMechanism}`);
    }

    // PMM-15835 can revert the reset right after it is saved, leaving the exporter on SCRAM-SHA-256 with mongodb_up 0.
    await expect(async () => {
      for (const command of mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, '--authentication-mechanism= --skip-connection-check')) {
        await (await cli.exec(command)).assertSuccess();
      }

      await mongo.expectMongoUp(containerName, serviceName, agentPassword, 20_000);
    }).toPass({ intervals: [5_000], timeout: 75_000 });
  });

  test('PMM-T2447 - Verify Change agent pmm-agent listen port for mongodb-exporter and qan-mongodb-mongolog-agent', async ({}) => {
    pmmAgentListenPortChanged = true;
    await (await cli.exec(`docker exec ${containerName} sed -i 's/listen-port: 7777/listen-port: 7778/' ${pmmAgentConfig}`)).assertSuccess();
    await (await cli.exec(`docker exec ${containerName} grep -q 'listen-port: 7778' ${pmmAgentConfig}`)).assertSuccess();
    await (await cli.exec(`docker exec ${containerName} systemctl restart pmm-agent`)).assertSuccess();

    await expect(async () => {
      const status = await cli.exec(`docker exec ${containerName} pmm-admin status --pmm-agent-listen-port=7778`);
      await status.assertSuccess();
      expect(status.stdout).toMatch(/Connected\s+:\s+true/);
    }).toPass({ intervals: [2_000], timeout: 60_000 });

    await cli.execUntilPersisted(
      mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, '--log-level=info --pmm-agent-listen-port=7778'),
      ['- changed log level to info'],
      async () => {
        for (const agentId of [exporterId, mongologId]) {
          expect((await api.getServerAgent(agentId)).log_level, `Log level was not persisted on ${agentId}`).toEqual('LOG_LEVEL_INFO');
        }
      },
    );
  });

  test('PMM-T2448 - Verify Change agent server URL and server insecure TLS for mongodb-exporter and qan-mongodb-mongolog-agent', async ({}) => {
    const serverUrl = cli.shellQuote(`https://admin:${encodeURIComponent(adminPassword)}@pmm-server:8443/`);

    for (const command of mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, `--server-url=${serverUrl} --pmm-agent-listen-port=7778`)) {
      await cli.expectFailure(await cli.exec(command), 'tls: failed to verify certificate:');
    }

    for (const command of mongo.changeMongoMongologAgents(containerName, exporterId, mongologId, `--server-url=${serverUrl} --server-insecure-tls --pmm-agent-listen-port=7778`)) {
      const output = await cli.exec(command);
      await output.assertSuccess();
      await output.outContains('agent configuration updated.');
    }
  });
});

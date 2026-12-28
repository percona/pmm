import { expect, test } from '@helpers/test';
import * as cli from '@helpers/cli-helper';
import {
  ChangeAgentType, expectAgentsRunning, findServiceAgentId, getPmmAdminMinorVersion, getServiceId, inventoryChangeAgent, removeService,
} from '@helpers/pmm-admin';
import { expectSampleSince, queryVictoriaMetrics } from '@helpers/pmm-api-helper';
import { exporterLocalHttpStatus } from '@helpers/pmm-cli-helper';

const containerName = 'valkey-primary-1';
let adminVersion: number;
const port = '6379';
const username = 'default';
const password = 'VKvl41568AsE';
const connectionTimeoutServiceName = 'valkey_connection_timeout_service';
const agentPasswordServiceName = 'valkey-auth-check';

test.describe('Valeky CLI tests', { tag: '@valkey' }, () => {
  let agentPasswordServiceAdded = false;

  test.use({ pmmClientContainer: containerName });

  test.beforeAll(async ({}) => {
    const result = await cli.exec(`docker ps | grep ${containerName} | awk '{print $NF}'`);
    await result.outContains(containerName, 'PSMDB valkey-primary-1 docker container should exist. please run pmm-framework with --database valkey');
    adminVersion = await getPmmAdminMinorVersion(containerName);
  });

  test.afterEach(async ({}) => {
    if (agentPasswordServiceAdded) {
      await removeService(containerName, 'valkey', agentPasswordServiceName);
      agentPasswordServiceAdded = false;
    }
  });

  test('PMM-T2221 - User can use connection timeout while using pmm-admin add', async ({ }) => {
    test.skip(adminVersion < 8, 'This test is relevant for pmm-client version 3.8.0 and above');
    const output = await cli.exec(`docker exec ${containerName} pmm-admin add valkey --connection-timeout=5s --username=${username} --password="${password}" --service-name=${connectionTimeoutServiceName} --host=${containerName} --port=${port}`);
    await output.exitCodeEquals(0);

    const serviceId = await cli.exec(`docker exec ${containerName} pmm-admin list | grep ${connectionTimeoutServiceName} | awk -F' ' '{print $4}'`);
    const agentId = await cli.exec(`docker exec ${containerName} pmm-admin list | grep ${serviceId.stdout.trim()} | grep valkey_exporter | awk -F' ' '{print $4}'`);
    await cli.exec('sleep 2');
    const dataSourceName = await cli.exec(`docker exec ${containerName} cat /var/log/pmm-agent.log | grep ${agentId.stdout.trim()}`);

    await dataSourceName.assertSuccess();
  });

  test('PMM-T2222 - User can change connection timeout using pmm-admin inventory change agent', async ({ }) => {
    test.skip(adminVersion < 8, 'This test is relevant for pmm-client version 3.8.0 and above');
    const serviceId = await cli.exec(`docker exec ${containerName} pmm-admin list | grep ${connectionTimeoutServiceName} | awk -F' ' '{print $4}'`);
    const agentId = await cli.exec(`docker exec ${containerName} pmm-admin list | grep ${serviceId.stdout} | grep valkey_exporter | awk -F' ' '{print $4}'`);
    await serviceId.exitCodeEquals(0);
    await agentId.exitCodeEquals(0);
    const chaneAgent = await cli.exec(inventoryChangeAgent(containerName, ChangeAgentType.ValkeyExporter, agentId.stdout, '--connection-timeout=4s'));
    await chaneAgent.exitCodeEquals(0);
  });

  test('PMM-T2223 - User can clear connection timeout using pmm-admin inventory change agent @connectionTimeoutPGSQL', async ({ }) => {
    test.skip(adminVersion < 8, 'This test is relevant for pmm-client version 3.8.0 and above');
    const serviceId = await cli.exec(`docker exec ${containerName} pmm-admin list | grep ${connectionTimeoutServiceName} | awk -F' ' '{print $4}'`);
    const agentId = await cli.exec(`docker exec ${containerName} pmm-admin list | grep ${serviceId.stdout} | grep valkey_exporter | awk -F' ' '{print $4}'`);
    await serviceId.exitCodeEquals(0);
    await agentId.exitCodeEquals(0);
    const chaneAgent = await cli.exec(inventoryChangeAgent(containerName, ChangeAgentType.ValkeyExporter, agentId.stdout, '--connection-timeout=0s'));
    await chaneAgent.exitCodeEquals(0);
  });

  test('PMM-T2224 - Connection timeout is used when adding service with command: pmm-admin add', async ({ }) => {
    test.skip(adminVersion < 8, 'This test is relevant for pmm-client version 3.8.0 and above');
    const output = await cli.exec(`docker exec ${containerName} pmm-admin add valkey --connection-timeout=5s --username=${username} --password="${password}" --service-name=${connectionTimeoutServiceName}_timeout --host=195.15.25.15 --port=${port}`);
    await output.exitCodeEquals(1);

    expect(
      output.durationMs,
      `Expected pmm-admin to honor --connection-timeout=5s, got ${output.durationMs.toFixed(0)} ms`,
    ).toBeGreaterThan(5_000);
  });

  test('PMM-T3001 - Verify the Valkey exporter asks for the agent password given when the service is added', async ({}) => {
    const agentPassword = 'Agent_Secret1';
    const selector = `redis_up{service_name="${agentPasswordServiceName}"}`;
    const output = await cli.exec(`docker exec ${containerName} pmm-admin add valkey --username=${username} --password="${password}" --agent-password=${agentPassword} --host=${containerName} --port=${port} --service-name=${agentPasswordServiceName}`);
    await output.assertSuccess();
    agentPasswordServiceAdded = true;
    await output.outContains('Valkey Service added.');

    const exporterId = await findServiceAgentId(containerName, await getServiceId(containerName, agentPasswordServiceName), 'AGENT_TYPE_VALKEY_EXPORTER');
    expect(exporterId, 'valkey_exporter not found').toBeTruthy();
    await expectAgentsRunning(containerName, [exporterId!], true);

    await expect.poll(() => exporterLocalHttpStatus(containerName, exporterId!), { message: 'Metrics are served without credentials', timeout: 30_000 }).toEqual('401');
    await expect.poll(() => exporterLocalHttpStatus(containerName, exporterId!, 'wrong'), { message: 'Metrics are served for a wrong agent password', timeout: 30_000 }).toEqual('401');
    await expect.poll(() => exporterLocalHttpStatus(containerName, exporterId!, agentPassword), { message: 'Metrics are refused for the agent password', timeout: 30_000 }).toEqual('200');

    await expectSampleSince(selector, new Date());
    expect(await queryVictoriaMetrics(`${selector} == 1`), `${selector} is not 1`).toHaveLength(1);
  });
});

import pmmTest from '@fixtures/pmmTest';
import { serviceConnections } from '@helpers/serviceConnection.helper';
import { AddServiceResponse } from '@interfaces/inventory';
import { expect } from '@playwright/test';

const suffix = Date.now();
const remoteOptions: Record<string, { options: object; type: keyof AddServiceResponse }> = {
  pdpgsql: { options: { qan_postgresql_pgstatements_agent: true }, type: 'postgresql' },
  proxysql: { options: {}, type: 'proxysql' },
  ps: { options: { qan_mysql_perfschema: true }, type: 'mysql' },
  psmdb: { options: { qan_mongodb_profiler: true }, type: 'mongodb' },
  valkey: { options: {}, type: 'valkey' },
};
const remoteServices = serviceConnections
  .filter(({ name }) => name in remoteOptions)
  .map((connection) => ({
    ...connection,
    ...remoteOptions[connection.name],
    serviceName: `zz_credentials_in_logs_${connection.name}`,
    user: {
      password: `T2219_${connection.name}_secret_${suffix}`,
      username: `t2219_${connection.name}_${suffix}`,
    },
  }));
const logFiles = ['pmm-agent.log', 'pmm-managed.log'];
const created = {
  nodeIds: [] as string[],
  users: [] as { container: string; service: (typeof remoteServices)[number] }[],
};

pmmTest.afterEach(async ({ api, cliHelper, credentials }) => {
  const failures: string[] = [];

  for (const nodeId of created.nodeIds.splice(0)) {
    await api.inventoryApi.deleteNode(nodeId, true).catch((error: Error) => failures.push(error.message));
  }

  for (const { container, service } of created.users.splice(0)) {
    const { code, stderr } = cliHelper.execSilent(service.dropUser(container, credentials, service.user));

    if (code !== 0) failures.push(`${service.name} user drop in ${container}: ${stderr}`);
  }

  expect(failures, 'every node and user the test created must be removed').toEqual([]);
});

pmmTest(
  'PMM-T2219 - Verify that database credentials are not exposed in PMM logs @inventory',
  async ({ api, cliHelper, credentials, dockerHelper }) => {
    const exporterIds = await pmmTest.step(
      'Add every framework database to PMM Server with a user of its own',
      async () => {
        const ids: string[] = [];

        for (const service of remoteServices) {
          const { createUser, exporterType, options, serviceName, serviceRegex, type, user } = service;
          const framework = await api.inventoryApi.getServiceDetailsByRegex(serviceRegex);
          const address = await api.inventoryApi.getNodeAddress(framework.node_id);
          const container = dockerHelper.getContainerByAddress(address);

          cliHelper.execSilent(createUser(container, credentials, user)).assertSuccess();
          created.users.push({ container, service });

          const { node_id, service_id } = await api.managementApi.addRemoteDatabase(
            type,
            serviceName,
            framework.port,
            {
              address,
              ...user,
              ...options,
            },
          );

          created.nodeIds.push(node_id);
          await api.inventoryApi.waitForExporterRunning(service_id, exporterType);
          ids.push((await api.inventoryApi.getServiceExporter(service_id, exporterType)).agent_id);
        }

        return ids;
      },
    );

    await pmmTest.step('PMM Server logs configure the exporters without their credentials', async () => {
      const logs = await Promise.all(
        logFiles.map(async (file) => {
          const log = await api.serverApi.getLogFile(file);

          return {
            file,
            leaked: remoteServices
              .flatMap(({ user: { password, username } }) => [password, `${username}:`, `${username}@`])
              .filter((value) => log.includes(value)),
            missingExporters: exporterIds.filter((id) => !log.includes(id)),
            redacted: log.includes('***REDACTED***'),
          };
        }),
      );

      expect(logs, 'each log must name every new exporter and redact its password and DSN').toEqual(
        logFiles.map((file) => ({ file, leaked: [], missingExporters: [], redacted: true })),
      );
    });
  },
);

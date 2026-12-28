import pmmTest from '@fixtures/pmmTest';
import { frameworkServices } from '@helpers/frameworkServices.helper';
import { serviceConnections, testDatabase, testUser } from '@helpers/serviceConnection.helper';
import {
  exporterHttpStatus,
  exporterLocalHttpStatus,
  metricsSettingsChanges,
  ServiceMetricsSettings,
  toMetricsSettings,
} from '@helpers/serviceMetrics.helper';
import { Timeouts } from '@helpers/timeouts';
import { AgentStatus, GetService } from '@interfaces/inventory';
import { expect } from '@playwright/test';

for (const {
  createUser,
  dropUser,
  exporterType,
  hasDatabase,
  name,
  original,
  serviceRegex,
} of serviceConnections) {
  pmmTest.describe(`Edit service connection | ${name}`, () => {
    let service: GetService;
    let container: string;

    pmmTest.beforeEach(async ({ api, cliHelper, credentials, dockerHelper, grafanaHelper }) => {
      await grafanaHelper.authorize();
      service = await api.inventoryApi.getServiceDetailsByRegex(serviceRegex);
      container = await dockerHelper.getServiceContainer(api, service);
      cliHelper.execSilent(dropUser(container, credentials));
      cliHelper.execSilent(createUser(container, credentials)).assertSuccess();
    });

    pmmTest.afterEach(async ({ api, cliHelper, credentials }) => {
      const { agentPassword, password, username } = original(credentials);
      const exporter = await api.inventoryApi.getServiceExporter(service.service_id, exporterType);

      // Without a custom agent password the exporter's endpoint takes its agent ID.
      await api.inventoryApi.updateService(service.service_id, service.service_type, {
        agent_password: agentPassword ?? exporter.agent_id,
        password,
        username,
        ...(hasDatabase && { database: service.database_name }),
      });
      // Only once the service is back on its own credentials, which a failed restore leaves on the test user.
      cliHelper.execSilent(dropUser(container, credentials)).assertSuccess();
    });

    pmmTest(
      `PMM-T2693 - Verify Connection section shows the current settings and hides passwords for ${name} service @inventory`,
      async ({ api, editServicePage }) => {
        const exporter = await api.inventoryApi.getServiceExporter(service.service_id, exporterType);

        await editServicePage.open(service.service_id);
        await editServicePage.verifyConnection({
          database: hasDatabase ? service.database_name : undefined,
          username: exporter.username,
        });
        await expect(editServicePage.inputs.database).toBeVisible({ visible: !!hasDatabase });
        await expect(editServicePage.buttons.saveChanges).toBeDisabled();
      },
    );

    pmmTest(
      `PMM-T2694 - Verify changing database, username, password and agent password of ${name} service @inventory`,
      async ({ api, dockerHelper, editServicePage }) => {
        const connection = { ...testUser, database: hasDatabase ? testDatabase : undefined };

        await editServicePage.open(service.service_id);
        await editServicePage.editConnection(connection);

        const response = await editServicePage.saveChanges(service.service_id);

        await editServicePage.verifySaved(response);
        await expect(editServicePage.builders.successMessage(service.service_name)).toBeVisible();

        await expect
          .poll(
            async () => {
              const { database_name } = await api.inventoryApi.getServiceById(service.service_id);
              const { is_agent_password_set, status, username } = await api.inventoryApi.getServiceExporter(
                service.service_id,
                exporterType,
              );

              return { database_name, is_agent_password_set, status, username };
            },
            { message: `${exporterType} after connection edit`, timeout: Timeouts.ONE_MINUTE },
          )
          .toEqual({
            database_name: hasDatabase ? testDatabase : service.database_name,
            is_agent_password_set: true,
            status: AgentStatus.running,
            username: testUser.username,
          });

        const { listen_port } = await api.inventoryApi.getServiceExporter(service.service_id, exporterType);
        const metricsStatus = (agentPassword: string) =>
          dockerHelper.getHttpStatus(
            container,
            `http://pmm:${agentPassword}@127.0.0.1:${listen_port}/metrics`,
          );

        // The exporter picks up the new agent password only once pmm-agent has restarted it.
        await expect
          .poll(() => metricsStatus(testUser.agentPassword), {
            message: 'exporter accepts the new agent password',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual('200');
        await expect
          .poll(() => metricsStatus('wrong-agent-password'), {
            message: 'exporter rejects another agent password',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual('401');

        await editServicePage.open(service.service_id);
        await editServicePage.verifyConnection(connection);
      },
    );

    pmmTest(
      `PMM-T2695 - Verify wrong password is rejected by the connection check for ${name} service @inventory`,
      async ({ api, credentials, editServicePage }) => {
        const { username } = original(credentials);

        await editServicePage.open(service.service_id);
        await editServicePage.editConnection({ password: 'wrong-password', username: testUser.username });

        const response = await editServicePage.saveChanges(service.service_id);

        await editServicePage.verifyRefused(
          response,
          service.service_id,
          'connection check fails with a wrong password',
        );
        expect(
          (await api.inventoryApi.getServiceExporter(service.service_id, exporterType)).username,
          'stored username is unchanged',
        ).toEqual(username);
      },
    );
  });
}

pmmTest.describe('Edit service connection | valkey agent password', () => {
  const { exporterType, serviceRegex } = frameworkServices.valkey;
  let service: GetService;
  let container: string;
  let original: ServiceMetricsSettings;

  pmmTest.beforeEach(async ({ api, dockerHelper, grafanaHelper }) => {
    await grafanaHelper.authorize();
    service = await api.inventoryApi.getServiceDetailsByRegex(serviceRegex);
    container = await dockerHelper.getServiceContainer(api, service);
    original = toMetricsSettings(await api.inventoryApi.getServiceExporter(service.service_id, exporterType));
    await api.inventoryApi.updateService(
      service.service_id,
      service.service_type,
      metricsSettingsChanges({ ...original, exposeExporter: false, metricsMode: 'METRICS_MODE_PUSH' }),
    );
  });

  pmmTest.afterEach(async ({ api }) => {
    const { agent_id } = await api.inventoryApi.getServiceExporter(service.service_id, exporterType);

    await api.inventoryApi.updateService(service.service_id, service.service_type, {
      agent_password: agent_id,
      ...metricsSettingsChanges(original),
    });
  });

  pmmTest(
    'PMM-T3002 - Verify the Valkey exporter asks for its Agent ID, then only for the agent password set in Edit service @inventory',
    async ({ api, dockerHelper, editServicePage }) => {
      const agentPassword = 'Agent_Secret2';
      const { agent_id, username } = await api.inventoryApi.getServiceExporter(
        service.service_id,
        exporterType,
      );
      const localStatus = (password?: string) =>
        exporterLocalHttpStatus(api, dockerHelper, container, service, exporterType, password);

      await pmmTest.step('The exporter asks for its Agent ID', async () => {
        await expect
          .poll(() => localStatus(agent_id), {
            message: 'exporter accepts its Agent ID',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual('200');
        await expect
          .poll(() => localStatus(), {
            message: 'exporter refuses a request without credentials',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual('401');
        await expect
          .poll(() => localStatus('wrong-agent-password'), {
            message: 'exporter refuses a wrong password',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual('401');
      });

      await pmmTest.step('Set the agent password in Edit service', async () => {
        await editServicePage.openFromServicesList(service.service_name);
        await expect(editServicePage.builders.title(service.service_name)).toBeVisible();
        await editServicePage.editConnection({ agentPassword, username });
        await editServicePage.verifySaved(await editServicePage.saveChanges(service.service_id));
        await expect(editServicePage.builders.successMessage(service.service_name)).toBeVisible();
      });

      await pmmTest.step('The exporter asks only for the new agent password', async () => {
        await expect
          .poll(() => localStatus(agent_id), {
            message: 'exporter refuses its Agent ID',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual('401');
        await expect
          .poll(() => localStatus(agentPassword), {
            message: 'exporter accepts the new agent password',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual('200');
      });

      await pmmTest.step('PMM Server pulls the metrics with the agent password', async () => {
        await editServicePage.open(service.service_id);
        await editServicePage.editMetrics({ metricsMode: 'METRICS_MODE_PULL' });
        await editServicePage.verifySaved(await editServicePage.saveChanges(service.service_id));
        await expect(editServicePage.builders.successMessage(service.service_name)).toBeVisible();
        await expect
          .poll(() => exporterHttpStatus(api, dockerHelper, container, service, exporterType), {
            message: 'a pulled exporter refuses PMM Server a request without credentials',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual('401');
        await expect
          .poll(
            async () =>
              (await api.grafanaApi.getActiveTargets())
                .filter(({ labels }) => labels.instance === agent_id)
                .map(({ health }) => health),
            { message: 'PMM Server scrapes the pulled exporter', timeout: Timeouts.TWO_MINUTES },
          )
          .toEqual(['up']);
        await api.prometheusApi.waitForNewValue(`redis_up{service_name="${service.service_name}"}`, 1);
      });
    },
  );

  pmmTest(
    'PMM-T3003 - Verify metrics keep arriving when an agent password contains template brackets @inventory',
    async ({ agentsPage, api, dockerHelper, editServicePage, page, servicesPage }) => {
      const agentPassword = 'Agent{{Secret1';
      const bracketsPassword = '{{[[((<<<%';
      const nodeLoad = `node_load1{node_name="${service.node_name}"}`;
      const { username } = await api.inventoryApi.getServiceExporter(service.service_id, exporterType);
      const localStatus = (password?: string) =>
        exporterLocalHttpStatus(api, dockerHelper, container, service, exporterType, password);

      await pmmTest.step(`Set the agent password ${agentPassword} in Edit service`, async () => {
        await editServicePage.openFromServicesList(service.service_name);
        await expect(editServicePage.builders.title(service.service_name)).toBeVisible();
        await editServicePage.editConnection({ agentPassword, username });
        await editServicePage.verifySaved(await editServicePage.saveChanges(service.service_id));
        await expect(editServicePage.builders.successMessage(service.service_name)).toBeVisible();
      });

      await pmmTest.step('vmagent and the exporter keep running with the agent password', async () => {
        await expect
          .poll(() => localStatus(agentPassword), {
            message: 'exporter accepts the agent password',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual('200');
        await page.goto(agentsPage.serviceAgentsUrl(service.service_id));
        await expect(agentsPage.builders.agentStatus('VictoriaMetrics agent')).toHaveText('Running', {
          timeout: Timeouts.THIRTY_SECONDS,
        });
        await expect(agentsPage.builders.agentStatus('Valkey exporter')).toHaveText('Running');
      });

      await pmmTest.step('The client keeps pushing and the exporter refuses a wrong password', async () => {
        await api.prometheusApi.waitForNewSample(nodeLoad);
        await api.prometheusApi.waitForNewValue(`redis_up{service_name="${service.service_name}"}`, 1);
        await expect
          .poll(() => localStatus('wrong-agent-password'), {
            message: 'exporter refuses a wrong password',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual('401');
      });

      await pmmTest.step(`Set the agent password ${bracketsPassword} in Edit service`, async () => {
        await editServicePage.open(service.service_id);
        await editServicePage.editConnection({ agentPassword: bracketsPassword, username });
        await editServicePage.verifySaved(await editServicePage.saveChanges(service.service_id));
        await expect(editServicePage.builders.successMessage(service.service_name)).toBeVisible();
      });

      await pmmTest.step('PMM Server lists the service and the client keeps pushing', async () => {
        await expect
          .poll(() => localStatus(bracketsPassword), {
            message: 'exporter accepts the agent password with every bracket pair',
            timeout: Timeouts.ONE_MINUTE,
          })
          .toEqual('200');
        await page.goto(servicesPage.url);
        await servicesPage.filterByServiceName(service.service_name);
        await expect(servicesPage.builders.serviceRow(service.service_name)).toBeVisible({
          timeout: Timeouts.THIRTY_SECONDS,
        });
        await api.prometheusApi.waitForNewSample(nodeLoad);
        await api.prometheusApi.waitForNewValue(`redis_up{service_name="${service.service_name}"}`, 1);
      });
    },
  );
});

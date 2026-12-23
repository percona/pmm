import pmmTest from '@fixtures/pmmTest';
import {
  OptionValue,
  readOption,
  serviceOptionsSettings,
  toFormValue,
  toOptionChange,
} from '@helpers/serviceOptions.helper';
import {
  currentQuerySource,
  offeredQuerySources,
  QuerySource,
  querySourceChanges,
  serviceQanSources,
} from '@helpers/serviceQan.helper';
import { Timeouts } from '@helpers/timeouts';
import { AgentStatus, GetService } from '@interfaces/inventory';
import { expect } from '@playwright/test';

const MIB = 1_024 * 1_024;

for (const { exporterType, name, options, serviceRegex } of serviceOptionsSettings) {
  pmmTest.describe(`Edit service options | ${name}`, () => {
    let service: GetService;
    let container: string;

    pmmTest.beforeEach(async ({ api, dockerHelper, grafanaHelper }) => {
      await grafanaHelper.authorize();
      service = await api.inventoryApi.getServiceDetailsByRegex(serviceRegex);
      container = await dockerHelper.getServiceContainer(api, service);
    });

    for (const option of options) {
      pmmTest.describe(option.label, () => {
        let original: OptionValue;

        pmmTest.beforeEach(async ({ api }) => {
          original = readOption(option, await api.inventoryApi.getServiceById(service.service_id));
        });

        pmmTest.afterEach(async ({ api }) => {
          await api.inventoryApi.updateService(
            service.service_id,
            service.service_type,
            toOptionChange(option, original),
          );
        });

        pmmTest(
          `PMM-T2717 - Verify changing ${option.label} of ${name} service @inventory`,
          async ({ api, dockerHelper, editServicePage }) => {
            const edited = option.edit(original);

            await editServicePage.open(service.service_id);
            await editServicePage.verifyOption(option.field, toFormValue(original));
            await editServicePage.saveUntilKept(
              service.service_id,
              () => editServicePage.editOption(option.field, toFormValue(edited)),
              async () => readOption(option, await api.inventoryApi.getServiceById(service.service_id)),
              edited,
              `${option.label} stored for ${service.service_name}`,
            );

            await expect
              .poll(
                async () =>
                  (await api.inventoryApi.getServiceExporter(service.service_id, exporterType)).status,
                { message: `${exporterType} runs after the change`, timeout: Timeouts.ONE_MINUTE },
              )
              .toEqual(AgentStatus.running);

            const exporter = await api.inventoryApi.getServiceExporter(service.service_id, exporterType);
            const commandLine = option.commandLine?.(edited);

            if (commandLine) {
              await dockerHelper.verifyExporterCommandLine(container, exporter.listen_port, commandLine);
            }

            await editServicePage.open(service.service_id);
            await editServicePage.verifyOption(option.field, toFormValue(edited));
          },
        );
      });
    }
  });
}

const psQan = serviceQanSources.ps;

pmmTest.describe('Edit service slow log rotation | ps', () => {
  let service: GetService;
  let originalSource: QuerySource;
  let originalRotation: number;

  pmmTest.beforeEach(async ({ api, grafanaHelper }) => {
    await grafanaHelper.authorize();
    service = await api.inventoryApi.getServiceDetailsByRegex(psQan.serviceRegex);
    originalSource = currentQuerySource(psQan, service);
    originalRotation = Number(
      service.agents.find(({ agent_type }) => agent_type === 'qan-mysql-slowlog-agent')?.max_query_log_size ??
        0,
    );
  });

  // A slow log agent the service had keeps its rotation size, stored 0 for disabled, which the API takes as -1.
  // Any other source is put back, which drops the slow log agent and its rotation size with it.
  pmmTest.afterEach(async ({ api }) => {
    const current = currentQuerySource(psQan, await api.inventoryApi.getServiceById(service.service_id));

    if (originalSource === 'slowlog') {
      await api.inventoryApi.updateService(service.service_id, service.service_type, {
        max_slowlog_file_size: originalRotation || -1,
      });
    } else if (current !== originalSource) {
      await api.inventoryApi.updateService(
        service.service_id,
        service.service_type,
        querySourceChanges(psQan, originalSource),
      );
    }
  });

  pmmTest(
    'PMM-T2718 - Verify changing slow log rotation size of ps service @inventory',
    async ({ api, editServicePage }) => {
      // The form takes MiB; the server stores bytes, and a disabled rotation (-1) as 0.
      for (const { mib, stored } of [
        { mib: '256', stored: 256 * MIB },
        { mib: '-1', stored: 0 },
      ]) {
        await pmmTest.step(`Change slow log rotation size to ${mib} MiB`, async () => {
          await editServicePage.open(service.service_id);
          await editServicePage.builders.querySourceOption('slowlog').check();
          await editServicePage.inputs.maxSlowlogFileSize.fill(mib);

          const response = await editServicePage.saveChanges(service.service_id);

          await editServicePage.verifySaved(response);
          await expect
            .poll(
              async () => {
                const { agents } = await api.inventoryApi.getServiceById(service.service_id);
                const slowlog = agents.find(({ agent_type }) => agent_type === 'qan-mysql-slowlog-agent');

                return slowlog && Number(slowlog.max_query_log_size);
              },
              { message: 'slow log rotation size stored', timeout: Timeouts.THIRTY_SECONDS },
            )
            .toEqual(stored);

          await editServicePage.open(service.service_id);
          await editServicePage.verifyQuerySource('slowlog', offeredQuerySources(psQan));
          await expect(editServicePage.inputs.maxSlowlogFileSize).toHaveValue(mib);
        });
      }
    },
  );
});

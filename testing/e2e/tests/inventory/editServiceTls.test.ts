import pmmTest from '@fixtures/pmmTest';
import { serviceMetricsSettings } from '@helpers/serviceMetrics.helper';
import {
  expectedTlsSecrets,
  serviceTlsSettings,
  storedTlsSecrets,
  tlsKeyPassword,
  tlsOffChanges,
} from '@helpers/serviceTls.helper';
import { Timeouts } from '@helpers/timeouts';
import { GetService } from '@interfaces/inventory';
import { expect } from '@playwright/test';

const tlsOff = { tls: false, tlsSkipVerify: false };

for (const settings of serviceTlsSettings) {
  const { certificateFields, exporterType, name, serverTls, serviceRegex } = settings;

  pmmTest.describe(`Edit service TLS | ${name}`, () => {
    let service: GetService;
    let tlsServerContainer: string | undefined;
    let restoreTlsOff: boolean;

    pmmTest.beforeEach(async ({ api, grafanaHelper }) => {
      restoreTlsOff = false;
      await grafanaHelper.authorize();
      service = await api.inventoryApi.getServiceDetailsByRegex(serviceRegex);

      const { tls } = await api.inventoryApi.getServiceExporter(service.service_id, exporterType);

      // Stored certificates are never returned, so only a service without TLS can be put back as it was.
      expect(!!tls, `${service.service_name} must be monitored without TLS`).toBe(false);
      restoreTlsOff = true;
    });

    pmmTest.afterEach(async ({ api, cliHelper, credentials }) => {
      // Before TLS goes off, so the connection check finds the database taking connections without it again.
      if (serverTls && tlsServerContainer) {
        const container = tlsServerContainer;

        tlsServerContainer = undefined;
        cliHelper.execSilent(serverTls.disable(container, credentials)).assertSuccess();
        await expect
          .poll(() => cliHelper.execSilent(serverTls.plainProbe(container, credentials)).code, {
            message: `${container} takes connections without TLS again`,
            timeout: Timeouts.TWO_MINUTES,
          })
          .toEqual(0);
      }
      if (restoreTlsOff) {
        // pmm-managed saves an Agent status change over the whole Agent row, so a status the exporter reported while
        // TLS went off can write the old TLS settings back just after the change; read them once that has landed.
        await expect(async () => {
          await api.inventoryApi.updateService(
            service.service_id,
            service.service_type,
            tlsOffChanges(certificateFields),
          );
          await new Promise((resolve) => setTimeout(resolve, Timeouts.TWO_SECONDS));

          const { tls } = await api.inventoryApi.getServiceExporter(service.service_id, exporterType);

          expect(!!tls, `${service.service_name} stays monitored without TLS`).toBe(false);
        }).toPass({ timeout: Timeouts.THIRTY_SECONDS });
      }
    });

    pmmTest(
      `PMM-T2732 - Verify TLS section shows the current settings and the ${name} certificate fields @inventory`,
      async ({ editServicePage }) => {
        await editServicePage.open(service.service_id);
        await editServicePage.verifyTls(tlsOff, certificateFields);

        await editServicePage.editTls({ tls: true, tlsSkipVerify: false });
        await editServicePage.verifyTls({ tls: true, tlsSkipVerify: false }, certificateFields);
        await expect(editServicePage.buttons.saveChanges).toBeEnabled();

        await editServicePage.editTls(tlsOff);
        await editServicePage.verifyTls(tlsOff, certificateFields);
        await expect(editServicePage.buttons.saveChanges).toBeDisabled();
      },
    );

    pmmTest(
      `PMM-T2733 - Verify enabling TLS is rejected by the connection check when the ${name} server cannot be verified @inventory`,
      async ({ api, editServicePage, tlsHelper }) => {
        const { cert } = tlsHelper.generateSelfSignedCertificate('pmm-untrusted-ca');

        await editServicePage.open(service.service_id);
        // Without a CA field the system roots are used, so a server without TLS or with its own certificate fails either way.
        await editServicePage.editTls(
          { tls: true, tlsSkipVerify: false },
          certificateFields.includes('tlsCa') ? { tlsCa: cert } : {},
        );

        const response = await editServicePage.saveChanges(service.service_id);

        await editServicePage.verifyRefused(
          response,
          service.service_id,
          'connection check fails when the server cannot be verified',
        );

        const exporter = await api.inventoryApi.getServiceExporter(service.service_id, exporterType);

        expect(!!exporter.tls, 'TLS stays off').toBe(false);
        expect(storedTlsSecrets(settings, exporter), 'no TLS secret is stored').toEqual(
          expectedTlsSecrets(settings, false),
        );
      },
    );

    pmmTest(
      `PMM-T2734 - Verify enabling TLS with skipped verification and the ${name} certificates @inventory`,
      async ({ api, editServicePage, tlsHelper }) => {
        const { cert, key } = tlsHelper.generateSelfSignedCertificate();
        const certificates = {
          tlsCa: cert,
          tlsCert: cert,
          tlsCertificateKey: `${cert}\n${key}`,
          tlsCertificateKeyFilePassword: tlsKeyPassword,
          tlsKey: key,
        };
        const tlsOn = { tls: true, tlsSkipVerify: true };

        await editServicePage.open(service.service_id);
        await editServicePage.editTls(
          tlsOn,
          Object.fromEntries(certificateFields.map((field) => [field, certificates[field]])),
        );

        // The service is monitored without TLS, so the connection check could refuse the change.
        const response = await editServicePage.saveChanges(service.service_id, { skipConnectionCheck: true });

        await editServicePage.verifySaved(response);
        await expect(editServicePage.builders.successMessage(service.service_name)).toBeVisible();

        await expect
          .poll(
            async () => {
              const exporter = await api.inventoryApi.getServiceExporter(service.service_id, exporterType);

              return {
                secrets: storedTlsSecrets(settings, exporter),
                tls: !!exporter.tls,
                tlsSkipVerify: !!exporter.tls_skip_verify,
              };
            },
            { message: `${exporterType} TLS settings after edit`, timeout: Timeouts.THIRTY_SECONDS },
          )
          .toEqual({
            secrets: expectedTlsSecrets(settings, true),
            tls: true,
            tlsSkipVerify: true,
          });

        await editServicePage.open(service.service_id);
        await editServicePage.verifyTls(tlsOn, certificateFields);
      },
    );

    if (serverTls) {
      // Without a CA field the exporter checks the server certificate against the system roots, which it fails.
      const verifiable = certificateFields.includes('tlsCa');
      const upMetric = serviceMetricsSettings.find((metrics) => metrics.name === name)?.upMetric;

      if (!upMetric) throw new Error(`${name} has no up metric in serviceMetricsSettings`);

      pmmTest(
        `PMM-T2735 - Verify ${name} exporter works over TLS once enabled${verifiable ? ', with and without verification' : ''} @inventory`,
        async ({ api, cliHelper, credentials, dockerHelper, editServicePage }) => {
          const container = await dockerHelper.getServiceContainer(api, service);
          const exporter = () => api.inventoryApi.getServiceExporter(service.service_id, exporterType);
          const up = `${upMetric}{service_name="${service.service_name}"}`;

          await pmmTest.step(
            `${container} takes ${serverTls.tlsOnly ? 'only ' : ''}TLS connections`,
            async () => {
              tlsServerContainer = container;
              cliHelper.execSilent(serverTls.enable(container, credentials)).assertSuccess();
              // A restarted database takes a moment to read its TLS settings after systemd returns.
              await expect
                .poll(() => cliHelper.execSilent(serverTls.tlsProbe(container, credentials)).code, {
                  message: `${container} takes TLS connections`,
                  timeout: Timeouts.TWO_MINUTES,
                })
                .toEqual(0);
              expect(
                cliHelper.execSilent(serverTls.plainProbe(container, credentials)).code === 0,
                `${container} takes connections without TLS`,
              ).toBe(!serverTls.tlsOnly);
            },
          );

          // The server certificate names the host the exporter connects to, so it passes verification too.
          for (const tlsSkipVerify of verifiable ? [true, false] : [true]) {
            await pmmTest.step(
              tlsSkipVerify
                ? 'Enable TLS without verification'
                : 'Verify the server certificate against the CA',
              async () => {
                await editServicePage.verifyTlsChange(
                  service.service_id,
                  { tls: true, tlsSkipVerify },
                  tlsSkipVerify ? serverTls.certificates(cliHelper, container) : {},
                  certificateFields,
                  exporter,
                );
                await api.prometheusApi.waitForNewValue(up, 1);
              },
            );
          }
        },
      );
    }
  });
}

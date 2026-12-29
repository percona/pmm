import Api from '@api/api';
import pmmTest from '@fixtures/pmmTest';
import CliHelper from '@helpers/cli.helper';
import DockerHelper from '@helpers/docker.helper';
import TelemetryHelper from '@helpers/telemetry.helper';
import { Timeouts } from '@helpers/timeouts';
import { APIRequestContext, expect } from '@playwright/test';

const adminPassword = process.env.ADMIN_PASSWORD || 'admin';
const dockerVersion = process.env.DOCKER_VERSION || 'perconalab/pmm-server:3-dev-latest';

pmmTest.describe('PMM Server API usage telemetry', () => {
  const container = 'pmm-server-api-usage-telemetry';
  const port = 461;
  const baseURL = `https://127.0.0.1:${port}/`;
  const cliHelper = new CliHelper();
  const telemetry = new TelemetryHelper(cliHelper, container);
  let api: Api;
  let request: APIRequestContext;

  pmmTest.beforeAll(async ({ playwright }) => {
    cliHelper.removeContainer(container);
    new DockerHelper(cliHelper).startContainer(
      container,
      `--publish ${port}:8443 -e GF_SECURITY_ADMIN_PASSWORD=${CliHelper.shellQuote(adminPassword)} -e PMM_DEBUG=1` +
        ' -e PMM_DEV_TELEMETRY_INTERVAL=15s -e PMM_DEV_TELEMETRY_DISABLE_SEND=1' +
        ` -e PMM_DEV_TELEMETRY_DISABLE_START_DELAY=1 ${dockerVersion}`,
    );

    request = await playwright.request.newContext({ baseURL, ignoreHTTPSErrors: true });
    api = new Api(request);
    await api.serverApi.waitForReady(Timeouts.FIVE_MINUTES);
  });

  pmmTest.afterAll(async () => {
    await request?.dispose();
    cliHelper.removeContainer(container);
  });

  pmmTest(
    'PMM-T2989 - Verify telemetry reports PMM Server API usage per caller origin for pmm-managed only @server-telemetry',
    async () => {
      const versionCalls = () =>
        TelemetryHelper.jsonItems(telemetry.latestCapture().pmm_server_api_usage)
          .filter((item) => item['2'] === 'Version')
          .sort((a, b) => a['1'].localeCompare(b['1']));
      const versionItem = (origin: string, count: number) => ({
        1: origin,
        2: 'Version',
        3: 'server.v1.ServerService',
        4: 'unary',
        5: 'pmm-managed',
        6: String(count),
      });
      const sendVersionCalls = (count: number, referer?: string) =>
        Promise.all(Array.from({ length: count }, () => api.serverApi.getDistributionMethod(referer)));

      await pmmTest.step(
        'Send 8 external and 4 internal Version calls, then wait for two new reports',
        async () => {
          await sendVersionCalls(8);
          await sendVersionCalls(4, baseURL);

          expect(
            Object.keys(await telemetry.waitForFreshCapture()),
            'The report has no pmm_server_api_usage key',
          ).toContain('pmm_server_api_usage');
          await expect
            .poll(versionCalls, {
              message: 'pmm_server_api_usage did not count 8 external and 4 internal Version calls',
              timeout: Timeouts.TWO_MINUTES,
            })
            .toEqual([versionItem('external', 8), versionItem('internal', 4)]);
        },
      );

      await pmmTest.step('Every item comes from pmm-managed, once per label set', async () => {
        await expect(async () => {
          expect(
            await api.prometheusApi.instantQuery('grpc_server_msg_received_total{job="qan-api2"}'),
            'qan-api2 exports no grpc_server_msg_received_total series',
          ).not.toEqual([]);
        }).toPass({ timeout: Timeouts.TWO_MINUTES });

        const items = TelemetryHelper.jsonItems(telemetry.latestCapture().pmm_server_api_usage);
        const labelSets = items.map((item) =>
          ['1', '2', '3', '4', '5'].map((field) => item[field]).join('/'),
        );

        expect(items.length, 'pmm_server_api_usage has no items').toBeGreaterThan(0);
        expect(new Set(items.map((item) => item['5'])), 'An item is not from pmm-managed').toEqual(
          new Set(['pmm-managed']),
        );
        expect(new Set(labelSets).size, `Duplicate label sets in ${labelSets.join(', ')}`).toEqual(
          items.length,
        );
        expect(
          items.filter((item) => item['1'] === 'internal').map((item) => item['2']),
          'Readiness is not counted as internal',
        ).toContain('Readiness');
      });

      await pmmTest.step(
        'Send 8 more external Version calls and see only the external count grow',
        async () => {
          await sendVersionCalls(8);

          await expect
            .poll(versionCalls, {
              message: 'pmm_server_api_usage did not count 16 external and 4 internal Version calls',
              timeout: Timeouts.TWO_MINUTES,
            })
            .toEqual([versionItem('external', 16), versionItem('internal', 4)]);
        },
      );
    },
  );
});

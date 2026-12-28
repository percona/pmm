import { createHmac } from 'node:crypto';
import pmmTest from '@fixtures/pmmTest';
import { skipUnless } from '@helpers/skipUnless';
import { expect } from '@playwright/test';
import apiEndpoints from '@helpers/apiEndpoints';

// A trace would keep the request headers, and with them the token.
pmmTest.use({ trace: 'off' });

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorizeSession();
});

pmmTest(
  'PMM-T00032 - Verify PMM Extensions takes its internal token sent to it directly but not through PMM, where a signed-in user still gets in @operations',
  // eslint-disable-next-line @typescript-eslint/no-unused-vars -- so the test skips when Operations is off
  async ({ cliHelper, operationsStack, page }, testInfo) => {
    // Unless a deployment sets the token, both sides derive it from the key PMM Server shares with PMM Extensions.
    const secretKey = cliHelper.execSilent('docker exec pmm-server cat /srv/extensions/SECRET_KEY').stdout;
    const internalToken =
      process.env.EXTENSIONS_INTERNAL_TOKEN ||
      createHmac('sha256', secretKey.trim()).update('extensions-internal-token').digest('hex');
    const extensionsUrl = process.env.PMM_EXTENSIONS_URL || 'http://127.0.0.1:9000';

    skipUnless(
      testInfo,
      !!process.env.EXTENSIONS_INTERNAL_TOKEN || secretKey !== '',
      'Needs EXTENSIONS_INTERNAL_TOKEN or PMM Server in a container on this host',
    );

    const exchange = await page.request.post(apiEndpoints.extensions.sessionExchange);

    expect(exchange.status(), 'PMM Extensions gives the signed-in user a token').toEqual(200);

    const { access_token: userToken } = (await exchange.json()) as { access_token: string };

    // Playwright's own error for a failed request quotes the headers, and with them the token.
    const historyStatus = async (url: string, token: string) => {
      const response = await page.request
        .get(url, { headers: { Authorization: `Bearer ${token}` } })
        .catch(() => undefined);

      return response?.status() ?? `no answer from ${url}`;
    };

    expect(
      {
        'internal token, directly': await historyStatus(
          `${extensionsUrl}${apiEndpoints.extensions.taskHistory}`,
          internalToken,
        ),
        'internal token, through PMM': await historyStatus(
          apiEndpoints.extensions.taskHistory,
          internalToken,
        ),
        "signed-in user's token, through PMM": await historyStatus(
          apiEndpoints.extensions.taskHistory,
          userToken,
        ),
      },
      'what PMM Extensions answers a read of its task history',
    ).toEqual({
      'internal token, directly': 200,
      'internal token, through PMM': 403,
      "signed-in user's token, through PMM": 200,
    });
  },
);

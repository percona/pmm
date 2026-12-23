import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import apiEndpoints from '@helpers/apiEndpoints';
import { Timeouts } from '@helpers/timeouts';

pmmTest.describe('PMM server upgrade tests', () => {
  pmmTest.describe.configure({ mode: 'serial', retries: 0 });

  pmmTest.beforeEach(async ({ context, grafanaHelper, page }) => {
    if (!process.env.PMM_SERVER_LATEST?.trim()) {
      throw new Error('PMM_SERVER_LATEST env var is required for the upgrade version check');
    }

    // pmmTest mocks the updates endpoint; the real version is needed here.
    await page.unroute(apiEndpoints.server.updates);
    await context.unroute(apiEndpoints.server.updates);
    await grafanaHelper.authorize();
  });

  pmmTest(
    'PMM-T288 - Verify user can see the available update before upgrade [critical] @pmm-upgrade',
    async ({ updatesPage }) => {
      const { installed, latest } = await updatesPage.getUpdateInfo();
      const installedVersion = installed?.version ?? '';
      const latestVersion = latest?.version ?? '';

      expect(installedVersion, 'PMM Server should report its installed version').not.toBe('');
      expect(latestVersion, 'PMM Server should report the available version').not.toBe('');
      await updatesPage.open();
      await expect(updatesPage.elements.availableSection).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await expect(updatesPage.elements.newVersionLine).toContainText(latestVersion);
      await expect(updatesPage.elements.runningVersionLine).toContainText(installedVersion);
    },
  );

  pmmTest(
    'PMM-T3 - Verify user is able to Upgrade PMM version [blocker] @pmm-upgrade',
    async ({ updatesPage }) => {
      const info = await updatesPage.getUpdateInfo();

      expect(info.update_available, 'An update should be available before upgrading').toBe(true);
      await updatesPage.upgrade();
    },
  );

  pmmTest(
    'Verify pmm server is upgraded to correct version @pmm-upgrade @post-upgrade @post-server-upgrade',
    async ({ updatesPage }) => {
      await expect
        .poll(async () => (await updatesPage.getUpdateInfo()).installed?.version, {
          message: 'Installed PMM version should match the target after upgrade',
          timeout: Timeouts.TWO_MINUTES,
        })
        .toContain(process.env.PMM_SERVER_LATEST?.trim());
    },
  );
});

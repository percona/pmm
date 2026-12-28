import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import apiEndpoints from '@helpers/apiEndpoints';
import { Timeouts } from '@helpers/timeouts';

// Resolved per test rather than at module scope: Playwright imports every spec
// during collection, so a top-level throw here fails unrelated --grep runs too.
const getExpectedVersion = () => {
  const version = process.env.PMM_SERVER_LATEST?.trim();

  if (!version) {
    throw new Error('PMM_SERVER_LATEST env var is required for @post-release tests');
  }

  return version;
};

let expectedVersion: string;

pmmTest.beforeAll(async () => {
  expectedVersion = getExpectedVersion();
});

pmmTest.beforeEach(async ({ context, page }) => {
  await page.unroute(apiEndpoints.server.updates);
  await context.unroute(apiEndpoints.server.updates);
});

pmmTest(
  'PMM-T2200 - Verify new release is available for upgrade @post-release',
  async ({ grafanaHelper, updatesPage }) => {
    await grafanaHelper.authorize();

    const updateInfo = await pmmTest.step('Check version service reports an update', async () => {
      const info = await updatesPage.getUpdateInfo();

      expect(info.update_available, 'A new release should be available for upgrade').toBe(true);

      return info;
    });

    expect(updateInfo.latest?.version, 'Available version should match the released version').toContain(
      expectedVersion,
    );

    await pmmTest.step('Verify available version is displayed on the Updates page', async () => {
      await updatesPage.open();
      await expect(updatesPage.elements.availableSection).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await expect(updatesPage.elements.availableSection).toContainText(expectedVersion);
      await expect(updatesPage.elements.newVersionLine).toContainText(expectedVersion);
    });
  },
);

pmmTest(
  'PMM-T2201 - Verify the update dialog release notes link @post-release',
  async ({ grafanaHelper, page, updatesPage }) => {
    await grafanaHelper.authorize();

    const releaseNotesUrl = (await updatesPage.getUpdateInfo()).latest?.release_notes_url ?? '';

    expect(releaseNotesUrl, 'The version service should report the release notes URL').not.toBe('');
    // The dialog with the link shows only to a user who never snoozed an update, as the fixture's
    // users/me mock reports, once the release is more than an hour old.
    await page.route(apiEndpoints.server.updates, async (route) => {
      const response = await route.fetch();
      const body = (await response.json()) as { latest?: Record<string, unknown> };

      await route.fulfill({
        body: JSON.stringify({ ...body, latest: { ...body.latest, timestamp: new Date(0).toISOString() } }),
        contentType: 'application/json',
        response,
      });
    });
    await page.goto(updatesPage.homeUrl);
    await expect(updatesPage.buttons.releaseNotes).toHaveAttribute('href', releaseNotesUrl, {
      timeout: Timeouts.THIRTY_SECONDS,
    });

    await pmmTest.step('Open release notes and verify the released version', async () => {
      const { newTab } = await updatesPage.clickReleaseNotes(updatesPage.buttons.releaseNotes);

      await expect(newTab).toHaveURL(
        `https://docs.percona.com/percona-monitoring-and-management/3/release-notes/${expectedVersion}.html`,
      );
    });
  },
);

pmmTest(
  'PMM-T2202 - Verify PMM new version on percona.com/downloads @post-release @downloads',
  async ({ downloadsPage }) => {
    await downloadsPage.open();
    await downloadsPage.selectPmmProduct();

    await pmmTest.step('Verify the new version is displayed', async () => {
      await expect(downloadsPage.elements.versionSelect).toHaveValue(expectedVersion, {
        timeout: Timeouts.THIRTY_SECONDS,
      });
    });

    await pmmTest.step('Verify the list of available OSes with packages is not empty', async () => {
      const packages = await downloadsPage.getAvailablePackages();

      expect(packages.length, 'There should be downloadable OS packages for PMM').toBeGreaterThan(0);
    });
  },
);

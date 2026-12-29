import { expect, Locator, Page } from '@playwright/test';
import BasePage from '@pages/base.page';
import pmmTest from '@fixtures/pmmTest';
import GrafanaHelper from '@helpers/grafana.helper';
import { Timeouts } from '@helpers/timeouts';

export interface UpdateInfo {
  installed?: { full_version?: string; version?: string };
  latest?: { release_notes_text?: string; release_notes_url?: string; tag?: string; version?: string };
  latest_news_url?: string;
  update_available: boolean;
}

export default class UpdatesPage extends BasePage {
  url = '/pmm-ui/updates';
  homeUrl = '/pmm-ui/graph/d/pmm-home/home-dashboard';
  builders = {};
  buttons = {
    checkUpdatesNow: this.page.getByRole('button', { name: 'Check Updates Now' }),
    lastCheck: this.grafanaIframe().getByTestId('update-last-check-button'),
    remindMeLater: this.page.getByTestId('update-modal-remind-me-button'),
    updateNow: this.page.getByRole('button', { name: 'Update now' }),
    upgradeTo: this.grafanaIframe().getByRole('button', { name: /^Upgrade to / }),
    whatsNew: this.grafanaIframe().getByRole('link', { name: "What's new" }),
  };
  elements = {
    availableSection: this.page.getByRole('heading', { name: /New update available/i }),
    installedVersion: this.grafanaIframe().getByTestId('update-installed-version'),
    lastCheckLabel: this.grafanaIframe().getByText('Last check:'),
    latestVersion: this.grafanaIframe().getByTestId('update-latest-version'),
    newVersionLine: this.page.getByText('New version:'),
    pageTitle: this.page.getByRole('heading', { exact: true, name: 'Updates' }),
    updateSuccess: this.page.getByText('PMM Server installation complete!'),
    upToDate: this.grafanaIframe().getByText('You are up to date'),
  };
  inputs = {};
  messages = {
    internalServerError: this.page.getByText('Internal server error'),
    // PMM 3.12.0 rewords the message; older servers still send the first form.
    updateCheckFailed: this.page.getByText(/(Failed to|Couldn't) check for PMM Server updates\./),
  };

  clickReleaseNotes = async (link: Locator): Promise<{ href: string | null; newTab: Page }> =>
    await pmmTest.step('Click Release Notes link in update modal', async () => {
      const href = await link.getAttribute('href');
      const [newTab] = await Promise.all([this.page.waitForEvent('popup'), link.click()]);

      return { href, newTab };
    });

  getUpdateInfo = async (): Promise<UpdateInfo> =>
    await pmmTest.step('Fetch update info from version service', async () => {
      const response = await this.page.request.get('v1/server/updates?force=true', {
        headers: GrafanaHelper.getAuthHeader(),
      });

      return (await response.json()) as UpdateInfo;
    });

  open = async (): Promise<void> =>
    await pmmTest.step('Open Updates page', async () => {
      await this.page.goto(this.url);
      await this.elements.pageTitle.waitFor({ state: 'visible' });
    });

  openHomeForWhatsNew = async (): Promise<void> =>
    await pmmTest.step('Open home page', async () => {
      // The "Update to PMM X.Y.Z" modal opens over the home page whenever an update is available.
      await this.page.addLocatorHandler(this.buttons.remindMeLater, async () => {
        await this.buttons.remindMeLater.click();
      });
      await this.page.goto(this.homeUrl);
      await expect(this.buttons.whatsNew).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    });

  upgrade = async (): Promise<void> =>
    await pmmTest.step('Upgrade PMM server via the Updates page', async () => {
      await this.open();
      await this.buttons.updateNow.waitFor({ state: 'visible', timeout: Timeouts.THIRTY_SECONDS });

      if (await this.buttons.checkUpdatesNow.isVisible()) {
        await this.buttons.checkUpdatesNow.click();
      }

      await this.buttons.updateNow.click();
      await expect(this.elements.updateSuccess).toBeVisible({ timeout: Timeouts.FIVE_MINUTES });
    });

  verifyPreUpdateWidget = async (): Promise<void> =>
    await pmmTest.step('Verify the home page update widget offers an upgrade', async () => {
      await expect(this.buttons.upgradeTo).toBeVisible({ timeout: Timeouts.FIVE_MINUTES });
      await expect(this.elements.installedVersion).toBeVisible({ timeout: Timeouts.FIVE_MINUTES });
      await expect(this.elements.latestVersion).toBeVisible();
      await expect(this.elements.upToDate).toBeHidden();
      await expect(this.buttons.lastCheck).toBeVisible();
      await expect(this.elements.lastCheckLabel).toBeVisible();
    });
}

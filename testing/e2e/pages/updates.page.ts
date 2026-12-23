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
    releaseNotes: this.page.getByTestId('update-modal-release-notes-link'),
    remindMeLater: this.page.getByTestId('update-modal-remind-me-button'),
    updateNow: this.page.getByRole('button', { name: 'Update now' }),
  };
  elements = {
    availableSection: this.page.getByRole('heading', { name: /New update available/i }),
    newVersionLine: this.page.getByText(/New version:\s*\S/),
    pageTitle: this.page.getByRole('heading', { exact: true, name: 'Updates' }),
    runningVersionLine: this.page.getByText(/Running version:\s*\S/),
    updateSuccess: this.page.getByText('PMM Server installation complete!'),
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
}

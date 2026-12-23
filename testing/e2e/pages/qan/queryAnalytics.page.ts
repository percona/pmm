import { expect } from '@playwright/test';
import BasePage from '@pages/base.page';
import { Timeouts } from '@helpers/timeouts';
import RealTimeAnalyticsPage from '@pages/qan/rta/realTimeAnalytics.page';
import StoredMetricsPage from '@pages/qan/storedMetrics/storedMetrics.page';

enum TabNames {
  realTime = 'Real-Time',
  storedMetrics = 'Stored metrics',
}

export default class QueryAnalyticsPage extends BasePage {
  url = 'pmm-ui/graph/d/pmm-qan';
  rta = new RealTimeAnalyticsPage(this.page);
  rtaSelectionUrl = 'pmm-ui/rta/selection';
  rtaSessionsUrl = 'pmm-ui/rta/sessions';
  rtaUrlPattern = /\/rta\//;
  storedMetrics = new StoredMetricsPage(this.page);
  storedMetricsUrlPattern = /\/pmm-qan\//;
  tabNames = TabNames;
  builders = {};
  buttons = {
    copyButton: this.grafanaIframe().getByTestId('copy-link-button'),
    realTimeTab: this.page.getByTestId('navitem-realtime-queries'),
    startSessionButton: this.page.getByTestId('start-realtime-session'),
    storedMetricsTab: this.page.getByTestId('navitem-qan'),
  };
  elements = {
    documentationLink: this.page.getByRole('link', { name: 'Documentation' }),
    feedbackLink: this.page.getByRole('link', { name: 'Provide feedback' }),
    iframe: this.page.locator('//*[@id="grafana-iframe"]'),
    pageTitle: this.page.getByRole('heading', { name: 'Query Analytics' }),
    realTimePageTitle: this.page.getByRole('heading', { name: 'Real-time queries' }),
    rtaAvailability: this.page.getByText(
      'Available for MongoDB with PMM Client 3.7.0 or later, and MySQL and PostgreSQL with PMM Client 3.12.0 or later. More databases are coming.',
      { exact: true },
    ),
    spinner: this.grafanaIframe().locator('//*[@data-testid="Spinner"]'),
  };
  inputs = {};
  messages = {
    copySuccess: this.grafanaIframe().getByText('Successfully copied Query Analytics link to clipboard'),
    rtaSessionStarted: this.alertWithText('Real-Time Query Analysis started successfully'),
  };

  copyLink = async () => {
    await this.buttons.copyButton.click({ timeout: Timeouts.ONE_MINUTE });
    await this.messages.copySuccess.waitFor({ state: 'visible', timeout: Timeouts.TEN_SECONDS });

    return await this.page.evaluate(() => navigator.clipboard.readText());
  };

  noSpinner = async () => {
    await expect(this.elements.spinner.first()).toBeHidden({ timeout: Timeouts.THIRTY_SECONDS });
  };

  // A session name opens the live view of its own services; the view's picker adds the others.
  openSessionFromList = async (sessionName: string, otherServiceIds: string[] = []) => {
    await this.rta.builders.sessionLink(sessionName).click();
    await this.rta.elements.realTimeTable.waitFor();

    if (otherServiceIds.length > 0) {
      await this.rta.inputs.clusterService.click();
      await this.rta.selectServiceOptions(otherServiceIds);
    }
  };

  // Start session lands on the sessions list, for MySQL and MongoDB alike.
  startSessionFromSelection = async (serviceIds: string[]) => {
    await this.rta.selectServiceOptions(serviceIds);
    await this.buttons.startSessionButton.click();
  };

  switchTab = async (tabName: TabNames) => {
    const tab = this.getTab(tabName);
    const urlPattern = tabName === this.tabNames.realTime ? this.rtaUrlPattern : this.storedMetricsUrlPattern;

    await tab.click();
    await expect(this.page).toHaveURL(urlPattern);
    await this.noSpinner();
  };

  verifyTabIsSelected = async (tabName: TabNames) => {
    const tab = this.getTab(tabName);

    await expect(tab).toHaveAttribute('aria-current', 'page');
  };

  private getTab = (tabName: TabNames) =>
    tabName === this.tabNames.realTime ? this.buttons.realTimeTab : this.buttons.storedMetricsTab;
}

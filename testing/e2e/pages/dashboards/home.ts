import { GrafanaPanel } from '@interfaces/grafanaPanel';
import DashboardInterface from '@interfaces/dashboard';
import { Locator, Page } from '@playwright/test';
import BasePage from '@pages/base.page';

export default class HomeDashboard extends BasePage implements DashboardInterface {
  url = 'graph/d/pmm-home/home-dashboard';
  diskLatency = {
    panels: ['Top 20 Read Latency', 'Top 20 Write Latency'],
    // One series per node and device, "pmm-server sda", and none for LVM (dm-*) or software RAID (md*).
    series: /^\S+ (?!dm-|md)\S+$/,
  };
  noDataMetrics: string[] = [];
  builders = {};
  buttons = {};
  elements: Record<string, Locator>;
  inputs = {};
  messages = {};

  constructor(protected page: Page) {
    super(page);
    this.elements = {
      headerLocator: this.grafanaIframe().locator('//header//span[contains(text(),"Home")]'),
      homeDashboardLocator: this.grafanaIframe().locator('//*[contains(@class, "pmm-home-home-dashboard")]'),
      monitoredServicesCounts: this.grafanaIframe()
        .getByTestId('data-testid Panel header Monitored DB Services')
        .getByTestId('data-testid panel content')
        .locator('span'),
      monitoredServicesPanel: this.grafanaIframe().getByTestId(
        'data-testid Panel header Monitored DB Services',
      ),
    };
  }

  metrics = (): GrafanaPanel[] => [{ name: 'Monitored DB Services', type: 'stat' }];

  metricsWithData = () => this.metrics().filter((metric) => !this.noDataMetrics.includes(metric.name));
}

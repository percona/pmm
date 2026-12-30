import BasePage from '@pages/base.page';
import { tableDataRows } from '@helpers/tableLocators';

export default class OperationsFleetPage extends BasePage {
  readonly url = 'pmm-ui/operations';
  readonly clusterTypeLabels = { replicaset: 'Replica set', sharded: 'Sharded', standalone: 'Standalone' };
  readonly noReplicationLag =
    'Not applicable — only a secondary trails the primary, so a primary, a standalone, a router and a single-member set have no replication lag';
  readonly percentage = /^\d+\.\d%$/;
  readonly processLabels = { arbiter: 'Arbiter', mongod: 'mongod' };
  readonly replicationLag = /^\d+[dhms]( \d+[dhms])?$/;
  readonly statusLabels = { healthy: 'Healthy', up: 'Up' };
  builders = {
    clusterCell: (clusterName: string, type: string, text: string) =>
      this.page
        .getByRole('row')
        .filter({ has: this.page.getByRole('cell', { exact: true, name: `${clusterName} ${type}` }) })
        .getByRole('cell', { exact: true, name: text }),
    memberCell: (serviceName: string, text: RegExp | string) =>
      this.builders.memberRow(serviceName).getByRole('cell', { exact: true, name: text }),
    memberRow: (serviceName: string) =>
      this.page.getByRole('row').filter({
        has: this.page.getByRole('cell', { exact: true, name: serviceName }),
        hasNot: this.page.getByRole('table'),
      }),
    memberText: (serviceName: string, text: string) =>
      this.builders.memberRow(serviceName).getByText(text, { exact: true }),
    serviceDetail: (serviceName: string, label: string) =>
      this.builders
        .serviceDetails(serviceName)
        .locator('div', { has: this.page.locator(':scope > p', { hasText: new RegExp(`^${label}$`) }) })
        .locator(':scope > div'),
    serviceDetails: (serviceName: string) =>
      this.page.getByRole('dialog', { exact: true, name: serviceName }),
    serviceOpenFailedScan: (serviceName: string) =>
      this.builders
        .serviceDetails(serviceName)
        .getByRole('link', { exact: true, name: 'Open the scan that failed' }),
    serviceScanFailure: (serviceName: string, reason: string) =>
      this.builders
        .serviceDetails(serviceName)
        .getByTestId('scan-failure')
        .getByText(`Scans failing: ${reason}`, { exact: true }),
  };
  buttons = {
    closeServiceDetails: this.page.getByRole('button', { exact: true, name: 'Close service details' }),
    expandAll: this.page.getByRole('button', { exact: true, name: 'Expand all' }),
    failingFilter: this.page.getByRole('button', { name: /^\d+ failing a scan$/ }),
    refresh: this.page.getByRole('button', { exact: true, name: 'Refresh' }),
    servicesTab: this.page.getByRole('tab', { exact: true, name: 'Services' }),
    showSearch: this.page.getByRole('button', { exact: true, name: 'Show/Hide search' }),
  };
  elements = {
    clusterRows: this.page.locator(tableDataRows),
    developerPreview: this.page.getByTestId('om-developer-preview'),
    navItem: this.page.getByTestId('navitem-om'),
    switchedOff: this.page.getByTestId('om-switched-off'),
    title: this.page.getByRole('heading', { exact: true, level: 1, name: 'Fleet' }),
  };
  inputs = {
    servicesSearch: this.page.getByRole('textbox', { exact: true, name: 'Search service or node' }),
  };
  messages = {
    fleetUpdated: this.page.getByText('Fleet updated', { exact: true }),
  };
}

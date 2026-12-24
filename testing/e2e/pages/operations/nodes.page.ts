import BasePage from '@pages/base.page';
import { tableDataRows } from '@helpers/tableLocators';

export default class OperationsNodesPage extends BasePage {
  readonly url = 'pmm-ui/operations/nodes';
  readonly adminRoleRequired = 'Admin role required';
  readonly noDatabase = 'No database';
  builders = {
    expandButton: (nodeName: string) =>
      this.builders.nodeRow(nodeName).getByRole('button', { exact: true, name: 'Expand' }),
    failingFilter: (count: number) =>
      this.page.getByRole('button', { exact: true, name: `${count} failing` }),
    filter: (name: 'All' | 'Monitored' | 'Not monitored') =>
      this.page.getByRole('button', { exact: true, name }),
    installButton: (nodeName: string) =>
      this.builders.nodeRow(nodeName).getByRole('button', { exact: true, name: 'Install MongoDB' }),
    moreActionsButton: (nodeName: string) =>
      this.builders
        .nodeRow(nodeName)
        .getByRole('button', { exact: true, name: `More actions for ${nodeName}` }),
    nodeRow: (nodeName: string) =>
      this.page
        .locator(tableDataRows)
        .filter({ has: this.page.getByRole('cell', { exact: true, name: nodeName }) }),
    nodeText: (nodeName: string, text: RegExp | string) =>
      this.builders.nodeRow(nodeName).getByText(text, { exact: true }),
    removedMessage: (nodeName: string) =>
      this.page.getByText(
        `Removed ${nodeName} from Operations. If PMM still monitors it, it comes back on the next scan and is counted again.`,
        { exact: true },
      ),
    scanButton: (nodeName: string) =>
      this.builders.nodeRow(nodeName).getByRole('button', { exact: true, name: 'Scan' }),
    scanFailure: (reason: string) =>
      this.elements.scanFailure.getByText(this.scansFailing(reason), { exact: true }),
    selectRow: (nodeName: string) =>
      this.builders.nodeRow(nodeName).getByRole('checkbox', { exact: true, name: 'Toggle select row' }),
    serviceDetail: (serviceName: string, port: number) => this.page.getByText(`${serviceName}:${port}`),
    servicesHeading: (count: number) =>
      this.page.getByText(`Services PMM monitors (${count})`, { exact: true }),
  };
  buttons = {
    confirmRemoval: this.page.getByRole('dialog').getByRole('button', { exact: true, name: 'Remove entry' }),
    openFailedScan: this.page.getByRole('link', { exact: true, name: 'Open the scan that failed' }),
    removeDuplicateEntry: this.page.getByRole('menuitem', { exact: true, name: 'Remove duplicate entry' }),
    scanAll: this.page.getByRole('button', { name: /^(Scan all|Scanning…)$/ }),
    scanSelected: this.page.getByRole('button', { exact: true, name: 'Scan selected' }),
    showSearch: this.page.getByRole('button', { exact: true, name: 'Show/Hide search' }),
  };
  elements = {
    noServices: this.page.getByText('None. PMM has no registered MongoDB service on this node.', {
      exact: true,
    }),
    rows: this.page.locator(tableDataRows),
    scanError: this.page.getByTestId('scan-error'),
    scanFailure: this.page.getByTestId('scan-failure'),
    title: this.page.getByRole('heading', { exact: true, level: 1, name: 'Nodes' }),
  };
  inputs = {
    search: this.page.getByRole('textbox', { exact: true, name: 'Search name' }),
  };
  messages = {};

  readonly scansFailing = (reason: string) => `Scans failing: ${reason}`;

  removeEntry = async (nodeName: string) => {
    await this.builders.moreActionsButton(nodeName).click();
    await this.buttons.removeDuplicateEntry.click();
    await this.buttons.confirmRemoval.click();
  };

  selectNodes = async (nodeNames: string[]) => {
    for (const nodeName of nodeNames) await this.builders.selectRow(nodeName).check();
  };
}

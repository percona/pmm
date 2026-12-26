import BasePage from '@pages/base.page';
import { Locator } from '@playwright/test';
import { tableDataRows } from '@helpers/tableLocators';
import apiEndpoints from '@helpers/apiEndpoints';

export default class OperationsAutomationsPage extends BasePage {
  readonly url = 'pmm-ui/operations/automations';
  readonly adminRoleRequired = 'Admin role required';
  private readonly expandedRow = this.page
    .locator(tableDataRows)
    .filter({ has: this.page.getByRole('cell', { exact: true, name: 'Collapse' }) });
  readonly steps = {
    formReplicaSet: 'Forming the replica set and creating users',
    installPackages: 'Installing packages',
    removePackages: 'Removing packages',
  };
  builders = {
    abortButton: (replicaSetName: string) =>
      this.builders.installPanel(replicaSetName).getByRole('button', { exact: true, name: 'Abort' }),
    expandedScanCell: (text: string) =>
      this.elements.expandedScan.getByRole('cell', { exact: true, name: text }),
    expandedScanReach: (nodes: number) =>
      this.builders.expandedScanCell(`${nodes} in scope, ${nodes} reachable, ${nodes} answered`),
    expandedScanStatus: (status: 'Partial' | 'Success') => this.builders.expandedScanCell(status),
    failedStep: (replicaSetName: string, step: string, error: string) =>
      this.builders
        .installStep(replicaSetName, step, 'Failed')
        .and(this.builders.stepCell(replicaSetName, error)),
    installedSummary: (replicaSetName: string) =>
      this.builders.installPanel(replicaSetName).getByRole('heading', {
        exact: true,
        level: 3,
        name: `Replica set ${replicaSetName} is installed`,
      }),
    installPanel: (replicaSetName: string) =>
      this.page
        .getByRole('row')
        .filter({ has: this.page.getByRole('heading', { exact: true, level: 3, name: replicaSetName }) }),
    installProgress: (replicaSetName: string, step: string) =>
      this.builders.installPanel(replicaSetName).getByRole('status').filter({ hasText: step }),
    installReason: (replicaSetName: string, status: 'Failed' | 'Rolled back') =>
      this.builders.installStatus(replicaSetName, status).getByText(status, { exact: true }),
    installStatus: (replicaSetName: string, status: 'Failed' | 'Rolled back' | 'Running' | 'Succeeded') =>
      this.page
        .getByRole('row')
        .filter({ has: this.page.getByRole('cell', { exact: true, name: replicaSetName }) })
        .getByRole('cell', { exact: true, name: status }),
    installStep: (
      replicaSetName: string,
      step: string,
      state: 'Failed' | 'Pending' | 'Running' | 'Succeeded',
    ) => this.builders.stepCell(replicaSetName, `${step}: ${state}`),
    latestFullScanFailingNode: (nodeName: string) =>
      this.elements.latestFullScan.getByRole('link', { exact: true, name: nodeName }),
    scannedNode: (nodeName: string) =>
      this.elements.scanDetail
        .getByRole('row')
        .filter({ has: this.page.getByRole('cell', { exact: true, name: nodeName }) }),
    scannedNodeAnswered: (nodeName: string, answered: 'no' | 'yes') =>
      this.builders.scannedNode(nodeName).getByRole('cell', { exact: true, name: answered }),
    scannedNodeService: (nodeName: string, serviceName: string) =>
      this.builders
        .scannedNode(nodeName)
        .getByLabel('Answered this scan.', { exact: true })
        .filter({ hasText: serviceName }),
    scannedNodeUnansweredServices: (nodeName: string) =>
      this.builders.scannedNode(nodeName).getByText(/ \(no answer\)$/),
    stepCell: (replicaSetName: string, text: string) =>
      this.builders.installPanel(replicaSetName).getByRole('table').getByRole('cell', { name: text }),
    stepDetailsButton: (replicaSetName: string) =>
      this.builders
        .installPanel(replicaSetName)
        .getByRole('button', { exact: true, name: 'Show step details' }),
  };
  buttons = {
    confirmAbort: this.page
      .getByRole('dialog', { name: 'Abort this deployment?' })
      .getByRole('button', { exact: true, name: 'Abort' }),
    installMongoDb: this.page.getByRole('link', { exact: true, name: 'Install MongoDB' }),
    scanAllNodes: this.page.getByRole('button', { exact: true, name: 'Scan all nodes' }),
    scansTab: this.page.getByRole('tab', { exact: true, name: 'Scans' }),
  };
  elements = {
    expandedScan: this.expandedRow,
    expandedScanGroup: this.expandedRow.getByTestId('om-run-group-span'),
    // The history lists the newest scan first; a scheduled scan skipped while another ran is a row of its own.
    latestFullScan: this.page
      .locator(tableDataRows)
      .filter({
        has: this.page.getByRole('cell', { exact: true, name: 'Every node' }),
        hasNot: this.page.getByRole('cell', { exact: true, name: 'Skipped' }),
      })
      .filter({ hasNot: this.page.getByRole('cell', { exact: true, name: 'Running' }) })
      .first(),
    scanDetail: this.page.getByRole('table').filter({
      has: this.page.getByRole('columnheader', { exact: true, name: 'Agent name' }),
      hasNot: this.page.getByRole('table'),
    }),
    title: this.page.getByRole('heading', { exact: true, level: 1, name: 'Automations' }),
    tooltip: this.page.getByRole('tooltip'),
  };
  inputs = {};
  messages = {};

  readonly scanGroupSize = (scans: number) => new RegExp(`^${scans} scans over `);
  readonly scanUrl = (scanId: string) => `${this.url}?tab=scans&expand=${scanId}`;

  expandedScanGroupSize = async () =>
    (await this.elements.expandedScanGroup.count()) === 0
      ? 1
      : Number.parseInt((await this.elements.expandedScanGroup.textContent()) ?? '', 10);

  startScan = async (button: Locator) => {
    const [response] = await Promise.all([
      this.page.waitForResponse((scanResponse) =>
        scanResponse.url().endsWith(`${apiEndpoints.operations.scans}:trigger`),
      ),
      button.click(),
    ]);

    return {
      scanId: ((await response.json()) as { run_id?: string }).run_id ?? '',
      status: response.status(),
    };
  };
}

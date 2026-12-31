import BasePage from '@pages/base.page';
import pmmTest from '@fixtures/pmmTest';

export default class OperationsInstallPage extends BasePage {
  readonly url = 'pmm-ui/operations/nodes/install';
  readonly mixedOsRefusal = 'the selected nodes do not all run the same operating system';
  readonly passwordEntered = 'Entered';
  readonly readOnlyText = "You don't have permission to install MongoDB.";
  readonly reviewSettings = {
    administrator: 'Administrator',
    cluster: 'Cluster',
    password: 'Administrator password',
    replicaSet: 'Replica set',
  };
  readonly selectionBlockers = {
    nodeCount: (selected: number) =>
      `Select exactly one node for a single-member replica set, or three for a three-member one. ${selected} selected.`,
    oneNodeBlocked:
      '1 selected node cannot be installed onto. Fix each one on the node itself, or go back and change the selection.',
  };
  builders = {
    nodeReadiness: (nodeName: string, readiness: 'Not a target' | 'Ready') =>
      this.page
        .getByRole('row')
        .filter({ has: this.page.getByRole('cell', { exact: true, name: nodeName }) })
        .getByText(readiness, { exact: true }),
    reviewValue: (setting: string, value: string) =>
      this.page
        .getByRole('row')
        .filter({ has: this.page.getByRole('rowheader', { exact: true, name: setting }) })
        .getByRole('cell', { exact: true, name: value }),
    selectionBlocker: (blocker: string) => this.elements.cannotConfigure.getByText(blocker, { exact: true }),
    startErrorNode: (nodeName: string) =>
      this.elements.startError.getByRole('link', { exact: true, name: nodeName }),
    title: (nodeName: string) =>
      this.page.getByRole('heading', { exact: true, level: 1, name: `Install MongoDB on ${nodeName}` }),
  };
  buttons = {
    back: this.page.getByRole('button', { exact: true, name: 'Back' }),
    backToNodes: this.page.getByRole('button', { exact: true, name: 'Back to Nodes' }),
    cancel: this.page.getByRole('button', { exact: true, name: 'Cancel' }),
    configure: this.page.getByRole('button', { exact: true, name: 'Configure' }),
    enterPassword: this.page.getByRole('option', { exact: true, name: 'Enter one' }),
    install: this.page.getByRole('button', { exact: true, name: 'Install MongoDB' }),
    passwordSaved: this.page.getByRole('button', { exact: true, name: 'I have saved it' }),
    review: this.page.getByRole('button', { exact: true, name: 'Review' }),
  };
  elements = {
    cannotConfigure: this.page.getByRole('alert').filter({ hasText: 'Cannot configure yet' }),
    diskSpaceWarning: this.page
      .getByRole('alert')
      .filter({ hasText: /needs at least \d+ GiB free at the data path/ }),
    noNodesSelected: this.page
      .getByRole('alert')
      .filter({ hasText: 'No nodes selected. Pick the nodes to install on from the Nodes page.' }),
    readOnlyNotice: this.page.getByTestId('read-only-notice'),
    startError: this.page.getByRole('alert').filter({ hasText: 'Could not start the install:' }),
  };
  inputs = {
    adminPassword: this.page.getByLabel(/^Password/),
    adminPasswordConfirmation: this.page.getByLabel(/^Confirm password/),
    adminUsername: this.page.getByRole('textbox', { exact: true, name: 'Administrator username' }),
    passwordMode: this.page.getByRole('combobox', { name: /^Administrator password/ }),
    replicaSetName: this.page.getByRole('textbox', { exact: true, name: 'Replica set name' }),
  };
  messages = {};

  readonly selectionUrl = (...nodeIds: string[]) => `${this.url}?nodes=${nodeIds.join(',')}`;

  install = async (replicaSetName: string) =>
    await pmmTest.step(`Install the replica set ${replicaSetName}`, async () => {
      await this.startInstall(replicaSetName);
      await this.buttons.passwordSaved.click();
    });

  open = async (...nodeIds: string[]) =>
    await pmmTest.step('Open the install wizard on its Configure step', async () => {
      await this.page.goto(this.selectionUrl(...nodeIds));
      await this.buttons.configure.click();
    });

  startInstall = async (replicaSetName: string) => {
    await this.inputs.replicaSetName.fill(replicaSetName);
    await this.buttons.review.click();
    await this.buttons.install.click();
  };
}

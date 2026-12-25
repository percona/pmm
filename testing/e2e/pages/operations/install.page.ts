import BasePage from '@pages/base.page';
import pmmTest from '@fixtures/pmmTest';

const escapeRegExp = (text: string) => text.replaceAll(/[$()*+.?[\\\]^{|}]/g, String.raw`\$&`);

export default class OperationsInstallPage extends BasePage {
  readonly url = 'pmm-ui/operations/nodes/install';
  readonly passwordEntered = 'Entered';
  readonly readOnlyText = "You don't have permission to install MongoDB.";
  readonly reviewSettings = {
    administrator: 'Administrator',
    cluster: 'Cluster',
    password: 'Administrator password',
    replicaSet: 'Replica set',
  };
  readonly selectionBlockers = {
    mixedDistributions: /^The selected nodes run different Linux distributions/,
    nodeCount: (selected: number) =>
      `Select exactly one node for a single-member replica set, or three for a three-member one. ${selected} selected.`,
    oneNodeBlocked:
      '1 selected node cannot be installed onto. Fix each one on the node itself, or go back and change the selection.',
  };
  builders = {
    nodeReadiness: (nodeName: string, readiness: 'Not a target' | 'Ready' | RegExp) =>
      this.page
        .getByRole('row')
        .filter({ has: this.page.getByRole('cell', { exact: true, name: nodeName }) })
        .getByText(readiness, { exact: true }),
    reviewValue: (setting: string, value: string) =>
      this.page
        .getByRole('row')
        .filter({ has: this.page.getByRole('rowheader', { exact: true, name: setting }) })
        .getByRole('cell', { exact: true, name: value }),
    selectionBlocker: (blocker: RegExp | string) =>
      this.elements.cannotConfigure.getByText(blocker, { exact: true }),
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
    diskSpaceBlocker: this.page.getByRole('listitem').filter({ hasText: /^Free space at the data path on / }),
    diskSpaceWarning: this.page
      .getByRole('alert')
      .filter({ hasText: /needs at least \d+ GiB free at the data path/ }),
    noNodesSelected: this.page
      .getByRole('alert')
      .filter({ hasText: 'No nodes selected. Pick the nodes to install on from the Nodes page.' }),
    passwordDialog: this.page.getByRole('dialog', { name: 'Save the administrator password' }),
    readOnlyNotice: this.page.getByTestId('read-only-notice'),
  };
  inputs = {
    adminPassword: this.page.getByLabel(/^Password/),
    adminPasswordConfirmation: this.page.getByLabel(/^Confirm password/),
    adminUsername: this.page.getByRole('textbox', { exact: true, name: 'Administrator username' }),
    cluster: this.page.getByRole('combobox', { exact: true, name: 'Cluster' }),
    dataPath: this.page.getByRole('textbox', { exact: true, name: 'Data path' }),
    environment: this.page.getByRole('combobox', { exact: true, name: 'Environment' }),
    generatedPassword: this.elements.passwordDialog.getByLabel('Password', { exact: true }),
    generatedUsername: this.elements.passwordDialog.getByRole('textbox', { exact: true, name: 'Username' }),
    passwordMode: this.page.getByRole('combobox', { name: /^Administrator password/ }),
    port: this.page.getByRole('spinbutton', { exact: true, name: 'Port' }),
    replicaSetName: this.page.getByRole('textbox', { exact: true, name: 'Replica set name' }),
  };
  messages = {};

  readonly nameInUse = (replicaSetName: string, serviceNames: string[]) => {
    const serviceName = `(${serviceNames.map((name) => escapeRegExp(name)).join('|')})`;

    return new RegExp(
      `^Replica set name ${escapeRegExp(replicaSetName)} is already used in this environment and cluster by the MongoDB service\\(s\\) ${serviceName}(, ${serviceName}){${serviceNames.length - 1}}\\. Choose another name\\.$`,
    );
  };

  readonly nodeInMessage = (nodeName: string) => new RegExp(`(on |, )${escapeRegExp(nodeName)}[,;) ]`);
  readonly selectionUrl = (...nodeIds: string[]) => `${this.url}?nodes=${nodeIds.join(',')}`;

  install = async (replicaSetName: string, port?: number) =>
    await pmmTest.step(`Install the replica set ${replicaSetName}`, async () => {
      await this.inputs.replicaSetName.fill(replicaSetName);

      if (port) await this.inputs.port.fill(String(port));

      await this.buttons.review.click();
      await this.buttons.install.click();

      const administrator = {
        password: await this.inputs.generatedPassword.inputValue(),
        username: await this.inputs.generatedUsername.inputValue(),
      };

      await this.buttons.passwordSaved.click();

      return administrator;
    });

  open = async (...nodeIds: string[]) =>
    await pmmTest.step('Open the install wizard on its Configure step', async () => {
      await this.page.goto(this.selectionUrl(...nodeIds));
      await this.buttons.configure.click();
    });
}

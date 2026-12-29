import BasePage from '@pages/base.page';

export default class OperationsSettingsPage extends BasePage {
  readonly url = 'pmm-ui/operations/settings';
  readonly scansKept = {
    help: 'How many scan rows to keep before the oldest are removed.',
    label: 'Scans kept',
    unit: 'rows',
  };
  readonly fieldsByTab = {
    Advanced: [
      'Scan job timeout (seconds)',
      'Job poll interval (seconds)',
      'Concurrent scans (jobs at once)',
      `${this.scansKept.label} (${this.scansKept.unit})`,
      'Consider a scan stuck after (seconds)',
    ],
    General: ['Automatic node scans', 'Scan every', 'Period', 'Connect to MongoDB'],
    Scanning: ['Repository check URL', 'Repository timeout (seconds)', 'MongoDB connect timeout (seconds)'],
  };
  readonly readOnlyText = "You don't have permission to change the configuration.";
  // The innermost block holding both the field and its help: the other settings have the same badge and button.
  private readonly scansKeptRow = this.page
    .locator('div')
    .filter({
      has: this.page.getByLabel(`${this.scansKept.label} (${this.scansKept.unit})`, { exact: true }),
      hasText: this.scansKept.help,
    })
    .last();
  builders = {
    defaultValue: (value: string) => this.page.getByText(`Default: ${value}`, { exact: true }),
    field: (label: string) => this.page.getByLabel(label, { exact: true }),
    resetMessage: (label: string) => this.page.getByText(`${label} reset to its default`, { exact: true }),
    tab: (name: keyof OperationsSettingsPage['fieldsByTab']) =>
      this.page.getByRole('tab', { exact: true, name }),
  };
  buttons = {
    resetScansKept: this.scansKeptRow.getByRole('button', {
      name: 'Put this back to the value the deployment configured.',
    }),
    save: this.page.getByRole('button', { exact: true, name: 'Save' }),
  };
  elements = {
    readOnlyNotice: this.page.getByTestId('om-config-read-only'),
    scansKeptOverridden: this.scansKeptRow.getByText('overridden', { exact: true }),
    title: this.page.getByRole('heading', { exact: true, level: 1, name: 'Settings' }),
  };
  inputs = {};
  messages = {
    notSaved: this.page.getByRole('alert').filter({ hasText: 'Could not save' }),
    saved: this.page.getByText('Saved', { exact: true }),
  };
}

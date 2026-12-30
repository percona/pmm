import BasePage from '@pages/base.page';

export default class OperationsSettingsPage extends BasePage {
  readonly url = 'pmm-ui/operations/settings';
  readonly credentialFreeScanHelp =
    "Read each mongod's replica set state and running version without credentials. A MongoDB 8.1 or later server that requires a login doesn't report its running version. Turn off to collect only OS, process and installed version details.";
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
  readonly rangesByTab: Record<keyof OperationsSettingsPage['fieldsByTab'], Record<string, string>> = {
    Advanced: {
      [`${this.scansKept.label} (${this.scansKept.unit})`]: 'A whole number from 10 to 1000.',
      'Concurrent scans (jobs at once)': 'A whole number from 1 to 8.',
      'Consider a scan stuck after (seconds)': 'A whole number greater than zero, at most 86400.',
      'Job poll interval (seconds)': 'A whole number from 1 to 30.',
      'Scan job timeout (seconds)': 'A whole number from 60 to 300.',
    },
    General: { 'Scan every': 'A whole number greater than zero.' },
    Scanning: {
      'MongoDB connect timeout (seconds)': 'A whole number from 1 to 30.',
      'Repository timeout (seconds)': 'A whole number from 2 to 30.',
    },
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
    help: (text: string) => this.page.getByText(text, { exact: true }),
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
    saved: this.page.getByText('Saved', { exact: true }),
  };
}

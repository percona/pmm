import BasePage from '@pages/base.page';

export default class OperationsSettingsPage extends BasePage {
  readonly url = 'pmm-ui/operations/settings';
  readonly scansKept = { label: 'Scans kept', unit: 'rows' };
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
  builders = {
    defaultValue: (value: string) => this.page.getByText(`Default: ${value}`, { exact: true }),
    field: (label: string) => this.page.getByLabel(label, { exact: true }),
    resetMessage: (label: string) => this.page.getByText(`${label} reset to its default`, { exact: true }),
    tab: (name: keyof OperationsSettingsPage['fieldsByTab']) =>
      this.page.getByRole('tab', { exact: true, name }),
  };
  buttons = {
    reset: this.page.getByRole('button', { name: 'Put this back to the value the deployment configured.' }),
    save: this.page.getByRole('button', { exact: true, name: 'Save' }),
  };
  elements = {
    overridden: this.page.getByText('overridden', { exact: true }),
    readOnlyNotice: this.page.getByTestId('om-config-read-only'),
    title: this.page.getByRole('heading', { exact: true, level: 1, name: 'Settings' }),
  };
  inputs = {};
  messages = {
    notSaved: this.page.getByRole('alert').filter({ hasText: 'Could not save' }),
    saved: this.page.getByText('Saved', { exact: true }),
  };
}

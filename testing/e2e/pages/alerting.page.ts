import { Timeouts } from '@helpers/timeouts';
import BasePage from '@pages/base.page';
import { expect, Locator } from '@playwright/test';

type EvalResults = Record<
  string,
  { error?: string; frames?: { data?: { values?: unknown[][] } }[]; status: number }
>;

export default class AlertingPage extends BasePage {
  url = 'pmm-ui/alerting/status';
  urls = {
    alertGroups: 'graph/alerting/groups',
    alertRules: 'graph/alerting/list',
    alertSettings: 'graph/alerting/admin',
    contactPoints: 'graph/alerting/notifications',
    newAlertRule: 'graph/alerting/new/alerting',
    notificationPolicies: 'graph/alerting/routes',
    silences: '/graph/alerting/silences',
  };
  builders = {
    alertMessage: (text: string) =>
      this.grafanaIframe()
        .getByRole('status')
        .or(this.grafanaIframe().getByRole('alert'))
        .filter({ hasText: text }),
    alertRow: (alertName: string) => this.page.getByRole('row').filter({ hasText: alertName }),
    columnHeader: (header: string) => this.page.getByRole('columnheader', { name: header }),
    dataSource: (name: string) => this.elements.dataSourcePicker.getByPlaceholder(name, { exact: true }),
    evaluationIntervalOption: (interval: string) =>
      this.grafanaIframe().getByRole('option', { exact: true, name: interval }),
    rowActions: (alertName: string) =>
      this.builders.alertRow(alertName).getByRole('button', { name: 'Row Actions' }),
    ruleFilter: (filter: string) => this.grafanaIframe().getByRole('radio', { exact: true, name: filter }),
    ruleGroupHeader: (group: string) =>
      this.grafanaIframe().getByTestId('rule-group-header').filter({ hasText: group }),
    ruleGroupToggle: (folder: string) =>
      this.builders.ruleGroupHeader(folder).getByTestId('data-testid group-collapse-toggle'),
    ruleListHeader: (header: string) =>
      this.grafanaIframe().getByTestId('header').filter({ hasText: header }),
    ruleMoreMenu: (ruleName: string) =>
      this.grafanaIframe()
        .getByTestId('row')
        .filter({ hasText: ruleName })
        .getByRole('button', { exact: true, name: 'More' }),
    ruleState: (state: string) => this.grafanaIframe().getByTestId('row').getByText(state),
    severityBadge: (alertName: string, band: string) =>
      this.builders.severityCell(alertName).getByTestId(`alert-severity-${band.toLowerCase()}`),
    severityCell: (alertName: string) => this.builders.alertRow(alertName).getByRole('cell').nth(5),
    stateCell: (alertName: string) =>
      this.builders.alertRow(alertName).getByRole('cell').nth(1).locator('[class*="filled"]'),
    stateOption: (state: string) => this.page.getByRole('option', { exact: true, name: state }),
  };
  buttons = {
    cancelModal: this.grafanaIframe().getByRole('dialog').getByRole('button', { name: 'Cancel' }),
    confirmModal: this.grafanaIframe().getByTestId('data-testid Confirm Modal Danger Button'),
    deleteRule: this.grafanaIframe().getByRole('menuitem', { name: 'Delete' }),
    editAlertRule: this.page.getByRole('menuitem', { name: 'Edit alert rule' }),
    editRule: this.grafanaIframe().getByRole('link', { exact: true, name: 'Edit' }),
    expandRow: this.grafanaIframe().getByRole('button', { name: 'Expand row' }),
    newAlertRule: this.grafanaIframe().getByRole('link', { exact: true, name: 'New alert rule' }),
    newAlertRuleFromTemplate: this.grafanaIframe().getByRole('link', {
      exact: true,
      name: 'New alert rule from template',
    }),
    newChildPolicy: this.grafanaIframe().getByRole('button', { name: 'New child policy' }),
    newContactPoint: this.grafanaIframe().getByRole('link', { name: 'add contact point' }),
    newSilence: this.grafanaIframe().getByRole('link', { name: /^(add|create) silence$/i }),
    preview: this.grafanaIframe().getByRole('button', { exact: true, name: 'Preview' }),
    runQueries: this.grafanaIframe().getByRole('button', { exact: true, name: 'Run queries' }),
    save: this.grafanaIframe().getByRole('button', { exact: true, name: 'Save' }),
    saveRule: this.grafanaIframe().getByTestId('save-rule'),
    saveSilence: this.grafanaIframe().getByRole('button', { name: 'Save silence' }),
    settingsLink: this.page.getByTestId('settings-link'),
    silence: this.page.getByRole('menuitem', { exact: true, name: 'Silence' }),
    viewAlertRule: this.page.getByRole('menuitem', { name: 'View alert rule' }),
    viewConfiguration: this.grafanaIframe().getByRole('button', { name: 'View configuration' }),
  };
  elements = {
    alertingDisabled: this.page.getByTestId('empty-block-card'),
    dataSourcePicker: this.grafanaIframe().getByTestId('data-testid Data source picker select container'),
    dialog: this.grafanaIframe().getByRole('dialog'),
    groupByContainer: this.grafanaIframe().getByTestId('group-by-container'),
    labelSearch: this.grafanaIframe().getByTestId('search-query-input'),
    noAlerts: this.page.getByRole('heading', { name: 'Nothing to show here yet' }),
    pageContent: this.grafanaIframe().getByRole('main'),
    queryNoData: this.grafanaIframe().getByText('No data', { exact: true }),
    ruleDetails: this.grafanaIframe().getByTestId('data-testid expanded-content'),
    ruleGroupHeaders: this.grafanaIframe().getByTestId('rule-group-header'),
    ruleName: this.grafanaIframe().locator('[data-column="Name"]'),
  };
  inputs = {
    name: this.grafanaIframe().getByTestId('data-testid alert-rule name-field'),
    pendingPeriod: this.grafanaIframe().getByRole('textbox', { name: 'Pending period' }),
    ruleExpression: this.grafanaIframe().getByPlaceholder('Math operations on one or more queries'),
    stateSelect: this.page.getByRole('combobox', { name: 'State' }),
  };
  messages = {
    popUp: this.grafanaIframe()
      .getByRole('status')
      .or(this.grafanaIframe().getByRole('alert'))
      .and(this.grafanaIframe().locator(':not([aria-label="Loading"])')),
  };

  deleteRule = async (folder: string, ruleName: string) => {
    await this.page.goto(this.urls.alertRules);
    await this.builders.ruleGroupToggle(folder).click({ timeout: Timeouts.ONE_MINUTE });
    await this.buttons.expandRow.first().click({ timeout: Timeouts.ONE_MINUTE });
    await this.builders.ruleMoreMenu(ruleName).click({ timeout: Timeouts.THIRTY_SECONDS });
    await this.buttons.deleteRule.click();
    await this.buttons.confirmModal.click();
    await expect(this.messages.popUp).toContainText('Rule successfully deleted', {
      timeout: Timeouts.THIRTY_SECONDS,
    });
  };

  evaluate = async (button: Locator): Promise<EvalResults> => {
    const response = this.page.waitForResponse((r) => r.url().includes('/api/v1/eval'));

    await button.click();

    return ((await (await response).json()) as { results: EvalResults }).results;
  };

  filterByState = async (state: string) => {
    await this.inputs.stateSelect.click({ timeout: Timeouts.THIRTY_SECONDS });
    await this.builders.stateOption(state).click();
  };

  openNewRuleWithQuery = async (datasourceUid: string, expr: string) => {
    const defaults = {
      condition: 'A',
      queries: [
        {
          datasourceUid,
          model: { editorMode: 'code', expr, instant: true, range: false, refId: 'A' },
          refId: 'A',
          relativeTimeRange: { from: 600, to: 0 },
        },
      ],
      type: 'grafana',
    };

    await this.page.goto(
      `${this.urls.newAlertRule}?defaults=${encodeURIComponent(JSON.stringify(defaults))}`,
    );
    await expect(this.buttons.runQueries).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
  };

  openRuleEditor = async (uid: string) => {
    await this.page.goto(`graph/alerting/${uid}/edit`);
    await expect(this.buttons.preview).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
  };

  openRuleGroupEditor = async (folderUid: string, group: string) => {
    await this.page.goto(
      `graph/alerting/grafana/namespaces/${folderUid}/groups/${encodeURIComponent(group)}/edit`,
    );
    await expect(this.buttons.save).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
  };

  previewRule = async (): Promise<EvalResults> => this.evaluate(this.buttons.preview);

  runQueries = async (): Promise<number> => {
    const results = await this.evaluate(this.buttons.runQueries);

    return Object.values(results)
      .flatMap((result) => result.frames ?? [])
      .filter((frame) => (frame.data?.values?.[0]?.length ?? 0) > 0).length;
  };

  silenceAlert = async (alertName: string) => {
    await this.builders.rowActions(alertName).click();
    await this.buttons.silence.click();
    await this.buttons.saveSilence.click();
  };
}

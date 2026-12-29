import { Timeouts } from '@helpers/timeouts';
import pmmTest from '@fixtures/pmmTest';
import BasePage from '@pages/base.page';
import { AlertSeverity } from '@interfaces/alerting';
import { expect, Locator } from '@playwright/test';

type EvalResults = Record<
  string,
  { error?: string; frames?: { data?: { values?: unknown[][] } }[]; status: number }
>;

export default class AlertingPage extends BasePage {
  url = 'pmm-ui/alerting/status';
  urls = {
    alertGroups: 'graph/alerting/groups',
    alertRuleFromTemplate: 'graph/alerting/new-from-template',
    alertRules: 'graph/alerting/list',
    alertSettings: 'graph/alerting/admin',
    contactPoints: 'graph/alerting/notifications',
    newAlertRule: 'graph/alerting/new/alerting',
    notificationPolicies: 'graph/alerting/routes',
    silences: '/graph/alerting/silences',
    templates: 'graph/alerting/alert-rule-templates',
  };
  builders = {
    alertMessage: (text: string) =>
      this.grafanaIframe()
        .getByRole('status')
        .or(this.grafanaIframe().getByRole('alert'))
        .filter({ hasText: text }),
    alertRow: (alertName: string) => this.page.getByRole('row').filter({ hasText: alertName }),
    columnHeader: (header: string) => this.page.getByRole('columnheader', { name: header }),
    createRuleFromTemplate: (templateName: string) =>
      this.builders.templateRow(templateName).getByTestId('create-from-template-button'),
    dataSource: (name: string) => this.elements.dataSourcePicker.getByPlaceholder(name, { exact: true }),
    deleteTemplate: (templateName: string) =>
      this.builders.templateRow(templateName).getByTestId('delete-template-button'),
    dynamicBadge: (templateName: string) =>
      this.builders.templateRow(templateName).getByText('Dynamic', { exact: true }),
    editTemplate: (templateName: string) =>
      this.builders.templateRow(templateName).getByTestId('edit-template-button'),
    evaluationIntervalOption: (interval: string) =>
      this.grafanaIframe().getByRole('option', { exact: true, name: interval }),
    filterLabel: (index: number) => this.elements.filterRows.nth(index).getByPlaceholder('Label'),
    filterOperator: (index: number) => this.elements.filterRows.nth(index).getByRole('combobox'),
    filterRegex: (index: number) => this.elements.filterRows.nth(index).getByPlaceholder('Regex'),
    folderOption: (folder: string) =>
      this.grafanaIframe().getByTestId('folder-picker').getByRole('treeitem', { exact: true, name: folder }),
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
    selectOption: (option: string) =>
      this.grafanaIframe()
        .getByTestId('data-testid Select option')
        .filter({ has: this.page.getByText(option, { exact: true }) }),
    severityBadge: (alertName: string, band: string) =>
      this.builders.severityCell(alertName).getByTestId(`alert-severity-${band.toLowerCase()}`),
    severityCell: (alertName: string) => this.builders.alertRow(alertName).getByRole('cell').nth(5),
    stateCell: (alertName: string) =>
      this.builders.alertRow(alertName).getByRole('cell').nth(1).locator('[class*="filled"]'),
    stateOption: (state: string) => this.page.getByRole('option', { exact: true, name: state }),
    templateColumnHeader: (header: string) =>
      this.grafanaIframe().getByRole('columnheader', { exact: true, name: header }),
    templateExpression: (refId: string) => this.grafanaIframe().getByTestId(`template-expression-${refId}`),
    templateQuery: (refId: string) => this.grafanaIframe().getByTestId(`template-query-${refId}`),
    templateQueryDatasource: (refId: string) =>
      this.grafanaIframe().getByTestId(`template-query-${refId}-datasource`),
    templateRow: (templateName: string) =>
      this.grafanaIframe()
        .getByRole('row')
        .filter({ has: this.page.getByText(templateName, { exact: true }) }),
    templateRowsBySource: (source: string) =>
      this.grafanaIframe()
        .getByRole('row')
        .filter({ has: this.page.getByTitle(source, { exact: true }) }),
    viewTemplate: (templateName: string) =>
      this.builders.templateRow(templateName).getByRole('button', { name: 'View' }),
  };
  buttons = {
    addFilter: this.grafanaIframe().getByTestId('add-filter-button'),
    addTemplate: this.grafanaIframe().getByTestId('alert-rule-template-add-modal-button'),
    cancelModal: this.grafanaIframe().getByRole('dialog').getByRole('button', { name: 'Cancel' }),
    cancelTemplate: this.grafanaIframe().getByTestId('alert-rule-template-cancel-button'),
    // The dialog's header X is also named Close, so match the footer button by its text.
    closeDialog: this.grafanaIframe()
      .getByRole('dialog')
      .getByRole('button', { name: 'Close' })
      .filter({ hasText: 'Close' }),
    closeModal: this.grafanaIframe().getByTestId('modal-close-button'),
    confirmDelete: this.grafanaIframe().getByTestId('confirm-delete-modal-button'),
    confirmModal: this.grafanaIframe().getByTestId('data-testid Confirm Modal Danger Button'),
    copyToClipboard: this.grafanaIframe()
      .getByRole('dialog')
      .getByRole('button', { name: 'Copy to clipboard' }),
    createEvaluationGroup: this.grafanaIframe().getByTestId(
      'data-testid alert-rule new-evaluation-group-create-button',
    ),
    deleteRule: this.grafanaIframe().getByRole('menuitem', { name: 'Delete' }),
    editAlertRule: this.page.getByRole('menuitem', { name: 'Edit alert rule' }),
    editRule: this.grafanaIframe().getByRole('link', { exact: true, name: 'Edit' }),
    expandRow: this.grafanaIframe().getByRole('button', { name: 'Expand row' }),
    lastPage: this.grafanaIframe().getByTestId('last-page-button'),
    newAlertRule: this.grafanaIframe().getByRole('link', { exact: true, name: 'New alert rule' }),
    newAlertRuleFromTemplate: this.grafanaIframe().getByRole('link', {
      exact: true,
      name: 'New alert rule from template',
    }),
    newChildPolicy: this.grafanaIframe().getByRole('button', { name: 'New child policy' }),
    newContactPoint: this.grafanaIframe().getByRole('link', { name: 'add contact point' }),
    newEvaluationGroup: this.grafanaIframe().getByTestId(
      'data-testid alert-rule new-evaluation-group-button',
    ),
    newSilence: this.grafanaIframe().getByRole('link', { name: /^(add|create) silence$/i }),
    nextPage: this.grafanaIframe().getByTestId('next-page-button'),
    preview: this.grafanaIframe().getByRole('button', { exact: true, name: 'Preview' }),
    runQueries: this.grafanaIframe().getByRole('button', { exact: true, name: 'Run queries' }),
    save: this.grafanaIframe().getByRole('button', { exact: true, name: 'Save' }),
    saveRule: this.grafanaIframe().getByTestId('save-rule'),
    saveRuleAndExit: this.grafanaIframe().getByRole('button', { exact: true, name: 'Save rule and exit' }),
    saveSilence: this.grafanaIframe().getByRole('button', { name: 'Save silence' }),
    saveTemplate: this.grafanaIframe().getByTestId('alert-rule-template-edit-button'),
    selectFolder: this.grafanaIframe().getByRole('button', { name: 'Select folder' }),
    settingsLink: this.page.getByTestId('settings-link'),
    silence: this.page.getByRole('menuitem', { exact: true, name: 'Silence' }),
    submitTemplate: this.grafanaIframe().getByTestId('alert-rule-template-add-button'),
    uploadFile: this.grafanaIframe().getByTestId('alert-rule-template-upload-button'),
    viewAlertRule: this.page.getByRole('menuitem', { name: 'View alert rule' }),
    viewConfiguration: this.grafanaIframe().getByRole('button', { name: 'View configuration' }),
  };
  elements = {
    activePage: this.grafanaIframe().getByTestId('page-button-active'),
    advancedToggle: this.grafanaIframe()
      .getByTestId('alert-rule-advanced-section')
      .getByTestId('collapse-clickable'),
    alertingDisabled: this.page.getByTestId('empty-block-card'),
    dataSourcePicker: this.grafanaIframe().getByTestId('data-testid Data source picker select container'),
    deleteModalMessage: this.grafanaIframe().getByTestId('modal-content').getByRole('heading', { level: 4 }),
    dialog: this.grafanaIframe().getByRole('dialog'),
    dynamicBadges: this.grafanaIframe().getByTestId('table-tbody').getByText('Dynamic', { exact: true }),
    filterRows: this.grafanaIframe().getByTestId('filter-fields-row'),
    groupByContainer: this.grafanaIframe().getByTestId('group-by-container'),
    itemsInterval: this.grafanaIframe().getByTestId('pagination-items-inverval'),
    labelSearch: this.grafanaIframe().getByTestId('search-query-input'),
    modalHeader: this.grafanaIframe().getByTestId('modal-header'),
    modalWarning: this.grafanaIframe().getByTestId('alert-rule-name-warning'),
    noAlerts: this.page.getByRole('heading', { name: 'Nothing to show here yet' }),
    pageContent: this.grafanaIframe().getByRole('main'),
    queryNoData: this.grafanaIframe().getByText('No data', { exact: true }),
    ruleDetails: this.grafanaIframe().getByTestId('data-testid expanded-content'),
    ruleGroupHeaders: this.grafanaIframe().getByTestId('rule-group-header'),
    ruleName: this.grafanaIframe().locator('[data-column="Name"]'),
    templateCondition: this.grafanaIframe().getByTestId('template-condition'),
    templateConditionValue: this.grafanaIframe().getByTestId('template-condition').locator('pre'),
    templateNames: this.grafanaIframe().locator('//tr/td[1]'),
    templatesLoader: this.grafanaIframe().getByTestId('template-select-input').getByText('Choose'),
    templatesTable: this.grafanaIframe().getByTestId('table-tbody'),
    templateText: this.grafanaIframe().getByRole('dialog').getByRole('textbox'),
    unauthorized: this.grafanaIframe().getByTestId('unauthorized'),
  };
  inputs = {
    duration: this.grafanaIframe().getByRole('textbox', { name: 'Duration' }),
    evaluationGroupName: this.grafanaIframe().getByTestId('data-testid alert-rule new-evaluation-group-name'),
    name: this.grafanaIframe().getByTestId('data-testid alert-rule name-field'),
    pendingPeriod: this.grafanaIframe().getByRole('textbox', { name: 'Pending period' }),
    rowsPerPage: this.grafanaIframe().getByTestId('pagination-size-select'),
    ruleExpression: this.grafanaIframe().getByPlaceholder('Math operations on one or more queries'),
    ruleName: this.grafanaIframe().getByRole('textbox', { name: 'Name' }),
    severity: this.grafanaIframe().getByTestId('severity-select-input'),
    stateSelect: this.page.getByRole('combobox', { name: 'State' }),
    template: this.grafanaIframe().getByTestId('yaml-textarea-input'),
    templateFile: this.grafanaIframe().getByTestId('modal-content').locator('input[type="file"]'),
    templateSelect: this.grafanaIframe().getByTestId('template-select-input'),
    threshold: this.grafanaIframe().locator('input[name="threshold"]'),
  };
  messages = {
    popUp: this.grafanaIframe()
      .getByRole('status')
      .or(this.grafanaIframe().getByRole('alert'))
      .and(this.grafanaIframe().locator(':not([aria-label="Loading"])')),
    qanFiltersHint: this.grafanaIframe().getByText(
      "For Query Analytics (ClickHouse) templates, filters apply to the columns the query returns, e.g. service_name, node_name, region, environment. A label the query doesn't return counts as empty, as for metrics. Custom labels aren't available.",
    ),
  };

  addDynamicTemplate = async (yaml: string, templateName: string) => {
    await this.createTemplate(yaml);
    await expect(this.messages.popUp).toContainText('Alert rule template successfully added');
    await expect(this.builders.dynamicBadge(templateName)).toBeVisible();
  };

  addFilter = async (label: string, operator: 'MATCH' | 'MISMATCH', regexp: string) => {
    const index = await this.elements.filterRows.count();

    await this.buttons.addFilter.click();
    await this.builders.filterLabel(index).fill(label);
    // The select's placeholder overlays its input and intercepts clicks, so open it from the keyboard.
    await this.builders.filterOperator(index).focus();
    await this.builders.filterOperator(index).press('ArrowDown');
    await this.builders.selectOption(operator).click();
    await this.builders.filterRegex(index).fill(regexp);
  };

  attachTemplateFile = async (path: string) => {
    await this.buttons.addTemplate.click();
    await this.inputs.templateFile.setInputFiles(path);
  };

  chooseOption = async (select: Locator, option: string) => {
    await select.click();
    await this.builders.selectOption(option).click();
  };

  completeRuleFromTemplate = async (severity: keyof typeof AlertSeverity) => {
    await this.chooseOption(this.inputs.severity, severity);
    await this.buttons.selectFolder.click();
    await this.builders.folderOption('Experimental').click();
    await this.buttons.newEvaluationGroup.click();
    await this.inputs.evaluationGroupName.fill('1m');
    await this.buttons.createEvaluationGroup.click();
  };

  createTemplate = async (yaml: string) => {
    await this.buttons.addTemplate.click();
    await this.inputs.template.fill(yaml);
    await this.buttons.submitTemplate.click();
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

  deleteTemplate = async (summary: string) => {
    await this.builders.deleteTemplate(summary).click();
    await expect(this.elements.modalHeader).toContainText('Delete Alert Rule Template', {
      timeout: Timeouts.THIRTY_SECONDS,
    });
    await expect(this.elements.deleteModalMessage).toHaveText(
      `Are you sure you want to delete the alert rule template "${summary}"?`,
    );
    await this.buttons.confirmDelete.click();
    await expect(this.messages.popUp).toContainText(
      `Alert rule template "${summary}" successfully deleted.`,
      {
        timeout: Timeouts.THIRTY_SECONDS,
      },
    );
    await expect(this.builders.deleteTemplate(summary)).toBeHidden();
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

  openAdvancedDetails = async () => {
    await this.elements.advancedToggle.click({ timeout: Timeouts.THIRTY_SECONDS });
    await expect(this.elements.templateCondition).toBeVisible();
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

  // Test templates sort after the built-ins, past the first page of 25.
  openTemplates = async () => {
    await pmmTest.step('Open Alert templates with 100 rows per page', async () => {
      await this.page.goto(this.urls.templates);
      await this.selectRowsPerPage('100');
    });
  };

  previewRule = async (): Promise<EvalResults> => this.evaluate(this.buttons.preview);

  runQueries = async (): Promise<number> => {
    const results = await this.evaluate(this.buttons.runQueries);

    return Object.values(results)
      .flatMap((result) => result.frames ?? [])
      .filter((frame) => (frame.data?.values?.[0]?.length ?? 0) > 0).length;
  };

  selectRowsPerPage = async (size: '25' | '50' | '100') => {
    await this.inputs.rowsPerPage.click({ timeout: Timeouts.THIRTY_SECONDS });
    await this.builders.selectOption(size).click();
  };

  silenceAlert = async (alertName: string) => {
    await this.builders.rowActions(alertName).click();
    await this.buttons.silence.click();
    await this.buttons.saveSilence.click();
  };

  verifyTemplateRefused = async (yaml: string, message: string) => {
    await this.createTemplate(yaml);
    await expect(this.builders.alertMessage(message)).toContainText('Failed to parse rule template');
    await this.buttons.cancelTemplate.click();
  };

  // summaries holds every template in the server's order, which the table pages through.
  verifyTemplatesPage = async (summaries: string[], index: number, size: number) => {
    const shown = summaries.slice(index * size, (index + 1) * size);
    const from = index * size + 1;

    await expect(this.elements.itemsInterval).toHaveText(
      `Showing ${from}-${from + shown.length - 1} of ${summaries.length} items`,
      { timeout: Timeouts.THIRTY_SECONDS },
    );
    await expect(this.elements.activePage).toHaveText(String(index + 1));
    await expect(this.elements.templateNames).toHaveCount(shown.length, { timeout: Timeouts.THIRTY_SECONDS });
    await expect(this.elements.templateNames).toContainText(shown);
  };

  verifyTemplateText = async (templateName: string, text: RegExp | RegExp[]) => {
    await this.builders.viewTemplate(templateName).click();

    for (const pattern of [text].flat()) await expect(this.elements.templateText).toHaveValue(pattern);

    await expect(this.buttons.copyToClipboard).toBeVisible();
    await this.buttons.closeDialog.click();
  };
}

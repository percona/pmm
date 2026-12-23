import { Timeouts } from '@helpers/timeouts';
import { AlertSeverity } from '@interfaces/alerting';
import { expect } from '@playwright/test';
import BasePage from '../base.page';

export default class CreateAlertRulePage extends BasePage {
  url = 'pmm-ui/alerting/new-from-template';
  builders = {
    filterLabel: (index: number) => this.elements.filterLabels.nth(index),
    filterOperator: (index: number) =>
      this.elements.filtersStep.getByRole('combobox', { name: 'Operator' }).nth(index),
    filterRegexp: (index: number) =>
      this.elements.filtersStep.getByRole('textbox', { name: 'Value / regexp' }).nth(index),
    templateExpression: (refId: string) => this.page.getByTestId(`template-expression-${refId}`),
    templateOption: (summary: string) =>
      this.page.getByRole('option').filter({ has: this.page.getByText(summary, { exact: true }) }),
    templateQuery: (refId: string) => this.page.getByTestId(`template-query-${refId}`),
    templateQueryDatasource: (refId: string) => this.page.getByTestId(`template-query-${refId}-datasource`),
    toast: (text: string) => this.alertWithText(text),
  };
  buttons = {
    addFilter: this.page.getByTestId('add-filter'),
    advancedToggle: this.page
      .getByTestId('create-rule-step-advanced')
      .getByRole('button', { name: /Query and condition/ }),
    cancel: this.page.getByTestId('create-rule-cancel'),
    createEvaluationGroup: this.page.getByTestId('new-eval-group-create'),
    newEvaluationGroup: this.page.getByTestId('new-eval-group'),
    submit: this.page.getByTestId('create-rule-submit'),
  };
  elements = {
    advancedSection: this.page.getByTestId('alert-rule-advanced-section'),
    filterLabels: this.page.getByTestId('create-rule-step-filters').getByRole('textbox', { name: 'Label' }),
    filtersStep: this.page.getByTestId('create-rule-step-filters'),
    qanFiltersHint: this.page.getByTestId('filters-qan-hint'),
    templateCondition: this.page.getByTestId('template-condition'),
    unauthorized: this.page.getByTestId('unauthorized'),
  };
  inputs = {
    evaluationGroupInterval: this.page.getByTestId('new-eval-group-modal').getByRole('textbox', {
      name: 'Evaluation interval',
    }),
    evaluationGroupName: this.page.getByTestId('new-eval-group-modal').getByRole('textbox', {
      name: 'Evaluation group name',
    }),
    folder: this.page.getByTestId('select-folder-uid-button').getByRole('combobox'),
    pendingPeriod: this.page.getByRole('textbox', { name: 'Pending period' }),
    ruleName: this.page.getByRole('textbox', { name: 'Rule name' }),
    severity: this.page.getByRole('combobox', { name: 'Severity' }),
    template: this.page.getByRole('combobox', { name: 'Template' }),
    threshold: this.page.getByTestId('create-rule-step-params').getByRole('spinbutton'),
  };
  messages = {
    created: this.alertWithText('Alert rule created successfully'),
  };

  addFilter = async (label: string, operator: 'MATCH' | 'MISMATCH', regexp: string) => {
    const index = await this.elements.filterLabels.count();

    await this.buttons.addFilter.click();
    await this.builders.filterLabel(index).fill(label);
    await this.selectMenuOption(
      this.builders.filterOperator(index),
      operator === 'MATCH' ? 'Matches (=~)' : 'Does not match (!~)',
    );
    await this.builders.filterRegexp(index).fill(regexp);
  };

  chooseTemplate = async (summary: string) => {
    await this.inputs.template.click();
    await this.inputs.template.fill(summary);
    await this.builders.templateOption(summary).click();
    await expect(this.inputs.template).toHaveValue(summary);
  };

  // Picks the severity and the Experimental folder, and adds a new evaluation group for the rule.
  completeRule = async (severity: keyof typeof AlertSeverity) => {
    await this.selectMenuOption(this.inputs.severity, severity);
    await this.selectMenuOption(this.inputs.folder, 'Experimental');
    await this.buttons.newEvaluationGroup.click();
    await this.inputs.evaluationGroupName.fill('1m');
    await this.inputs.evaluationGroupInterval.fill('1m');
    await this.buttons.createEvaluationGroup.click();
  };

  open = async () => {
    await this.page.goto(this.url);
    await expect(this.inputs.template).toBeEnabled({ timeout: Timeouts.THIRTY_SECONDS });
  };

  openAdvancedDetails = async () => {
    await this.buttons.advancedToggle.click();
    await expect(this.elements.advancedSection).toBeVisible();
  };

  submit = async () => {
    await this.buttons.submit.click();
    await expect(this.messages.created).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
  };

  verifyNoAccess = async () => {
    await this.page.goto(this.url);
    await expect(this.elements.unauthorized).toContainText('Insufficient access permissions.', {
      timeout: Timeouts.TEN_SECONDS,
    });
  };
}

import { normalizeTemplate, readTemplateFile } from '@helpers/alertTemplate.helper';
import { Timeouts } from '@helpers/timeouts';
import { expect, Locator } from '@playwright/test';
import BasePage from '../base.page';

export default class AlertTemplatesPage extends BasePage {
  url = 'pmm-ui/alerting/alert-rule-templates';
  builders = {
    // Sortable headers append "Sort by …" to their name.
    columnHeader: (header: string) =>
      this.page.getByRole('columnheader', { name: new RegExp(`^${header}( |$)`) }),
    dynamicBadge: (summary: string) => this.builders.row(summary).getByTestId('dynamic-template-badge'),
    menu: (summary: string) => this.builders.row(summary).getByRole('button', { name: 'Row Actions' }),
    menuBySource: (source: 'Built-in' | 'Custom') =>
      this.builders.rowsBySource(source).getByRole('button', { name: 'Row Actions' }),
    row: (summary: string) =>
      this.page.getByRole('row').filter({ has: this.page.getByText(summary, { exact: true }) }),
    rowsBySource: (source: 'Built-in' | 'Custom') =>
      this.elements.rows.filter({ has: this.page.getByRole('cell', { exact: true, name: source }) }),
  };
  buttons = {
    addTemplate: this.page.getByTestId('add-alert-template'),
    cancelEditor: this.page.getByTestId('template-editor-cancel'),
    closeDetails: this.page.getByTestId('template-details-close'),
    confirmDelete: this.page.getByTestId('delete-template-confirm'),
    createRule: this.page.getByTestId('create-alert-rule'),
    delete: this.page.getByTestId('delete-alert-template'),
    discardChanges: this.page.getByTestId('template-editor-discard'),
    duplicate: this.page.getByTestId('duplicate-alert-template'),
    edit: this.page.getByTestId('edit-alert-template'),
    insertExample: this.page.getByTestId('template-editor-insert-example'),
    lastPage: this.page.getByRole('button', { name: 'Go to last page' }),
    nextPage: this.page.getByRole('button', { name: 'Go to next page' }),
    previousPage: this.page.getByRole('button', { name: 'Go to previous page' }),
    rawDataTab: this.page.getByTestId('template-details-tab-raw-data'),
    submitTemplate: this.page.getByTestId('template-editor-submit'),
    uploadFile: this.page.getByTestId('template-editor-upload'),
    view: this.page.getByTestId('view-alert-template'),
  };
  elements = {
    changes: this.page.getByTestId('template-editor-changes'),
    deleteModal: this.page.getByTestId('delete-template-modal'),
    detailsPane: this.page.getByTestId('template-details-pane'),
    detailsReadOnly: this.page.getByTestId('template-details-read-only'),
    detailsTitle: this.page.getByTestId('template-details-title'),
    detailsYaml: this.page.getByTestId('template-details-yaml'),
    dryRunError: this.page.getByTestId('template-editor-dry-run-error'),
    dynamicBadges: this.page.getByRole('row').getByTestId('dynamic-template-badge'),
    editor: this.page.getByTestId('template-editor'),
    editorTitle: this.page.getByRole('heading', { level: 2 }),
    nameLocked: this.page.getByTestId('template-editor-name-locked'),
    names: this.page.locator('tbody').getByTestId('template-machine-name'),
    pageRange: this.page.getByText(/^\d+-\d+ of \d+$/),
    preview: this.page.getByTestId('template-editor-preview'),
    rows: this.page.locator('tbody').getByRole('row'),
  };
  inputs = {
    dynamicOnly: this.page.getByLabel('Dynamic only'),
    rowsPerPage: this.page.getByRole('combobox', { name: 'Rows per page' }),
    templateFile: this.page.getByTestId('template-editor-file-input'),
    yaml: this.page.getByTestId('template-editor-yaml').locator('textarea'),
  };
  messages = {
    added: this.alertWithText('Alert template added'),
    deleted: this.alertWithText('Alert template deleted'),
    saved: this.alertWithText('Alert template saved'),
    valid: this.elements.preview.getByText('Valid template'),
  };

  addTemplate = async (yaml: string) => {
    await this.openEditor(yaml);
    await this.save(this.messages.added);
  };

  // Deletes through the row menu; rules created from the template are not affected.
  deleteTemplate = async (summary: string) => {
    await this.openMenu(summary);
    await this.buttons.delete.click();
    await expect(this.elements.deleteModal).toContainText(summary);
    await this.buttons.confirmDelete.click();
    await expect(this.messages.deleted).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
  };

  // Test templates sort after the built-ins, past the first page of 25, so the page shows 100 rows by default.
  open = async (pageSize: 25 | 100 = 100) => {
    await this.page.goto(pageSize === 25 ? this.url : `${this.url}?templates.pageSize=${pageSize}`);
    // Loading placeholder rows have no template name, so this waits for the templates themselves.
    await expect(this.elements.names.first()).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
  };

  openCreateRule = async (summary: string) => {
    await this.openMenu(summary);
    await this.buttons.createRule.click();
  };

  openDetails = async (summary: string) => {
    await this.builders.row(summary).getByTestId('template-machine-name').click();
    await expect(this.elements.detailsTitle).toHaveText(summary);
  };

  openEdit = async (summary: string) => {
    await this.openMenu(summary);
    await this.buttons.edit.click();
    await expect(this.elements.editor).toBeVisible();
  };

  openEditor = async (yaml?: string) => {
    await this.buttons.addTemplate.click();
    await expect(this.elements.editor).toBeVisible();

    if (yaml !== undefined) await this.inputs.yaml.fill(yaml);
  };

  openMenu = async (summary: string) => {
    await this.builders.menu(summary).click();
    await expect(this.buttons.view).toBeVisible();
  };

  // The editor validates on the server as you type; Save stays disabled until the template is valid.
  save = async (message: Locator) => {
    await expect(this.messages.valid).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await this.buttons.submitTemplate.click();
    await expect(message).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await expect(this.elements.editor).toBeHidden();
    await expect(this.elements.detailsPane).toBeHidden();
  };

  uploadTemplateFile = async (path: string) => {
    await this.openEditor();
    await this.inputs.templateFile.setInputFiles(path);
    await expect.poll(() => this.inputs.yaml.inputValue()).toContain(readTemplateFile(path).content);
  };

  verifyEditable = async (summary: string, editable = true) => {
    await this.openMenu(summary);

    if (editable) {
      await expect(this.buttons.edit).not.toHaveAttribute('aria-disabled');
      await expect(this.buttons.delete).toBeVisible();
    } else {
      await expect(this.buttons.edit).toHaveAttribute('aria-disabled', 'true');
      await expect(this.buttons.delete).toBeHidden();
    }

    await this.page.keyboard.press('Escape');
    await expect(this.buttons.view).toBeHidden();
  };

  verifyEditorYaml = async (yaml: string) => {
    await expect
      .poll(async () => normalizeTemplate(await this.inputs.yaml.inputValue()))
      .toBe(normalizeTemplate(yaml));
  };

  // names holds every template name in the server's order, which the table pages through.
  verifyPage = async (names: string[], index: number, size: number) => {
    const shown = names.slice(index * size, (index + 1) * size);
    const from = index * size + 1;

    await expect(this.elements.pageRange).toHaveText(
      `${from}-${from + shown.length - 1} of ${names.length}`,
      {
        timeout: Timeouts.THIRTY_SECONDS,
      },
    );
    await expect(this.elements.names).toHaveText(shown);
  };

  // Typing into the editor makes it dirty, so leaving the page asks to discard the changes.
  verifyRefused = async (yaml: string, message: string | RegExp) => {
    await this.openEditor(yaml);
    await expect(this.elements.dryRunError).toContainText(message, { timeout: Timeouts.THIRTY_SECONDS });
    await expect(this.buttons.submitTemplate).toBeDisabled();
    await this.buttons.cancelEditor.click();
    await this.buttons.discardChanges.click();
    await expect(this.elements.editor).toBeHidden();
  };

  verifyYaml = async (summary: string, text: RegExp | RegExp[]) => {
    await this.openDetails(summary);
    await this.buttons.rawDataTab.click();

    for (const pattern of [text].flat()) await expect(this.elements.detailsYaml).toContainText(pattern);

    await this.buttons.closeDetails.click();
    await expect(this.elements.detailsPane).toBeHidden();
  };
}

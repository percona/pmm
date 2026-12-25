import pmmTest from '@fixtures/pmmTest';
import { normalizeTemplate, paginationTemplates, readTemplateFile } from '@helpers/alertTemplate.helper';
import GrafanaHelper from '@helpers/grafana.helper';
import { Timeouts } from '@helpers/timeouts';
import { AlertSeverity } from '@interfaces/alerting';
import { expect } from '@playwright/test';

pmmTest.describe.configure({ mode: 'default' });

const templatesDir = 'testdata/ia/templates';
const templateYaml = `${templatesDir}/template.yaml`;
const inputTemplate = `${templatesDir}/inputTemplate.yml`;
const bulkTemplates = `${templatesDir}/multiple-templates.yml`;
const added = 'Alert rule template successfully added';
const edited = 'Alert rule template successfully edited';
const failedToParse = 'Failed to parse rule template';
const nameWarning = 'Name cannot be changed. If you need to change it, please create a new Template.';
const uiSource = 'User Created (UI)';
const editor = { password: 'Password-123', username: 'test_editor' };
const users = [{ password: undefined, username: 'admin' }, editor];
let createdEditorId: number | undefined;

pmmTest.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  const grafanaHelper = new GrafanaHelper(page);
  const { created, id } = await grafanaHelper.findOrCreateUser(editor.username, editor.password);

  if (created) createdEditorId = id;

  await grafanaHelper.setRole(id, 'Editor');
  await page.close();
});

pmmTest.beforeEach(async ({ api, cliHelper, grafanaHelper }) => {
  await grafanaHelper.authorize();
  await api.settingsApi.updateSettings({ enable_alerting: true });
  await api.alertingApi.removeAllAlertRules();
  cliHelper.execute(`docker exec pmm-server sh -c 'rm -f /srv/alerting/templates/*'`).assertSuccess();

  const response = await api.alertingApi.listTemplates(GrafanaHelper.getAuthHeader());

  expect(response.status()).toEqual(200);

  const { templates } = (await response.json()) as { templates: { name: string; source: string }[] };

  for (const { name } of templates.filter(({ source }) => source === 'TEMPLATE_SOURCE_USER_API')) {
    expect((await api.alertingApi.deleteTemplate(GrafanaHelper.getAuthHeader(), name)).status()).toEqual(200);
  }
});

pmmTest.afterAll(async ({ browser }) => {
  const page = await browser.newPage();

  if (createdEditorId) await new GrafanaHelper(page).deleteUser(createdEditorId);

  await page.close();
});

pmmTest(
  'PMM-T510 - Verify built-in rule templates are non-editable @fb-alerting @grafana-pr',
  async ({ alertingPage }) => {
    const builtIn = alertingPage.builders.templateRowsBySource('TEMPLATE_SOURCE_BUILT_IN');

    await alertingPage.openTemplates();
    await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await expect(builtIn.first()).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await expect(builtIn.getByTestId('create-from-template-button')).toHaveCount(await builtIn.count());
    await expect(builtIn.getByTestId('edit-template-button')).toHaveCount(0);
    await expect(builtIn.getByTestId('delete-template-button')).toHaveCount(0);
  },
);

pmmTest(
  'PMM-T496 - Verify rule templates list elements @fb-alerting @grafana-pr',
  async ({ alertingPage, api, page }) => {
    await alertingPage.openTemplates();
    await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });

    for (const header of ['Name', 'Source', 'Actions']) {
      await expect(alertingPage.builders.templateColumnHeader(header)).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });
    }

    await api.alertingApi.uploadTemplate(readTemplateFile(templateYaml).content);
    await page.reload();

    for (const header of ['Name', 'Source', 'Actions']) {
      await expect(alertingPage.builders.templateColumnHeader(header)).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });
    }

    await expect
      .poll(() => alertingPage.elements.templateNames.allInnerTexts(), {
        message: 'Rule Template name should not be empty',
      })
      .not.toContain('');
    await expect(alertingPage.buttons.addTemplate).toBeVisible();
  },
);

pmmTest('PMM-T2327 - Add rule template modal elements @fb-alerting @grafana-pr', async ({ alertingPage }) => {
  await alertingPage.openTemplates();
  await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
  await alertingPage.buttons.addTemplate.click();
  await expect(alertingPage.elements.modalHeader).toContainText('Add alert rule template');
  await expect(alertingPage.buttons.closeModal).toBeVisible();
  await expect(alertingPage.buttons.uploadFile).toBeVisible();
  await expect(alertingPage.buttons.submitTemplate).toBeVisible();
  await expect(alertingPage.buttons.cancelTemplate).toBeVisible();
});

pmmTest(
  'PMM-T1993 - verify editor can create alert rule template @fb-alerting',
  async ({ alertingPage, grafanaHelper }) => {
    const templateName = 'E2E editor permissions input YML';

    await grafanaHelper.authorize(editor.username, editor.password);
    await alertingPage.openTemplates();
    await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await alertingPage.createTemplate(
      readTemplateFile(inputTemplate)
        .content.replace('name: input_template_yml', 'name: input_template_yml_editor_permissions')
        .replace('summary: E2E TemplateForAutomation input YML', `summary: ${templateName}`),
    );
    await expect(alertingPage.builders.editTemplate(templateName)).toBeEnabled({
      timeout: Timeouts.ONE_MINUTE,
    });
    await expect(alertingPage.builders.deleteTemplate(templateName)).toBeEnabled({
      timeout: Timeouts.ONE_MINUTE,
    });
  },
);

for (const [unit, range] of [
  ['%', '[0, 100]'],
  ['s', '[0, 100]'],
  ['%', ''],
] as const) {
  pmmTest(
    `PMM-T500 + PMM-T595 + PMM-T596 - Add rule templates with different units, empty range @fb-alerting | unit ${unit}, range ${range || 'empty'}`,
    async ({ alertingPage }) => {
      const {
        content,
        templates: [{ summary }],
      } = readTemplateFile(inputTemplate);

      await alertingPage.openTemplates();
      await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await alertingPage.createTemplate(
        content.replace("unit: '%'", `unit: '${unit}'`).replace('range: [0, 100]', `range: ${range}`),
      );
      await expect(alertingPage.messages.popUp).toContainText(added, { timeout: Timeouts.THIRTY_SECONDS });
      await expect(alertingPage.builders.editTemplate(summary)).toBeEnabled({ timeout: Timeouts.ONE_MINUTE });
      await expect(alertingPage.builders.deleteTemplate(summary)).toBeEnabled({
        timeout: Timeouts.ONE_MINUTE,
      });
    },
  );
}

pmmTest(
  'PMM-T500 + PMM-T595 + PMM-T596 - Add rule templates with different units, empty range @fb-alerting | unit *, range [0, 100]',
  async ({ alertingPage }) => {
    await alertingPage.openTemplates();
    await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await alertingPage.createTemplate(
      readTemplateFile(inputTemplate).content.replace("unit: '%'", "unit: '*'"),
    );
    await expect(alertingPage.messages.popUp).toContainText(failedToParse, {
      timeout: Timeouts.THIRTY_SECONDS,
    });
  },
);

for (const file of ['template.yaml', 'template.yml', 'customParam.yml']) {
  pmmTest(
    `PMM-T482 + PMM-T499 + PMM-T766 + PMM-T758 + PMM-T767 + PMM-T931 - Upload rule templates @fb-alerting | ${file}`,
    async ({ alertingPage }) => {
      const path = `${templatesDir}/${file}`;
      const {
        content,
        templates: [{ summary }],
      } = readTemplateFile(path);

      await alertingPage.openTemplates();
      await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await alertingPage.attachTemplateFile(path);
      await expect.poll(() => alertingPage.inputs.template.inputValue()).toContain(content);
      await alertingPage.buttons.submitTemplate.click();
      await expect(alertingPage.messages.popUp).toContainText(added, { timeout: Timeouts.THIRTY_SECONDS });
      await expect(alertingPage.builders.templateRow(summary)).toContainText(uiSource, {
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(alertingPage.builders.editTemplate(summary)).toBeEnabled({ timeout: Timeouts.ONE_MINUTE });
    },
  );
}

for (const [file, error] of [
  ['template.txt', failedToParse],
  [
    'undefinedParam.yml',
    'failed to fill expression placeholders: template: :4:5: executing "" at <.threshold>: map has no entry for key "threshold".',
  ],
  ['specialCharInParam.yml', "failed to parse expression: template: :4: bad character U+0040 '@'."],
  ['spaceInParam.yml', 'failed to parse expression: template: :4: function "old" not defined.'],
] as const) {
  pmmTest(
    `PMM-T482 + PMM-T499 + PMM-T766 + PMM-T758 + PMM-T767 + PMM-T931 - Upload rule templates @fb-alerting | ${file}`,
    async ({ alertingPage }) => {
      const path = `${templatesDir}/${file}`;

      await alertingPage.openTemplates();
      await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await alertingPage.attachTemplateFile(path);
      await expect
        .poll(() => alertingPage.inputs.template.inputValue())
        .toContain(readTemplateFile(path).content);
      await alertingPage.buttons.submitTemplate.click();
      await expect(alertingPage.messages.popUp).toContainText(error, { timeout: Timeouts.THIRTY_SECONDS });
    },
  );
}

pmmTest('PMM-T1785 - Bulk rule templates upload @fb-alerting', async ({ alertingPage }) => {
  const { content, templates } = readTemplateFile(bulkTemplates);

  await alertingPage.openTemplates();
  await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
  await alertingPage.attachTemplateFile(bulkTemplates);
  await expect.poll(() => alertingPage.inputs.template.inputValue()).toContain(content);
  await alertingPage.buttons.submitTemplate.click();
  await expect(alertingPage.messages.popUp).toContainText(added, { timeout: Timeouts.THIRTY_SECONDS });

  for (const { summary } of templates) {
    await expect(alertingPage.builders.templateRow(summary)).toContainText(uiSource, {
      timeout: Timeouts.THIRTY_SECONDS,
    });
    await expect(alertingPage.builders.editTemplate(summary)).toBeEnabled({ timeout: Timeouts.ONE_MINUTE });
  }
});

pmmTest('PMM-T1786 - Edit bulk uploaded rule template @fb-alerting', async ({ alertingPage, api }) => {
  const { content, templates } = readTemplateFile(bulkTemplates);

  await api.alertingApi.uploadTemplate(content);

  for (const { summary, yaml } of templates) {
    const updatedYaml = yaml.replaceAll(summary, `${summary}_updated`);

    await alertingPage.openTemplates();
    await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await alertingPage.builders.editTemplate(summary).click();
    await expect(alertingPage.inputs.template).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await expect
      .poll(async () => normalizeTemplate(await alertingPage.inputs.template.inputValue()))
      .toBe(normalizeTemplate(yaml));
    await alertingPage.inputs.template.fill(updatedYaml);
    await alertingPage.buttons.saveTemplate.click();
    await expect(alertingPage.messages.popUp).toContainText(edited, { timeout: Timeouts.THIRTY_SECONDS });

    await alertingPage.builders.editTemplate(`${summary}_updated`).click();
    await expect(alertingPage.inputs.template).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await expect
      .poll(async () => normalizeTemplate(await alertingPage.inputs.template.inputValue()))
      .toBe(normalizeTemplate(updatedYaml));
  }
});

pmmTest('PMM-T1787 - Delete bulk uploaded rule template @fb-alerting', async ({ alertingPage, api }) => {
  const { content, templates } = readTemplateFile(bulkTemplates);

  await api.alertingApi.uploadTemplate(content);

  for (const { summary } of templates) {
    await alertingPage.openTemplates();
    await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await alertingPage.deleteTemplate(summary);
  }
});

pmmTest(
  'PMM-T501 - Upload duplicate rule template @fb-alerting @grafana-pr',
  async ({ alertingPage, api }) => {
    const {
      content,
      templates: [{ name }],
    } = readTemplateFile(templateYaml);

    await api.alertingApi.uploadTemplate(content);
    await alertingPage.openTemplates();
    await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await alertingPage.attachTemplateFile(templateYaml);
    await expect.poll(() => alertingPage.inputs.template.inputValue()).toContain(content);
    await alertingPage.buttons.submitTemplate.click();
    await expect(alertingPage.messages.popUp).toContainText(`Template with name "${name}" already exists.`, {
      timeout: Timeouts.THIRTY_SECONDS,
    });
  },
);

for (const user of users) {
  pmmTest(
    `PMM-T483 + PMM-T699 + PMM-T1994 - Verify user can edit UI-created IA rule template @grafana-pr @fb-alerting | ${user.username}`,
    async ({ alertingPage, api, grafanaHelper }) => {
      const newSummary = 'Updated E2E Template';
      const {
        content,
        templates: [{ summary }],
      } = readTemplateFile(templateYaml);
      const updatedContent = content.replace(summary, newSummary);

      await grafanaHelper.authorize(user.username, user.password);
      await api.alertingApi.uploadTemplate(content);
      await alertingPage.openTemplates();
      await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await alertingPage.builders.editTemplate(summary).click();
      await expect(alertingPage.inputs.template).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await expect
        .poll(async () => normalizeTemplate(await alertingPage.inputs.template.inputValue()))
        .toBe(normalizeTemplate(content));
      await expect(alertingPage.buttons.saveTemplate).toBeDisabled();
      await alertingPage.inputs.template.fill(updatedContent);
      await expect(alertingPage.buttons.saveTemplate).toBeEnabled({ timeout: Timeouts.TEN_SECONDS });
      await expect(alertingPage.elements.modalHeader).toHaveText(`Edit "${summary}" Alert Rule Template`);
      await expect(alertingPage.elements.modalWarning).toHaveText(nameWarning);
      await alertingPage.buttons.saveTemplate.click();
      await expect(alertingPage.messages.popUp).toContainText(edited, { timeout: Timeouts.THIRTY_SECONDS });
      await alertingPage.builders.editTemplate(newSummary).click();
      await expect(alertingPage.inputs.template).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await expect
        .poll(async () => normalizeTemplate(await alertingPage.inputs.template.inputValue()))
        .toBe(normalizeTemplate(updatedContent));
      await expect(alertingPage.elements.modalHeader).toHaveText(`Edit "${newSummary}" Alert Rule Template`);
      await expect(alertingPage.elements.modalWarning).toHaveText(nameWarning);
    },
  );
}

for (const user of users) {
  pmmTest(
    `PMM-T562 + PMM-T1995 - Verify user can delete User-defined (UI) rule templates @grafana-pr @fb-alerting | ${user.username}`,
    async ({ alertingPage, api, grafanaHelper }) => {
      const {
        content,
        templates: [{ summary }],
      } = readTemplateFile(templateYaml);

      await grafanaHelper.authorize(user.username, user.password);
      await api.alertingApi.uploadTemplate(content);
      await alertingPage.openTemplates();
      await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await alertingPage.deleteTemplate(summary);
    },
  );
}

pmmTest(
  'PMM-T553 - Verify rule template can be deleted if there is a rule based on it @fb-alerting',
  async ({ alertingPage, api }) => {
    const {
      content,
      templates: [{ name, summary }],
    } = readTemplateFile(templateYaml);

    await api.alertingApi.uploadTemplate(content);
    await api.alertingApi.createRuleFromTemplate({
      folderUid: await api.grafanaApi.getFolderUid('PostgreSQL'),
      group: '10s',
      interval: '10s',
      name: 'Rule for PMM-T553',
      pendingPeriod: '10s',
      serviceName: 'pmm-server-postgresql',
      severity: AlertSeverity.Critical,
      templateName: name,
      threshold: 0.01,
    });
    await alertingPage.openTemplates();
    await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await alertingPage.deleteTemplate(summary);
  },
);

pmmTest(
  'PMM-T825 + PMM-T821 - Verify User can add Alert rule template in the file system @fb-alerting',
  async ({ alertingPage, cliHelper }) => {
    for (const file of ['customParam.yml', 'spaceInParam.yml', 'template.txt']) {
      cliHelper
        .execute(`docker cp ${templatesDir}/${file} pmm-server:/srv/alerting/templates`)
        .assertSuccess();
    }

    await alertingPage.openTemplates();
    await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await expect(alertingPage.builders.createRuleFromTemplate('Custom parameter template')).toBeVisible();
    await expect(alertingPage.builders.createRuleFromTemplate('Space in parameter')).toBeHidden();
    await expect(alertingPage.builders.editTemplate('Custom parameter template')).toBeHidden();
    await expect(alertingPage.builders.deleteTemplate('Custom parameter template')).toBeHidden();
  },
);

pmmTest(
  'PMM-T1514 - Verify that alert rule templates has only 1 exit button @fb-alerting',
  async ({ alertingPage }) => {
    await alertingPage.openTemplates();
    await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });

    const [templateName] = (await alertingPage.elements.templateNames.first().innerText()).split('\n');

    await alertingPage.builders.createRuleFromTemplate(templateName.trim()).click();
    await expect(alertingPage.buttons.saveRuleAndExit).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await expect(alertingPage.buttons.save).toBeHidden();
  },
);

pmmTest(
  'PMM-T2164 - Verify user can create alert from template with tiers field @fb-alerting',
  async ({ alertingPage }) => {
    await alertingPage.openTemplates();
    await expect(alertingPage.elements.templatesTable).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
    await alertingPage.createTemplate(readTemplateFile(`${templatesDir}/templateWithTiers.yml`).content);
    await expect(alertingPage.messages.popUp).toContainText(added, { timeout: Timeouts.THIRTY_SECONDS });
  },
);

pmmTest(
  'PMM-T2899 - Verify Alert templates table pages by Rows per page @fb-alerting @grafana-pr',
  async ({ alertingPage, api, page }) => {
    const pageSize = 25;
    const builtIn = (await api.alertingApi.getTemplates()).length;
    const minimum = Math.max(2 * pageSize + 1, builtIn + 1);
    // The added templates sort last, and the total leaves one of them alone on the last page.
    const total = minimum + ((pageSize + 1 - (minimum % pageSize)) % pageSize);
    const pages = Math.ceil(total / pageSize);

    await api.alertingApi.uploadTemplate(paginationTemplates(total - builtIn));

    const summaries = (await api.alertingApi.getTemplates()).map(({ summary }) => summary);
    const lastSummary = summaries.at(-1) as string;

    expect(summaries).toHaveLength(total);
    expect(lastSummary).toMatch(/^PMM-14745 pagination/);

    await pmmTest.step('The first page lists 25 templates by default', async () => {
      await page.goto(alertingPage.urls.templates);
      await expect(alertingPage.inputs.rowsPerPage).toContainText(String(pageSize), {
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await alertingPage.verifyTemplatesPage(summaries, 0, pageSize);
    });

    await pmmTest.step('Next page lists the following 25 templates', async () => {
      await alertingPage.buttons.nextPage.click();
      await alertingPage.verifyTemplatesPage(summaries, 1, pageSize);
    });

    await pmmTest.step('The last page lists only the remaining template', async () => {
      await alertingPage.buttons.lastPage.click();
      await alertingPage.verifyTemplatesPage(summaries, pages - 1, pageSize);
      await expect(alertingPage.buttons.nextPage).toBeDisabled();
    });

    await pmmTest.step('Deleting the only template on the last page goes back a page', async () => {
      await alertingPage.deleteTemplate(lastSummary);
      await alertingPage.verifyTemplatesPage(summaries.slice(0, -1), pages - 2, pageSize);
      await expect(alertingPage.buttons.nextPage).toBeDisabled();
    });

    await pmmTest.step('50 rows per page lists 50 templates', async () => {
      await alertingPage.selectRowsPerPage('50');
      await alertingPage.verifyTemplatesPage(summaries.slice(0, -1), 0, 50);
    });

    await pmmTest.step('Create alert rule still offers templates beyond the first page', async () => {
      const summary = summaries.at(-2) as string;

      await page.goto(alertingPage.urls.alertRuleFromTemplate);
      await expect(alertingPage.elements.templatesLoader).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
      await alertingPage.chooseOption(alertingPage.inputs.templateSelect, summary);
      await expect(alertingPage.inputs.templateSelect).toContainText(summary);
    });
  },
);

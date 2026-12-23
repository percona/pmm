import pmmTest from '@fixtures/pmmTest';
import { paginationTemplates, readTemplateFile } from '@helpers/alertTemplate.helper';
import GrafanaHelper from '@helpers/grafana.helper';
import { Timeouts } from '@helpers/timeouts';
import { AlertSeverity } from '@interfaces/alerting';
import { expect } from '@playwright/test';

pmmTest.describe.configure({ mode: 'default' });

const templatesDir = 'testdata/ia/templates';
const templateYaml = `${templatesDir}/template.yaml`;
const inputTemplate = `${templatesDir}/inputTemplate.yml`;
const bulkTemplates = `${templatesDir}/multiple-templates.yml`;
const failedToParse = 'Failed to parse rule template';
const custom = 'Custom';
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
  async ({ alertTemplatesPage, page }) => {
    const builtIn = alertTemplatesPage.builders.rowsBySource('Built-in');
    const summary = 'MySQL down';

    await alertTemplatesPage.open();
    await expect(alertTemplatesPage.builders.menuBySource('Built-in')).toHaveCount(await builtIn.count());

    await pmmTest.step('The row menu offers no edit or delete for a built-in template', async () => {
      await alertTemplatesPage.openMenu(summary);
      await expect(alertTemplatesPage.buttons.createRule).toBeVisible();
      await page.keyboard.press('Escape');
      await expect(alertTemplatesPage.buttons.view).toBeHidden();
      await alertTemplatesPage.verifyEditable(summary, false);
    });

    await pmmTest.step('The details say the template is read-only', async () => {
      await alertTemplatesPage.openDetails(summary);
      await expect(alertTemplatesPage.elements.detailsReadOnly).toBeVisible();
    });
  },
);

pmmTest(
  'PMM-T496 - Verify rule templates list elements @fb-alerting @grafana-pr',
  async ({ alertTemplatesPage, api }) => {
    await api.alertingApi.uploadTemplate(readTemplateFile(templateYaml).content);
    await alertTemplatesPage.open();

    for (const header of ['Name', 'Category', 'Severity', 'Source', 'Actions']) {
      await expect(alertTemplatesPage.builders.columnHeader(header)).toBeVisible();
    }

    await expect
      .poll(() => alertTemplatesPage.elements.names.allInnerTexts(), {
        message: 'Rule Template name should not be empty',
      })
      .not.toContain('');
    await expect(alertTemplatesPage.buttons.addTemplate).toBeVisible();
  },
);

pmmTest(
  'PMM-T2327 - Add rule template modal elements @fb-alerting @grafana-pr',
  async ({ alertTemplatesPage }) => {
    await alertTemplatesPage.open();
    await alertTemplatesPage.openEditor();
    await expect(alertTemplatesPage.elements.editorTitle).toHaveText('New alert template');
    await expect(alertTemplatesPage.buttons.uploadFile).toBeVisible();
    await expect(alertTemplatesPage.buttons.insertExample).toBeEnabled();
    await expect(alertTemplatesPage.buttons.submitTemplate).toHaveText('Add template');
    await expect(alertTemplatesPage.buttons.submitTemplate).toBeDisabled();
    await expect(alertTemplatesPage.buttons.cancelEditor).toBeVisible();
  },
);

pmmTest(
  'PMM-T1993 - verify editor can create alert rule template @fb-alerting',
  async ({ alertTemplatesPage, grafanaHelper }) => {
    const templateName = 'E2E editor permissions input YML';

    await grafanaHelper.authorize(editor.username, editor.password);
    await alertTemplatesPage.open();
    await alertTemplatesPage.addTemplate(
      readTemplateFile(inputTemplate)
        .content.replace('name: input_template_yml', 'name: input_template_yml_editor_permissions')
        .replace('summary: E2E TemplateForAutomation input YML', `summary: ${templateName}`),
    );
    await alertTemplatesPage.verifyEditable(templateName);
  },
);

for (const [unit, range] of [
  ['%', '[0, 100]'],
  ['s', '[0, 100]'],
  ['%', ''],
] as const) {
  pmmTest(
    `PMM-T500 + PMM-T595 + PMM-T596 - Add rule templates with different units, empty range @fb-alerting | unit ${unit}, range ${range || 'empty'}`,
    async ({ alertTemplatesPage }) => {
      const {
        content,
        templates: [{ summary }],
      } = readTemplateFile(inputTemplate);

      await alertTemplatesPage.open();
      await alertTemplatesPage.addTemplate(
        content.replace("unit: '%'", `unit: '${unit}'`).replace('range: [0, 100]', `range: ${range}`),
      );
      await expect(alertTemplatesPage.builders.row(summary)).toContainText(custom);
      await alertTemplatesPage.verifyEditable(summary);
    },
  );
}

pmmTest(
  'PMM-T500 + PMM-T595 + PMM-T596 - Add rule templates with different units, empty range @fb-alerting | unit *, range [0, 100]',
  async ({ alertTemplatesPage }) => {
    await alertTemplatesPage.open();
    await alertTemplatesPage.verifyRefused(
      readTemplateFile(inputTemplate).content.replace("unit: '%'", "unit: '*'"),
      failedToParse,
    );
  },
);

for (const file of ['template.yaml', 'template.yml', 'customParam.yml']) {
  pmmTest(
    `PMM-T482 + PMM-T499 + PMM-T766 + PMM-T758 + PMM-T767 + PMM-T931 - Upload rule templates @fb-alerting | ${file}`,
    async ({ alertTemplatesPage }) => {
      const path = `${templatesDir}/${file}`;
      const {
        templates: [{ summary }],
      } = readTemplateFile(path);

      await alertTemplatesPage.open();
      await alertTemplatesPage.uploadTemplateFile(path);
      await alertTemplatesPage.save(alertTemplatesPage.messages.added);
      await expect(alertTemplatesPage.builders.row(summary)).toContainText(custom);
      await alertTemplatesPage.verifyEditable(summary);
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
    async ({ alertTemplatesPage }) => {
      const path = `${templatesDir}/${file}`;

      await alertTemplatesPage.open();
      await alertTemplatesPage.uploadTemplateFile(path);
      await expect(alertTemplatesPage.elements.dryRunError).toContainText(error, {
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(alertTemplatesPage.buttons.submitTemplate).toBeDisabled();
    },
  );
}

pmmTest('PMM-T1785 - Bulk rule templates upload @fb-alerting', async ({ alertTemplatesPage }) => {
  const { templates } = readTemplateFile(bulkTemplates);

  await alertTemplatesPage.open();
  await alertTemplatesPage.uploadTemplateFile(bulkTemplates);
  await alertTemplatesPage.save(alertTemplatesPage.messages.added);

  for (const { summary } of templates) {
    await expect(alertTemplatesPage.builders.row(summary)).toContainText(custom);
  }
});

pmmTest('PMM-T1786 - Edit bulk uploaded rule template @fb-alerting', async ({ alertTemplatesPage, api }) => {
  const { content, templates } = readTemplateFile(bulkTemplates);

  await api.alertingApi.uploadTemplate(content);
  await alertTemplatesPage.open();

  for (const { summary, yaml } of templates) {
    const updatedYaml = yaml.replaceAll(summary, `${summary}_updated`);

    await alertTemplatesPage.openEdit(summary);
    await alertTemplatesPage.verifyEditorYaml(yaml);
    await alertTemplatesPage.inputs.yaml.fill(updatedYaml);
    await alertTemplatesPage.save(alertTemplatesPage.messages.saved);

    await alertTemplatesPage.openEdit(`${summary}_updated`);
    await alertTemplatesPage.verifyEditorYaml(updatedYaml);
    await alertTemplatesPage.buttons.cancelEditor.click();
  }
});

pmmTest(
  'PMM-T1787 - Delete bulk uploaded rule template @fb-alerting',
  async ({ alertTemplatesPage, api }) => {
    const { content, templates } = readTemplateFile(bulkTemplates);

    await api.alertingApi.uploadTemplate(content);
    await alertTemplatesPage.open();

    for (const { summary } of templates) {
      await alertTemplatesPage.deleteTemplate(summary);
      await expect(alertTemplatesPage.builders.row(summary)).toHaveCount(0);
    }
  },
);

pmmTest(
  'PMM-T501 - Upload duplicate rule template @fb-alerting @grafana-pr',
  async ({ alertTemplatesPage, api }) => {
    const {
      content,
      templates: [{ name }],
    } = readTemplateFile(templateYaml);

    await api.alertingApi.uploadTemplate(content);
    await alertTemplatesPage.open();
    await alertTemplatesPage.verifyRefused(content, `Template with name "${name}" already exists.`);
  },
);

for (const user of users) {
  pmmTest(
    `PMM-T483 + PMM-T699 + PMM-T1994 - Verify user can edit UI-created IA rule template @grafana-pr @fb-alerting | ${user.username}`,
    async ({ alertTemplatesPage, api, grafanaHelper }) => {
      const newSummary = 'Updated E2E Template';
      const {
        content,
        templates: [{ name, summary }],
      } = readTemplateFile(templateYaml);
      const updatedContent = content.replace(summary, newSummary);

      await grafanaHelper.authorize(user.username, user.password);
      await api.alertingApi.uploadTemplate(content);
      await alertTemplatesPage.open();
      await alertTemplatesPage.openEdit(summary);
      await expect(alertTemplatesPage.elements.editorTitle).toHaveText('Edit template');
      await alertTemplatesPage.verifyEditorYaml(content);
      await expect(alertTemplatesPage.buttons.submitTemplate).toBeDisabled();

      await pmmTest.step('The name line is locked', async () => {
        await alertTemplatesPage.inputs.yaml.fill(content.replace(`name: ${name}`, `name: ${name}_renamed`));
        await expect(alertTemplatesPage.elements.nameLocked).toBeVisible();
        await alertTemplatesPage.verifyEditorYaml(content);
      });

      await pmmTest.step('Changing the summary lists the change and saves it', async () => {
        await alertTemplatesPage.inputs.yaml.fill(updatedContent);
        await expect(alertTemplatesPage.elements.changes).toContainText(newSummary, {
          timeout: Timeouts.THIRTY_SECONDS,
        });
        await alertTemplatesPage.save(alertTemplatesPage.messages.saved);
      });

      await alertTemplatesPage.openEdit(newSummary);
      await alertTemplatesPage.verifyEditorYaml(updatedContent);
    },
  );
}

for (const user of users) {
  pmmTest(
    `PMM-T562 + PMM-T1995 - Verify user can delete User-defined (UI) rule templates @grafana-pr @fb-alerting | ${user.username}`,
    async ({ alertTemplatesPage, api, grafanaHelper }) => {
      const {
        content,
        templates: [{ summary }],
      } = readTemplateFile(templateYaml);

      await grafanaHelper.authorize(user.username, user.password);
      await api.alertingApi.uploadTemplate(content);
      await alertTemplatesPage.open();
      await alertTemplatesPage.deleteTemplate(summary);
      await expect(alertTemplatesPage.builders.row(summary)).toHaveCount(0);
    },
  );
}

pmmTest(
  'PMM-T553 - Verify rule template can be deleted if there is a rule based on it @fb-alerting',
  async ({ alertTemplatesPage, api }) => {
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
    await alertTemplatesPage.open();
    await alertTemplatesPage.deleteTemplate(summary);
    await expect(alertTemplatesPage.builders.row(summary)).toHaveCount(0);
  },
);

pmmTest(
  'PMM-T825 + PMM-T821 - Verify User can add Alert rule template in the file system @fb-alerting',
  async ({ alertTemplatesPage, cliHelper }) => {
    for (const file of ['customParam.yml', 'spaceInParam.yml', 'template.txt']) {
      cliHelper
        .execute(`docker cp ${templatesDir}/${file} pmm-server:/srv/alerting/templates`)
        .assertSuccess();
    }

    await alertTemplatesPage.open();
    await expect(alertTemplatesPage.builders.row('Custom parameter template')).toBeVisible();
    await expect(alertTemplatesPage.builders.row('Space in parameter')).toHaveCount(0);
    await alertTemplatesPage.verifyEditable('Custom parameter template', false);
  },
);

pmmTest(
  'PMM-T1514 - Verify that alert rule templates has only 1 exit button @fb-alerting',
  async ({ alertTemplatesPage, createAlertRulePage, page }) => {
    const summary = 'MySQL down';

    await alertTemplatesPage.open();
    await alertTemplatesPage.openCreateRule(summary);
    await expect(page).toHaveURL(new RegExp(createAlertRulePage.url));
    await expect(createAlertRulePage.inputs.template).toHaveValue(summary);
    await expect(createAlertRulePage.buttons.submit).toHaveText('Create alert rule');
    await expect(createAlertRulePage.buttons.cancel).toBeVisible();
  },
);

pmmTest(
  'PMM-T2164 - Verify user can create alert from template with tiers field @fb-alerting',
  async ({ alertTemplatesPage }) => {
    const {
      content,
      templates: [{ summary }],
    } = readTemplateFile(`${templatesDir}/templateWithTiers.yml`);

    await alertTemplatesPage.open();
    await alertTemplatesPage.addTemplate(content);
    await expect(alertTemplatesPage.builders.row(summary)).toContainText(custom);
  },
);

pmmTest(
  'PMM-T2899 - Verify Alert templates table pages by Rows per page @fb-alerting @grafana-pr',
  async ({ alertTemplatesPage, api, createAlertRulePage }) => {
    const pageSize = 25;
    const builtIn = (await api.alertingApi.getTemplates()).length;
    const minimum = Math.max(2 * pageSize + 1, builtIn + 1);
    // The added templates sort last, and the total leaves one of them alone on the last page.
    const total = minimum + ((pageSize + 1 - (minimum % pageSize)) % pageSize);
    const pages = Math.ceil(total / pageSize);

    await api.alertingApi.uploadTemplate(paginationTemplates(total - builtIn));

    const templates = await api.alertingApi.getTemplates();
    const names = templates.map(({ name }) => name);
    const lastSummary = templates.at(-1)?.summary as string;

    expect(names).toHaveLength(total);
    expect(lastSummary).toMatch(/^PMM-14745 pagination/);

    await pmmTest.step('The first page lists 25 templates by default', async () => {
      await alertTemplatesPage.open(25);
      await alertTemplatesPage.verifyPage(names, 0, pageSize);
    });

    await pmmTest.step('Next page lists the following 25 templates', async () => {
      await alertTemplatesPage.buttons.nextPage.click();
      await alertTemplatesPage.verifyPage(names, 1, pageSize);
    });

    await pmmTest.step('The last page lists only the remaining template', async () => {
      await alertTemplatesPage.buttons.lastPage.click();
      await alertTemplatesPage.verifyPage(names, pages - 1, pageSize);
      await expect(alertTemplatesPage.buttons.nextPage).toBeDisabled();
    });

    await pmmTest.step('Deleting the only template on the last page goes back a page', async () => {
      await alertTemplatesPage.deleteTemplate(lastSummary);
      await alertTemplatesPage.verifyPage(names.slice(0, -1), pages - 2, pageSize);
      await expect(alertTemplatesPage.buttons.nextPage).toBeDisabled();
    });

    await pmmTest.step('50 rows per page lists 50 templates', async () => {
      // The table keeps the page index when the page size changes.
      await alertTemplatesPage.selectMenuOption(alertTemplatesPage.inputs.rowsPerPage, '50');
      await alertTemplatesPage.buttons.previousPage.click();
      await alertTemplatesPage.verifyPage(names.slice(0, -1), 0, 50);
    });

    await pmmTest.step('Create alert rule still offers templates beyond the first page', async () => {
      const summary = templates.at(-2)?.summary as string;

      await createAlertRulePage.open();
      await createAlertRulePage.chooseTemplate(summary);
    });
  },
);

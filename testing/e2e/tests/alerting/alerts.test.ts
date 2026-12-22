import fs from 'node:fs';
import pmmTest from '@fixtures/pmmTest';
import Api from '@api/api';
import GrafanaHelper from '@helpers/grafana.helper';
import { Timeouts } from '@helpers/timeouts';
import { AlertSeverity } from '@interfaces/alerting';
import { expect } from '@playwright/test';

pmmTest.describe.configure({ mode: 'default' });

const ruleName = 'PSQL immortal rule';
const alertFile = 'testdata/ia/scripts/alert.txt';
const webhook = {
  disableResolveMessage: false,
  name: 'empty',
  secureFields: {},
  settings: { password: 'alert', url: 'http://webhookd:8080/alert', username: 'alert' },
  type: 'webhook',
};
const postgresqlRule = {
  group: '10s',
  interval: '10s',
  pendingPeriod: '10s',
  serviceName: 'pmm-server-postgresql',
  templateName: 'pmm_postgresql_too_many_connections',
  threshold: 0.01,
};
const severityBands: Record<AlertSeverity, string> = {
  [AlertSeverity.Alert]: 'Critical',
  [AlertSeverity.Critical]: 'Critical',
  [AlertSeverity.Debug]: 'Info',
  [AlertSeverity.Emergency]: 'Critical',
  [AlertSeverity.Error]: 'Error',
  [AlertSeverity.Info]: 'Info',
  [AlertSeverity.Notice]: 'Info',
  [AlertSeverity.Warning]: 'Warning',
};
const viewer = { password: 'Password-123', username: 'test_viewer' };
const editor = { password: 'Password-123', username: 'test_editor' };
const createdUserIds: number[] = [];

pmmTest.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  const api = new Api(page.request);
  const grafanaHelper = new GrafanaHelper(page);

  await api.settingsApi.updateSettings({ enable_alerting: true });
  fs.rmSync(alertFile, { force: true });
  await api.alertingApi.removeAllAlertRules();
  await api.alertingApi.deleteActiveSilences();
  await api.alertingApi.setEmptyReceiverIntegrations([webhook]);
  await api.alertingApi.createRuleFromTemplate({
    ...postgresqlRule,
    folderUid: await api.grafanaApi.getFolderUid('PostgreSQL'),
    name: ruleName,
    severity: AlertSeverity.Critical,
  });

  const editorUser = await grafanaHelper.findOrCreateUser(editor.username, editor.password);
  const viewerUser = await grafanaHelper.findOrCreateUser(viewer.username, viewer.password);

  for (const { created, id } of [editorUser, viewerUser]) {
    if (created) createdUserIds.push(id);
  }

  await grafanaHelper.setRole(editorUser.id, 'Editor');
  await page.close();
});

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorize();
});

pmmTest.afterAll(async ({ browser }) => {
  const page = await browser.newPage();
  const grafanaHelper = new GrafanaHelper(page);
  const api = new Api(page.request);

  await api.alertingApi.removeAllAlertRules();
  await api.alertingApi.setEmptyReceiverIntegrations([]);

  for (const userId of createdUserIds.splice(0)) await grafanaHelper.deleteUser(userId);

  await page.close();
});

pmmTest(
  'PMM-T1482 PMM-T1494 + PMM-T1495 - Verify fired alert in Pager Duty and Webhook @ia',
  async ({ alertingPage, api, page }) => {
    await expect
      .poll(async () => (await api.alertingApi.getAlerts()).length, {
        intervals: [Timeouts.FIVE_SECONDS],
        timeout: Timeouts.TWO_MINUTES,
      })
      .toBeGreaterThanOrEqual(1);
    await page.goto(alertingPage.url);

    for (const header of ['State', 'Name', 'Node', 'Service', 'Triggered at']) {
      await expect(alertingPage.builders.columnHeader(header)).toBeVisible({ timeout: Timeouts.TEN_SECONDS });
    }

    await expect(alertingPage.builders.alertRow(ruleName)).toHaveCount(1);
    await api.alertingApi.setEmptyReceiverIntegrations([webhook]);
    await expect
      .poll(() => (fs.existsSync(alertFile) ? fs.readFileSync(alertFile, 'utf8') : ''), {
        intervals: [Timeouts.FIVE_SECONDS],
        timeout: Timeouts.FIVE_MINUTES,
      })
      .toContain(ruleName);
  },
);

pmmTest(
  'PMM-T1997 - verify viewer can not silence alert @ia',
  async ({ alertingPage, api, grafanaHelper, page }) => {
    await grafanaHelper.authorize(viewer.username, viewer.password);
    await expect
      .poll(async () => (await api.alertingApi.getAlerts()).length, {
        intervals: [Timeouts.FIVE_SECONDS],
        timeout: Timeouts.TWO_MINUTES,
      })
      .toBeGreaterThanOrEqual(1);
    await page.goto(alertingPage.url);
    await expect(alertingPage.builders.alertRow(ruleName)).toBeVisible({ timeout: Timeouts.TWENTY_SECONDS });
    await expect(alertingPage.builders.alertRow(ruleName)).toHaveCount(1);
    await alertingPage.builders.rowActions(ruleName).click();
    await expect(alertingPage.buttons.viewAlertRule).toBeVisible();
    await expect(alertingPage.buttons.silence).toBeHidden();
    await expect(alertingPage.buttons.editAlertRule).toBeHidden();
  },
);

pmmTest(
  'PMM-T1998 - verify editor is able to silence and unsilence alert @ia',
  async ({ alertingPage, api, grafanaHelper, page }) => {
    await grafanaHelper.authorize(editor.username, editor.password);
    await expect
      .poll(async () => (await api.alertingApi.getAlerts()).length, {
        intervals: [Timeouts.FIVE_SECONDS],
        timeout: Timeouts.TWO_MINUTES,
      })
      .toBeGreaterThanOrEqual(1);
    await page.goto(alertingPage.url);
    await expect(alertingPage.builders.alertRow(ruleName)).toBeVisible({ timeout: Timeouts.TEN_SECONDS });
    await expect(alertingPage.builders.stateCell(ruleName)).toContainText('Firing');

    await pmmTest.step('Silence the alert', async () => {
      await alertingPage.silenceAlert(ruleName);
      await expect(alertingPage.messages.popUp).toContainText('Silence created', {
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await page.goto(alertingPage.url);
      await expect(alertingPage.builders.alertRow(ruleName)).toBeVisible({ timeout: Timeouts.TEN_SECONDS });
      await expect(alertingPage.builders.stateCell(ruleName)).toContainText('Silenced');
    });

    await pmmTest.step('Unsilence the alert', async () => {
      await api.alertingApi.deleteActiveSilences();
      await page.goto(alertingPage.url);
      await expect(alertingPage.builders.alertRow(ruleName)).toBeVisible({ timeout: Timeouts.TEN_SECONDS });
      await expect(alertingPage.builders.stateCell(ruleName)).toContainText('Firing');
    });
  },
);

pmmTest(
  'PMM-T1496 + PMM-T1497 - Verify it is possible to silence and unsilence alert @ia',
  async ({ alertingPage, api, page }) => {
    await expect
      .poll(async () => (await api.alertingApi.getAlerts()).length, {
        intervals: [Timeouts.FIVE_SECONDS],
        timeout: Timeouts.TWO_MINUTES,
      })
      .toBeGreaterThanOrEqual(1);
    await page.goto(alertingPage.url);
    await expect(alertingPage.builders.alertRow(ruleName)).toBeVisible({ timeout: Timeouts.TEN_SECONDS });
    await expect(alertingPage.builders.stateCell(ruleName)).toContainText('Firing');

    await pmmTest.step('Silence the alert', async () => {
      await alertingPage.silenceAlert(ruleName);
      await expect(alertingPage.messages.popUp).toContainText('Silence created', {
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await page.goto(alertingPage.url);
      await expect(alertingPage.builders.alertRow(ruleName)).toBeVisible({ timeout: Timeouts.TEN_SECONDS });
      await expect(alertingPage.builders.stateCell(ruleName)).toContainText('Silenced');
    });

    await pmmTest.step('Unsilence the alert', async () => {
      await api.alertingApi.deleteActiveSilences();
      await page.goto(alertingPage.url);
      await expect(alertingPage.builders.alertRow(ruleName)).toBeVisible({ timeout: Timeouts.TEN_SECONDS });
      await expect(alertingPage.builders.stateCell(ruleName)).toContainText('Firing');
    });
  },
);

pmmTest(
  'PMM-T1498 - Verify firing alerts disappear when the condition is fixed @ia',
  async ({ alertingPage, page }) => {
    await page.goto(alertingPage.url);
    await expect(alertingPage.builders.alertRow(ruleName)).toBeVisible();

    await pmmTest.step('Raise the rule threshold above the current value', async () => {
      await alertingPage.builders.rowActions(ruleName).click();
      await alertingPage.buttons.editAlertRule.click();
      await expect(alertingPage.inputs.ruleExpression).toBeVisible({ timeout: Timeouts.TWENTY_SECONDS });
      await alertingPage.inputs.ruleExpression.fill('$A > 10');
      await alertingPage.buttons.saveRule.click();
    });

    await page.goto(alertingPage.url);
    await expect(alertingPage.builders.stateCell(ruleName)).toHaveText('Normal', {
      timeout: Timeouts.TWO_MINUTES,
    });
  },
);

pmmTest(
  'PMM-T659 - Verify alerts are deleted after deleting rules @ia',
  async ({ alertingPage, api, page }) => {
    await api.alertingApi.removeAllAlertRules();
    await page.goto(alertingPage.url);
    await alertingPage.filterByState('Firing');
    await expect(alertingPage.elements.noAlerts).toBeVisible({ timeout: Timeouts.TWENTY_SECONDS });
  },
);

pmmTest('PMM-T564 - Verify fired alert severity colors @ia', async ({ alertingPage, api, page }) => {
  const severities = Object.entries(AlertSeverity);

  await api.alertingApi.removeAllAlertRules();

  const folderUid = await api.grafanaApi.getFolderUid('PostgreSQL');

  for (const [, severity] of severities) {
    await api.alertingApi.createRuleFromTemplate({ ...postgresqlRule, folderUid, name: severity, severity });
  }

  await expect
    .poll(async () => (await api.alertingApi.getAlerts()).length, {
      intervals: [Timeouts.FIVE_SECONDS],
      timeout: Timeouts.TWO_MINUTES,
    })
    .toBeGreaterThanOrEqual(severities.length);
  await page.goto(alertingPage.url);

  for (const [, severity] of severities) {
    const band = severityBands[severity];

    await expect(alertingPage.builders.alertRow(severity)).toBeVisible({ timeout: Timeouts.TWENTY_SECONDS });
    await expect(alertingPage.builders.stateCell(severity)).toContainText('Firing', {
      timeout: Timeouts.TEN_SECONDS,
    });
    await expect(alertingPage.builders.severityBadge(severity, band)).toHaveText(band);
  }
});

pmmTest('PMM-T1467 - Verify empty Fired alerts list @fb-alerting', async ({ alertingPage, api, page }) => {
  await api.alertingApi.removeAllAlertRules();
  await page.goto(alertingPage.url);
  await alertingPage.filterByState('Firing');
  await expect(alertingPage.elements.noAlerts).toBeVisible({ timeout: Timeouts.TEN_SECONDS });
});

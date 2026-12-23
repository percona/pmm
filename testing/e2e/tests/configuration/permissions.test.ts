import QanApi from '@api/qan.api';
import pmmTest from '@fixtures/pmmTest';
import apiEndpoints from '@helpers/apiEndpoints';
import { frameworkServices, mongo, mysql } from '@helpers/frameworkServices.helper';
import GrafanaHelper from '@helpers/grafana.helper';
import { Timeouts } from '@helpers/timeouts';
import { SettingsResponse } from '@interfaces/settings';
import { expect } from '@playwright/test';
import { isDeepStrictEqual } from 'node:util';

pmmTest.describe.configure({ mode: 'default' });

const password = 'Password-123';
const users = { editor: 'test_editor', viewer: 'test_viewer' } as const;
const noAccess = 'Insufficient access permissions.';
const createdUserIds: number[] = [];

pmmTest.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  const grafanaHelper = new GrafanaHelper(page);
  const viewer = await grafanaHelper.findOrCreateUser(users.viewer, password);
  const editor = await grafanaHelper.findOrCreateUser(users.editor, password);

  for (const { created, id } of [viewer, editor]) {
    if (created) createdUserIds.push(id);
  }

  await grafanaHelper.setRole(editor.id, 'Editor');
  await page.close();
});

pmmTest.afterAll(async ({ browser }) => {
  const page = await browser.newPage();
  const grafanaHelper = new GrafanaHelper(page);

  for (const userId of createdUserIds.splice(0)) {
    expect.soft((await grafanaHelper.deleteUser(userId)).status(), `Delete user ${userId}`).toEqual(200);
  }

  await page.close();
});

pmmTest(
  'PMM-T682 - Verify backup locations access for user with viewer role [critical] @grafana-pr',
  async ({ api, grafanaHelper, page, scheduledBackupsPage, storageLocationsPage }) => {
    await api.settingsApi.enableBackupManagement();
    await grafanaHelper.authorize(users.viewer, password);
    await page.goto(storageLocationsPage.url);
    await expect(scheduledBackupsPage.elements.unauthorized).toBeVisible({
      timeout: Timeouts.THIRTY_SECONDS,
    });
    await expect(scheduledBackupsPage.elements.unauthorized).toContainText(noAccess);
  },
);

const grafanaPages = new Set(['addInstancePage']);

for (const role of ['viewer', 'editor'] as const) {
  for (const target of ['addInstancePage', 'settingsPage', 'nodesPage', 'servicesPage'] as const) {
    pmmTest(
      `PMM-T824 - Verify ${role} users do not see Inventory, Settings, Remote Instances Page @permissions-nightly @gssapi-nightly${grafanaPages.has(target) ? ' @grafana-pr' : ''} | ${target}`,
      async ({ addInstancePage, grafanaHelper, nodesPage, page, servicesPage, settingsPage }) => {
        const { elements, url } = { addInstancePage, nodesPage, servicesPage, settingsPage }[target];

        await grafanaHelper.authorize(users[role], password);
        await page.goto(url);
        await expect(elements.unauthorized).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
        await expect(elements.unauthorized).toContainText(noAccess);
      },
    );
  }
}

const accessDenied = 'Access denied';
const ptSummaryText = { editor: 'System Summary Report', viewer: accessDenied } as const;

for (const role of ['editor', 'viewer'] as const) {
  pmmTest(
    `PMM-T334 + PMM-T420 + PMM-T1726 - Verify Home dashboard and the pt-summary with viewer or editor role @permissions-nightly @gssapi-nightly @grafana-pr | ${users[role]}`,
    async ({ dashboard, grafanaHelper, page }) => {
      await grafanaHelper.authorize(users[role], password);

      await pmmTest.step('Verify the Home dashboard panels are displayed', async () => {
        await page.goto(dashboard.home.url);

        for (const panel of ['Monitored Nodes', 'Monitored DB Services']) {
          await expect(dashboard.builders.panelByExactName(panel)).toBeVisible({
            timeout: Timeouts.THIRTY_SECONDS,
          });
        }
      });

      await pmmTest.step('Verify the pt-summary panel on the Node Summary dashboard', async () => {
        await page.goto(dashboard.os.nodeSummary.url);
        await dashboard.loadAllPanels();
        await expect(dashboard.elements.summaryFingerprint).toContainText(ptSummaryText[role], {
          timeout: Timeouts.ONE_MINUTE,
        });
        await expect(dashboard.elements.summaryFingerprint).toBeVisible();
      });
    },
  );
}

pmmTest.describe(() => {
  const serviceAccountIds: number[] = [];

  pmmTest.afterEach(async ({ api }) => {
    for (const id of serviceAccountIds.splice(0)) await api.grafanaApi.deleteServiceAccount(id);
  });

  pmmTest(
    'PMM-T2982 - Verify a Viewer cannot start the Percona Toolkit summaries through the API @lbac',
    async ({ api, postgresqlHelper }) => {
      const mysqlService = await api.inventoryApi.getServiceDetailsByRegex(frameworkServices.ps.serviceRegex);
      const summaries = [
        ['pt_mysql_summary', mysqlService],
        [
          'pt_mongodb_summary',
          await api.inventoryApi.getServiceDetailsByRegex(frameworkServices.psmdb.serviceRegex),
        ],
        [
          'pt_postgres_summary',
          await api.inventoryApi.getServiceDetailsByRegex(frameworkServices.pdpgsql.serviceRegex),
        ],
      ] as const;
      const token = await api.grafanaApi.createServiceAccountToken(
        `pmm_t2982_viewer_${Date.now()}`,
        'Viewer',
      );

      serviceAccountIds.push(token.id);

      const startedAt = postgresqlHelper.query(
        'pmm-server',
        "SELECT now() AT TIME ZONE 'UTC'",
        'pmm-managed',
      );

      expect(startedAt, 'The PMM Server database time').toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}/);

      for (const [credential, headers] of [
        ['Viewer user', GrafanaHelper.getAuthHeader(users.viewer, password)],
        ['Viewer service account token', { Authorization: `Bearer ${token.key}` }],
      ] as const) {
        await pmmTest.step(`The ${credential} is refused the system and database summaries`, async () => {
          for (const path of [
            apiEndpoints.actions.startNodeAction,
            '/v1/actions%3AstartNodeAction',
            '/v1//actions:startNodeAction',
          ]) {
            const { body, status, text } = await api.actionsApi.startNodeSummary(
              headers,
              mysqlService.node_id,
              path,
            );

            expect({ message: body.message, status }, `${path}: ${text}`).toEqual({
              message: accessDenied,
              status: 403,
            });
          }

          for (const [action, { service_id }] of summaries) {
            const { body, status, text } = await api.actionsApi.startServiceSummary(
              headers,
              action,
              service_id,
            );

            expect({ message: body.message, status }, `${action}: ${text}`).toEqual({
              message: accessDenied,
              status: 403,
            });
          }
        });
      }

      expect(
        postgresqlHelper.query(
          'pmm-server',
          `SELECT count(*) FROM action_results WHERE created_at >= '${startedAt}'`,
          'pmm-managed',
        ),
        'A refused request must start no action',
      ).toEqual('0');
    },
  );

  const onlyAccessDenied = new RegExp(`^${accessDenied}$`);
  const summaryAccess = {
    editor: { key: 'PMM-T2984', status: 200, verify: 'an Editor sees the Percona Toolkit reports' },
    viewer: { key: 'PMM-T2983', status: 403, verify: 'a Viewer sees Access denied' },
  } as const;

  for (const role of ['viewer', 'editor'] as const) {
    const { key, status, verify } = summaryAccess[role];
    const title = `${key} - Verify ${verify} in the System Summary and Service Summary panels @lbac | ${role}`;

    pmmTest(`${title} Node Summary`, async ({ api, dashboard, grafanaHelper, urlHelper }) => {
      const { systemSummaryReport, url } = dashboard.os.nodeSummary;
      const { node_id, node_name } = await api.inventoryApi.getServiceDetailsByRegex(
        frameworkServices.ps.serviceRegex,
      );
      const expected = {
        editor: [systemSummaryReport.hostname(node_name), systemSummaryReport.heading],
        viewer: [onlyAccessDenied],
      }[role];

      await grafanaHelper.authorize(users[role], password);
      expect(
        await dashboard.openSystemSummary(
          urlHelper.buildUrlWithParameters(url, { from: 'now-5m', nodeName: node_name, to: 'now' }),
          node_id,
        ),
      ).toEqual(status);

      for (const text of expected) {
        await expect(dashboard.elements.summaryFingerprint).toContainText(text, {
          timeout: Timeouts.ONE_MINUTE,
        });
      }

      await expect(dashboard.messages.errorAlert).toBeHidden();
    });

    for (const panel of ['MySQL', 'MongoDB', 'PostgreSQL'] as const) {
      pmmTest(`${title} ${panel}`, async ({ api, dashboard, grafanaHelper, urlHelper }) => {
        const { mongo, mysql, postgresql } = dashboard;
        const { heading, service, url } = {
          MongoDB: {
            heading: mongo.instanceSummary.serviceSummaryReport.instancesHeading,
            service: frameworkServices.psmdb,
            url: mongo.instanceSummary.url,
          },
          MySQL: {
            heading: mysql.mysqlInstanceSummary.serviceSummaryReport.heading,
            service: frameworkServices.ps,
            url: mysql.mysqlInstanceSummary.url,
          },
          PostgreSQL: {
            heading: postgresql.postgresqlInstanceSummary.serviceSummaryReport.portAndDataDirectoryHeading,
            service: frameworkServices.pdpgsql,
            url: postgresql.postgresqlInstanceSummary.url,
          },
        }[panel];
        const { service_id, service_name } = await api.inventoryApi.getServiceDetailsByRegex(
          service.serviceRegex,
        );

        await grafanaHelper.authorize(users[role], password);
        expect(
          await dashboard.openServiceSummary(
            urlHelper.buildUrlWithParameters(url, { from: 'now-5m', serviceName: service_name, to: 'now' }),
            service_id,
          ),
        ).toEqual(status);
        await expect(dashboard.elements.summaryFingerprint).toContainText(
          { editor: heading, viewer: onlyAccessDenied }[role],
          { timeout: Timeouts.ONE_MINUTE },
        );
        await expect(dashboard.messages.errorAlert).toBeHidden();
      });
    }
  }

  pmmTest(
    'PMM-T2984 - Verify an Editor service account token starts the system summary and reads it @lbac',
    async ({ api, dashboard }) => {
      const { node_id } = await api.inventoryApi.getServiceDetailsByRegex(frameworkServices.ps.serviceRegex);
      const token = await api.grafanaApi.createServiceAccountToken(
        `pmm_t2984_editor_${Date.now()}`,
        'Editor',
      );

      serviceAccountIds.push(token.id);

      const headers = { Authorization: `Bearer ${token.key}` };
      const { body, status, text } = await api.actionsApi.startNodeSummary(headers, node_id);

      expect(status, text).toEqual(200);
      expect(body.action_id, text).toMatch(/^[\da-f]{8}-[\da-f]{4}-[\da-f]{4}-[\da-f]{4}-[\da-f]{12}$/);

      const { error, output } = await api.actionsApi.waitForResult(headers, body.action_id ?? '');

      expect(error ?? '', 'The system summary must finish without an error').toEqual('');
      expect(output ?? '', 'The system summary must hold the report').toContain(
        dashboard.os.nodeSummary.systemSummaryReport.heading,
      );
    },
  );
});

pmmTest.describe(() => {
  const login = 'pmm_t2986_user';
  let userId = 0;

  pmmTest.beforeEach(async ({ grafanaHelper }) => {
    ({ id: userId } = await grafanaHelper.findOrCreateUser(login, password));
    await grafanaHelper.setRole(userId, 'Editor');
  });

  pmmTest.afterEach(async ({ grafanaHelper }) => {
    if (userId) {
      expect((await grafanaHelper.deleteUser(userId)).status(), `Delete user ${login}`).toEqual(200);
    }
  });

  pmmTest(
    "PMM-T2986 - Verify the summary panels follow a user's role change @lbac",
    async ({ api, dashboard, grafanaHelper, page, urlHelper }) => {
      const { nodeSummary } = dashboard.os;
      const { mysqlInstanceSummary } = dashboard.mysql;
      const mysqlService = await api.inventoryApi.getServiceDetailsByRegex(frameworkServices.ps.serviceRegex);
      const nodeSummaryUrl = urlHelper.buildUrlWithParameters(nodeSummary.url, {
        from: 'now-5m',
        nodeName: mysqlService.node_name,
        to: 'now',
      });
      const mysqlSummaryUrl = urlHelper.buildUrlWithParameters(mysqlInstanceSummary.url, {
        from: 'now-5m',
        serviceName: mysqlService.service_name,
        to: 'now',
      });
      let roleChangedAt = 0;

      await grafanaHelper.authorize(login, password);

      await pmmTest.step('As an Editor, the user sees the system summary', async () => {
        expect(await dashboard.openSystemSummary(nodeSummaryUrl, mysqlService.node_id)).toEqual(200);
        await expect(dashboard.elements.summaryFingerprint).toContainText(
          nodeSummary.systemSummaryReport.hostname(mysqlService.node_name),
          { timeout: Timeouts.ONE_MINUTE },
        );
        await expect(dashboard.elements.summaryFingerprint).toContainText(
          nodeSummary.systemSummaryReport.heading,
        );
      });

      await pmmTest.step('Demoted to Viewer, the user is denied the MySQL summary at once', async () => {
        await grafanaHelper.setRole(userId, 'Viewer');
        roleChangedAt = Date.now();
        expect(await dashboard.openServiceSummary(mysqlSummaryUrl, mysqlService.service_id)).toEqual(403);
        await expect(dashboard.elements.summaryFingerprint).toHaveText(accessDenied);
      });

      await pmmTest.step('70 seconds after the demotion, the user is denied the system summary', async () => {
        // eslint-disable-next-line playwright/no-wait-for-timeout -- the node summary's auth check remembers a role for 60 s
        await page.waitForTimeout(
          Math.max(0, roleChangedAt + Timeouts.ONE_MINUTE + Timeouts.TEN_SECONDS - Date.now()),
        );
        expect(await dashboard.openSystemSummary(nodeSummaryUrl, mysqlService.node_id)).toEqual(403);
        await expect(dashboard.elements.summaryFingerprint).toHaveText(accessDenied);
      });

      await pmmTest.step('Promoted back to Editor, the user sees the MySQL summary at once', async () => {
        await grafanaHelper.setRole(userId, 'Editor');
        roleChangedAt = Date.now();
        expect(await dashboard.openServiceSummary(mysqlSummaryUrl, mysqlService.service_id)).toEqual(200);
        await expect(dashboard.elements.summaryFingerprint).toContainText(
          mysqlInstanceSummary.serviceSummaryReport.heading,
          { timeout: Timeouts.ONE_MINUTE },
        );
      });

      await pmmTest.step('70 seconds after the promotion, the user sees the system summary', async () => {
        // eslint-disable-next-line playwright/no-wait-for-timeout -- the node summary's auth check remembers a role for 60 s
        await page.waitForTimeout(
          Math.max(0, roleChangedAt + Timeouts.ONE_MINUTE + Timeouts.TEN_SECONDS - Date.now()),
        );
        expect(await dashboard.openSystemSummary(nodeSummaryUrl, mysqlService.node_id)).toEqual(200);
        await expect(dashboard.elements.summaryFingerprint).toContainText(
          nodeSummary.systemSummaryReport.hostname(mysqlService.node_name),
          { timeout: Timeouts.ONE_MINUTE },
        );
        await expect(dashboard.elements.summaryFingerprint).toContainText(
          nodeSummary.systemSummaryReport.heading,
        );
      });
    },
  );
});

pmmTest(
  'PMM-T2985 - Verify a Viewer can still open Explain and Tables in Query Analytics @lbac',
  async ({ api, cliHelper, credentials, grafanaHelper, postgresqlHelper, qanStoredMetrics, urlHelper }) => {
    const marker = `pmm15972_${Date.now()}`;
    const qanUrl = urlHelper.buildUrlWithParameters(qanStoredMetrics.url, { from: 'now-15m', to: 'now' });
    const mysqlService = await api.inventoryApi.getServiceDetailsByRegex(frameworkServices.ps.serviceRegex);
    const mongodbService = await api.inventoryApi.getServiceDetailsByRegex(
      frameworkServices.psmdb.serviceRegex,
    );
    const postgresqlService = await api.inventoryApi.getServiceDetailsByRegex(
      frameworkServices.pdpgsql.serviceRegex,
    );

    await pmmTest.step(
      'Seed one query on each database and wait for its example in Query Analytics',
      async () => {
        cliHelper
          .execSilent(
            mysql(
              mysqlService.node_name,
              credentials,
              `SELECT c AS ${marker} FROM sbtest.sbtest1 WHERE id = 1; SELECT SLEEP(10);`,
            ),
          )
          .assertSuccess();
        cliHelper
          .execSilent(
            mongo('rs101', credentials, `db.getSiblingDB("test").${marker}.find({ x: 1 }).toArray()`),
          )
          .assertSuccess();
        postgresqlHelper.query(
          postgresqlService.node_name,
          'SELECT * FROM students WHERE student_id = 1',
          'postgres',
          'school',
        );

        for (const [{ service_name }, search] of [
          [mysqlService, marker],
          [mongodbService, marker],
          [postgresqlService, 'SELECT * FROM students WHERE student_id'],
        ] as const) {
          await expect(async () => {
            const [queryId] = await api.qanApi.getQueryIds(service_name, search, QanApi.period(1));

            expect(queryId, `A query matching "${search}" on ${service_name}`).toBeTruthy();
            expect(
              (await api.qanApi.getExample(undefined, queryId, QanApi.period(1))).body.query_examples ?? [],
              `An example of "${search}" on ${service_name}`,
            ).not.toHaveLength(0);
          }).toPass({ intervals: [Timeouts.TEN_SECONDS], timeout: Timeouts.FIVE_MINUTES });
        }
      },
    );

    await grafanaHelper.authorize(users.viewer, password);

    await pmmTest.step('MySQL: only the seeded query is listed', async () => {
      await qanStoredMetrics.searchFilteredByService(qanUrl, mysqlService.service_name, marker);
      await expect(qanStoredMetrics.elements.workloadRows).toHaveCount(1);
    });

    await pmmTest.step('MySQL: Explain shows the classic and JSON plans of sbtest1', async () => {
      await qanStoredMetrics.selectRow(1);
      await qanStoredMetrics.openDetailsTab('Explain');
      await expect(qanStoredMetrics.builders.classicExplainCell('sbtest1')).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(qanStoredMetrics.elements.jsonExplain).toContainText('"table_name":"sbtest1"', {
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(qanStoredMetrics.elements.classicExplainError).toBeHidden();
      await expect(qanStoredMetrics.elements.explainError).toBeHidden();
    });

    await pmmTest.step('MySQL: Tables shows the definition, status and indexes of sbtest1', async () => {
      await qanStoredMetrics.openDetailsTab('Tables');
      await expect(qanStoredMetrics.elements.codeBlock).toContainText('CREATE TABLE `sbtest1`', {
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(qanStoredMetrics.builders.detailsTableCell('Engine', 'sbtest1')).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });

      for (const index of ['PRIMARY', 'k_1']) {
        await expect(qanStoredMetrics.builders.detailsTableCell('Key_name', index)).toBeVisible({
          timeout: Timeouts.THIRTY_SECONDS,
        });
      }

      await expect(qanStoredMetrics.messages.errorAlert).toBeHidden();
    });

    await pmmTest.step('MongoDB: only the seeded find is listed', async () => {
      await qanStoredMetrics.searchFilteredByService(qanUrl, mongodbService.service_name, marker);
      await expect(qanStoredMetrics.elements.workloadRows).toHaveCount(1);
    });

    await pmmTest.step('MongoDB: Explain shows the JSON plan of the seeded find', async () => {
      await qanStoredMetrics.selectRow(1);
      await qanStoredMetrics.openDetailsTab('Explain');
      await expect(qanStoredMetrics.elements.jsonExplain).toContainText(`"namespace":"test.${marker}"`, {
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(qanStoredMetrics.elements.explainError).toBeHidden();
    });

    await pmmTest.step('PostgreSQL: the seeded query is listed', async () => {
      await qanStoredMetrics.searchFilteredByService(
        qanUrl,
        postgresqlService.service_name,
        'students WHERE student_id',
      );
      await expect(qanStoredMetrics.builders.queryRowQueryText(1)).toContainText(
        'SELECT * FROM students WHERE student_id',
      );
    });

    await pmmTest.step('PostgreSQL: Tables shows the definition and indexes of public.students', async () => {
      await qanStoredMetrics.selectRow(1);
      await qanStoredMetrics.openDetailsTab('Tables');
      await expect(qanStoredMetrics.elements.codeBlock).toContainText('Table "public.students"', {
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(qanStoredMetrics.elements.codeBlock).toContainText('student_id');
      await expect(qanStoredMetrics.builders.detailsTableCell('indexname', 'students_pkey')).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(qanStoredMetrics.messages.errorAlert).toBeHidden();
    });
  },
);

for (const role of ['viewer', 'editor'] as const) {
  pmmTest(
    `PMM-T1987 - Verify viewer/editor users can get settings/readonly @fb-settings | ${users[role]}`,
    async ({ api, request }) => {
      const response = await request.get(apiEndpoints.server.readonlySettings, {
        headers: GrafanaHelper.getAuthHeader(users[role], password),
      });

      expect(response.status()).toEqual(200);

      const { settings } = (await response.json()) as SettingsResponse;
      const { settings: expected } = await api.settingsApi.getSettings();

      for (const key of [
        'updates_enabled',
        'telemetry_enabled',
        'advisor_enabled',
        'pmm_public_address',
        'backup_management_enabled',
        'azurediscover_enabled',
        'enable_access_control',
      ] as const) {
        expect(settings[key], `Readonly ${key} must match the admin settings`).toBe(expected[key]);
      }
    },
  );
}

pmmTest.describe(() => {
  let before: SettingsResponse['settings'];

  pmmTest.beforeEach(async ({ api }) => {
    ({ settings: before } = await api.settingsApi.getSettings());
  });

  pmmTest.afterEach(async ({ api }) => {
    const { settings: after } = await api.settingsApi.getSettings();

    if (isDeepStrictEqual(after, before)) return;

    await api.settingsApi.changeSettings({
      enable_advisor: before.advisor_enabled,
      enable_alerting: before.alerting_enabled,
      enable_telemetry: before.telemetry_enabled ?? false,
    });
  });

  for (const role of ['viewer', 'editor'] as const) {
    pmmTest(
      `PMM-T2398 - Verify viewer/editor users cannot update settings @fb-settings | ${users[role]}`,
      async ({ api }) => {
        const response = await api.settingsApi.putSettings(
          { enable_advisor: false, enable_alerting: false, enable_telemetry: false, updates_enabled: false },
          GrafanaHelper.getAuthHeader(users[role], password),
        );

        expect(response.status()).toEqual(403);
      },
    );
  }
});

pmmTest(
  'PMM-T1991 - verify viewer can only view rule templates @fb-alerting @grafana-pr',
  async ({ alertTemplatesPage, createAlertRulePage, grafanaHelper }) => {
    await grafanaHelper.authorize(users.viewer, password);

    await pmmTest.step(
      'The templates page lists templates without add, create rule or edit actions',
      async () => {
        await alertTemplatesPage.open();
        await expect(alertTemplatesPage.buttons.addTemplate).toBeHidden();
        await alertTemplatesPage.openMenu('MySQL down');
        await expect(alertTemplatesPage.buttons.createRule).toBeHidden();
        await expect(alertTemplatesPage.buttons.duplicate).toBeHidden();
        await expect(alertTemplatesPage.buttons.edit).toBeHidden();
        await expect(alertTemplatesPage.buttons.delete).toBeHidden();
      },
    );

    await pmmTest.step('The create rule form is refused', async () => {
      await createAlertRulePage.verifyNoAccess();
    });
  },
);

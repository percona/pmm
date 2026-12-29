import pmmTest from '@fixtures/pmmTest';
import MySQLHelper, { restartMariaDb } from '@helpers/mysql.helper';
import { remoteDatabasePassword, remoteMysql } from '@helpers/remoteDatabases.helper';
import { Timeouts } from '@helpers/timeouts';
import { ServiceType } from '@interfaces/inventory';
import { expect } from '@playwright/test';

const databases: MySQLHelper[] = [];
const mySqlRestores: string[] = [];
// [container, shell command] pairs that put a restarted MariaDB back as pmm-framework set it up.
const mariaDbRestores: [string, string][] = [];
const serviceIds: string[] = [];

pmmTest.beforeEach(async ({ api, grafanaHelper }) => {
  await grafanaHelper.authorize();
  await api.realTimeAnalyticsApi.stopAllSessions();
});

// Every step runs even when an earlier one fails, so a failed stop cannot leave Performance Schema or a service changed.
pmmTest.afterEach(async ({ api, mySqlDbHelper }) => {
  const failures: string[] = [];

  const attempt = async (step: string, cleanup: () => Promise<unknown>) => {
    try {
      await cleanup();
    } catch (error) {
      failures.push(`${step}: ${error}`);
    }
  };

  await attempt('stop sessions', () => api.realTimeAnalyticsApi.stopAllSessions());

  for (const [container, setup] of mariaDbRestores.splice(0)) {
    await attempt(`restore ${container}`, () => restartMariaDb(container, setup));
  }

  for (const sql of mySqlRestores.splice(0)) await attempt(sql, () => mySqlDbHelper.query(sql));

  for (const db of databases.splice(0)) await attempt('close connections', () => db.close());

  for (const serviceId of serviceIds.splice(0)) {
    await attempt(`remove service ${serviceId}`, () => api.managementApi.removeService(serviceId));
  }

  if (failures.length > 0) throw new Error(`Cleanup failed:\n${failures.join('\n')}`);
});

pmmTest(
  'PMM-T2881 - Verify a running statement on each MySQL flavor shows in Real-Time Analytics within 5 seconds @mysql-rta',
  async ({ api, credentials, dockerHelper, page, queryAnalytics }) => {
    const { rta } = queryAnalytics;
    // The services pmm-framework connects through PMM Client; the FB RTA tests job sets up ps=8.4 and mariadb.
    const services = await api.inventoryApi.getAllServiceDetailsByRegex('^(ps|mysql|mariadb)_pmm_');
    const flavors = services.map((service) => {
      // pmm-framework names each client node after its database container.
      const db = new MySQLHelper({
        host: '127.0.0.1',
        password: credentials.perconaServer.password,
        port: dockerHelper.getPublishedPort(service.node_name, 3_306),
        username: 'root',
      });

      databases.push(db);

      return {
        db,
        serviceId: service.service_id,
        serviceName: service.service_name,
        sessionName: service.cluster || service.service_name,
      };
    });
    const mariaDb = flavors.find(({ serviceName }) => serviceName.startsWith('mariadb_pmm_'));

    if (!mariaDb) {
      throw new Error('pmm-framework set up no MariaDB service; the FB RTA job runs --database mariadb');
    }

    expect(flavors.length, 'pmm-framework set up a MySQL service besides MariaDB').toBeGreaterThan(1);

    await pmmTest.step('Open the Real-Time tab of Query Analytics', async () => {
      await page.goto(queryAnalytics.url);
      await queryAnalytics.switchTab(queryAnalytics.tabNames.realTime);

      await expect(rta.inputs.clusterService).toBeVisible();
      await expect(queryAnalytics.buttons.startSessionButton).toBeVisible();
    });

    await pmmTest.step(
      'Open Cluster/Service and verify every MySQL flavor is listed under MySQL',
      async () => {
        await rta.inputs.clusterService.click();

        await expect(rta.builders.technologyGroupHeader('MongoDB')).toBeVisible();

        for (const { serviceId } of flavors) {
          await expect(rta.builders.serviceOptionInGroup('MySQL', serviceId)).toBeVisible();
        }
      },
    );

    await pmmTest.step(
      'Start a session for every MySQL service and open them from the sessions list',
      async () => {
        const [first, ...others] = flavors;

        await queryAnalytics.startSessionFromSelection(flavors.map(({ serviceId }) => serviceId));

        for (const { sessionName } of flavors) {
          await expect(rta.builders.sessionRow(sessionName)).toBeVisible();
        }

        await queryAnalytics.openSessionFromList(
          first.sessionName,
          others.map(({ serviceId }) => serviceId),
        );
      },
    );

    await pmmTest.step(
      'Verify each labelled statement is listed within 5 seconds with its host',
      async () => {
        await rta.setQueryTextFilter('rta-flavor-');

        for (const { db, serviceName } of flavors) {
          const queryLabel = `rta-flavor-${serviceName}`;

          void db.simulateLongRunningQuery({ delayMs: Timeouts.THIRTY_SECONDS, queryLabel });

          await expect(rta.builders.rowByQueryText(queryLabel)).toBeVisible({
            timeout: Timeouts.FIVE_SECONDS,
          });
          await expect(rta.builders.hostForQueryByText(queryLabel)).toHaveText(serviceName);
        }
      },
    );

    await pmmTest.step('Verify a running MySQL session is listed for each service', async () => {
      await rta.buttons.allSessions.click();

      await expect(rta.elements.sessionRows).toHaveCount(flavors.length);

      for (const { sessionName } of flavors) {
        await expect(rta.builders.technologyForSession(sessionName)).toHaveText('MySQL');
        await expect(rta.builders.sessionStatus(sessionName)).toHaveText(/^Running for /);
      }
    });

    // pmm-framework turns MariaDB's statements consumer on; its transaction and metadata lock switches stay off.
    await pmmTest.step('Verify the MariaDB session warns only about the switches still off', async () => {
      const { serviceName, sessionName } = mariaDb;

      await rta.builders.sessionExpandButton(sessionName).click();
      await rta.builders.sessionStatusMessage(serviceName).hover();

      await expect(rta.elements.sessionStatusMessageTooltip).toContainText(
        rta.expectedTexts.sessionWarningsIntro,
      );
      await expect(rta.elements.sessionStatusMessageTooltip).toContainText(
        'The events_transactions_current consumer and the transaction instrument are disabled',
      );
      await expect(rta.elements.sessionStatusMessageTooltip).not.toContainText(
        rta.expectedTexts.statementsConsumerDisabled,
      );
    });

    await rta.stopAllSessions();
  },
);

pmmTest(
  'PMM-T2882 - Verify Real-Time Analytics explains why it cannot start for a MySQL server with Performance Schema off @mysql-rta',
  async ({ agentsPage, api, page, queryAnalytics }) => {
    const { rta } = queryAnalytics;
    // pmm-framework's MariaDB: no other test here depends on its Performance Schema.
    const mariaDb = await api.inventoryApi.getServiceDetailsByRegex('^mariadb_pmm_');
    const { node_name: container, service_id: serviceId, service_name: serviceName } = mariaDb;
    const sessionName = mariaDb.cluster || serviceName;
    const overrideFile = '/etc/my.cnf.d/zz-rta-qa-no-performance-schema.cnf';

    await pmmTest.step('Restart MariaDB with Performance Schema off', async () => {
      mariaDbRestores.push([container, `rm -f ${overrideFile}`]);
      await restartMariaDb(container, `printf '[mysqld]\\nperformance_schema=OFF\\n' > ${overrideFile}`);
    });

    await pmmTest.step('Start a session for the service and verify the view says why it failed', async () => {
      await page.goto(queryAnalytics.url);
      await queryAnalytics.switchTab(queryAnalytics.tabNames.realTime);
      await rta.inputs.clusterService.click();
      await queryAnalytics.startSessionFromSelection([serviceId]);

      await expect(rta.builders.sessionRow(sessionName)).toBeVisible();

      await queryAnalytics.openSessionFromList(sessionName);

      await expect(rta.elements.realTimeTableRow).toHaveText(
        rta.expectedTexts.sessionError(serviceName, rta.expectedTexts.performanceSchemaDisabled),
        { timeout: Timeouts.THIRTY_SECONDS },
      );
    });

    await pmmTest.step('Verify the session shows Error with a warning icon and the same reason', async () => {
      await rta.buttons.allSessions.click();
      await rta.builders.sessionExpandButton(sessionName).click();

      await expect(rta.builders.sessionStatus(serviceName)).toHaveText('Error');
      await expect(rta.builders.sessionStatusIcon(serviceName)).toBeVisible();

      await rta.builders.sessionStatusMessage(serviceName).hover();

      await expect(rta.elements.sessionStatusMessageTooltip).toHaveText(
        rta.expectedTexts.performanceSchemaDisabled,
      );
    });

    await pmmTest.step('Verify the MySQL exporter of the service keeps running', async () => {
      await page.goto(agentsPage.serviceAgentsUrl(serviceId));

      await expect(agentsPage.builders.agentStatus('MySQL exporter')).toHaveText('Running');
    });
  },
);

pmmTest(
  'PMM-T2883 - Verify MySQL statement details that MySQL does not measure show as Unavailable and the session says why @mysql-rta',
  async ({ api, mySqlDbHelper, page, queryAnalytics }) => {
    const { rta } = queryAnalytics;
    // Its own label per run: a retry would otherwise also list the previous run's statement.
    const queryLabel = `rta-mysql-unmeasured-${Date.now()}`;
    const percona84 = await api.inventoryApi.getServiceDetailsByRegex('^ps_pmm_8_4_');
    const consumerState = (enabled: string) =>
      `UPDATE performance_schema.setup_consumers SET ENABLED='${enabled}' WHERE NAME='events_statements_current'`;

    await pmmTest.step('Turn the events_statements_current consumer off', async () => {
      const [{ ENABLED }] = await mySqlDbHelper.query(
        "SELECT ENABLED FROM performance_schema.setup_consumers WHERE NAME='events_statements_current'",
      );

      mySqlRestores.push(consumerState(ENABLED));
      await mySqlDbHelper.query(consumerState('NO'));
    });

    await pmmTest.step('Start a session for Percona Server 8.4', async () => {
      await page.goto(queryAnalytics.url);
      await queryAnalytics.switchTab(queryAnalytics.tabNames.realTime);
      await rta.inputs.clusterService.click();

      const sessionName = percona84.cluster || percona84.service_name;

      await queryAnalytics.startSessionFromSelection([percona84.service_id]);

      await expect(rta.builders.sessionRow(sessionName)).toBeVisible();

      await queryAnalytics.openSessionFromList(sessionName);
    });

    await pmmTest.step('Verify the statement is listed with an elapsed time in whole seconds', async () => {
      await rta.setQueryTextFilter(queryLabel);

      void mySqlDbHelper.simulateLongRunningQuery({ delayMs: Timeouts.THIRTY_SECONDS, queryLabel });

      await expect(rta.builders.elapsedTimeForQueryByText(queryLabel)).toHaveText(/^\d\.000 s$/, {
        timeout: Timeouts.TEN_SECONDS,
      });
    });

    await pmmTest.step('Verify the details MySQL does not measure show as Unavailable', async () => {
      await rta.builders.rowByQueryText(queryLabel).click();

      for (const value of [
        rta.elements.detailsRowsExamined,
        rta.elements.detailsRowsSent,
        rta.elements.detailsFullScan,
        rta.elements.detailsLockTime,
      ]) {
        await expect(value).toHaveText(rta.expectedTexts.unavailable);
      }
    });

    // A cluster's row sums up its services; the service's own row, under it, carries the status message.
    await pmmTest.step(
      'Verify the session status explains what is not collected and how to enable it',
      async () => {
        await rta.buttons.closeDetailsPane.click();
        await rta.buttons.allSessions.click();
        await rta.builders.sessionExpandButton(percona84.cluster).click();
        await rta.builders.sessionStatusMessage(percona84.service_name).hover();

        await expect(rta.elements.sessionStatusMessageTooltip).toContainText(
          rta.expectedTexts.sessionWarningsIntro,
        );
        await expect(rta.elements.sessionStatusMessageTooltip).toContainText(
          rta.expectedTexts.statementsConsumerDisabled,
        );
        await expect(rta.elements.sessionStatusMessageTooltip).toContainText(
          rta.expectedTexts.consumerRemedy('events_statements_current'),
        );
      },
    );

    await pmmTest.step('Turn the consumer on, restart the session and verify it has no warning', async () => {
      await mySqlDbHelper.query(consumerState('YES'));
      await page.mouse.move(0, 0);
      await rta.builders.sessionStopButton(percona84.cluster).click();
      await rta.buttons.confirmStopSession.click();

      // With no session left, the Real-Time tab is back on the selection page.
      await expect(page).toHaveURL(queryAnalytics.rtaSelectionUrl);
      // eslint-disable-next-line playwright/no-wait-for-timeout -- a start before pmm-agent reports the stop (about 1.5 s) is lost: pmm-managed writes its stale disabled agent row back
      await page.waitForTimeout(Timeouts.THREE_SECONDS);
      await rta.inputs.clusterService.click();
      await rta.selectServiceOptions([percona84.service_id]);
      await queryAnalytics.buttons.startSessionButton.click();

      await expect(rta.builders.sessionRow(percona84.cluster)).toBeVisible();

      await rta.builders.sessionExpandButton(percona84.cluster).click();

      // A restarted agent can stay Down for about 16 s before it reports Running.
      await expect(rta.builders.sessionStatus(percona84.service_name)).toHaveText(/^Running for /, {
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(rta.builders.sessionStatusMessage(percona84.service_name)).toHaveCount(0, {
        timeout: Timeouts.FIFTEEN_SECONDS,
      });
    });

    await pmmTest.step('Run the statement again and verify its details are measured', async () => {
      // Its own label: the first run's row can stay listed for up to a minute after it ends.
      const measuredLabel = `${queryLabel}-measured`;

      await rta.builders.sessionLink(percona84.service_name).click();
      await rta.setQueryTextFilter(measuredLabel);

      void mySqlDbHelper.simulateLongRunningQuery({
        delayMs: Timeouts.THIRTY_SECONDS,
        queryLabel: measuredLabel,
      });
      await rta.builders.rowByQueryText(measuredLabel).click({ timeout: Timeouts.TEN_SECONDS });

      await expect(rta.elements.detailsRowsExamined).toHaveText(/^\d+$/);
      await expect(rta.elements.detailsRowsSent).toHaveText(/^\d+$/);
      await expect(rta.elements.detailsFullScan).toHaveText(/^(Yes|No)$/);
      await expect(rta.elements.detailsLockTime).toHaveText(/^\d+(\.\d+)? ms$/);
    });
  },
);

pmmTest(
  'PMM-T2884 - Verify the Lock time of a running MySQL statement is shown in milliseconds @mysql-rta',
  async ({ api, mySqlDbHelper, page, queryAnalytics }) => {
    const { rta } = queryAnalytics;
    const queryLabel = 'rta-mysql-lock-time';
    const percona84 = await api.inventoryApi.getServiceDetailsByRegex('^ps_pmm_8_4_');

    await pmmTest.step('Open the live query table of a Percona Server 8.4 session', async () => {
      const response = await api.realTimeAnalyticsApi.startRealTimeAnalytics(percona84.service_id);

      expect(response.status(), await response.text()).toEqual(200);

      await page.goto(rta.getUrlWithServices([percona84.service_id]));
      await rta.setQueryTextFilter(queryLabel);
    });

    await pmmTest.step('Make the labelled statement wait 3 seconds for a row lock', async () => {
      await mySqlDbHelper.simulateLockTime(queryLabel, Timeouts.THREE_SECONDS);

      await expect(rta.builders.rowByQueryText(queryLabel)).toBeVisible();
    });

    const lockTimeMs = await pmmTest.step(
      'Verify the Details tab shows a Lock time of 2 to 5 seconds',
      async () => {
        // The row is read once the collector has seen the statement after it took the lock.
        await expect(rta.builders.blockedChipForQuery(queryLabel)).toHaveCount(0, {
          timeout: Timeouts.TEN_SECONDS,
        });
        await rta.builders.rowByQueryText(queryLabel).click();

        await expect(rta.elements.detailsLockTime).toHaveText(/^\d+(\.\d+)? ms$/);

        const lockTime = Number.parseFloat(await rta.elements.detailsLockTime.innerText());

        expect(lockTime).toBeGreaterThanOrEqual(2_000);
        expect(lockTime).toBeLessThanOrEqual(5_000);

        return lockTime;
      },
    );

    await pmmTest.step('Verify the raw lock latency in picoseconds matches the Lock time', async () => {
      await rta.buttons.detailsRawDataTab.click();

      await expect
        .poll(async () => {
          const { lock_latency } = JSON.parse(await rta.elements.detailsRawData.innerText()) as {
            lock_latency: number;
          };

          return Number((lock_latency / 1e9).toFixed(3));
        })
        .toEqual(lockTimeMs);
    });
  },
);

pmmTest(
  'PMM-T2885 - Verify a MySQL statement cut short by MySQL is marked Truncated with a tooltip naming the setting to raise @mysql-rta',
  async ({ api, dockerHelper, mySqlDbHelper, page, queryAnalytics, remoteDatabasesHelper }) => {
    const { rta } = queryAnalytics;
    const endMarker = 'rta-end-marker';
    const trailingValues = ['x'.repeat(1_900), endMarker];
    const percona84 = await api.inventoryApi.getServiceDetailsByRegex('^ps_pmm_8_4_');
    const { longSqlText } = await remoteDatabasesHelper.add({
      longSqlText: remoteMysql(
        '--publish 127.0.0.1::3306 mysql:8.4 --performance-schema-max-sql-text-length=4096',
      ),
    });
    const longSqlTextDb = new MySQLHelper({
      password: remoteDatabasePassword,
      port: dockerHelper.getPublishedPort(longSqlText.name, 3_306),
      username: 'root',
    });

    databases.push(longSqlTextDb);

    await pmmTest.step('Open the live query table of both services', async () => {
      for (const serviceId of [percona84.service_id, longSqlText.serviceId]) {
        const response = await api.realTimeAnalyticsApi.startRealTimeAnalytics(serviceId);

        expect(response.status(), await response.text()).toEqual(200);
      }

      await page.goto(rta.getUrlWithServices([percona84.service_id, longSqlText.serviceId]));
      await rta.setQueryTextFilter('rta-mysql-');
    });

    await pmmTest.step(
      'Verify a 2,000-byte statement on the default server is marked Truncated',
      async () => {
        void mySqlDbHelper.simulateLongRunningQuery({
          delayMs: Timeouts.THIRTY_SECONDS,
          queryLabel: 'rta-mysql-truncated',
          trailingValues,
        });

        await expect(rta.builders.truncatedChipForQuery('rta-mysql-truncated')).toHaveText('Truncated', {
          timeout: Timeouts.TEN_SECONDS,
        });

        await rta.builders.truncatedChipForQuery('rta-mysql-truncated').hover();

        await expect(rta.elements.tooltip).toHaveText(rta.expectedTexts.truncatedTooltip);
      },
    );

    await pmmTest.step(
      'Verify the details show the Truncated label and a statement cut before its end',
      async () => {
        await rta.builders.rowByQueryText('rta-mysql-truncated').click();

        await expect(rta.elements.detailsTruncatedChip).toHaveText('Truncated');
        await expect(rta.elements.detailsQueryText).toContainText('rta-mysql-truncated');
        await expect(rta.elements.detailsQueryText).not.toContainText(endMarker);

        await rta.buttons.closeDetailsPane.click();
      },
    );

    await pmmTest.step('Verify a short statement has no Truncated label', async () => {
      void mySqlDbHelper.simulateLongRunningQuery({
        delayMs: Timeouts.THIRTY_SECONDS,
        queryLabel: 'rta-mysql-short',
      });

      await expect(rta.builders.rowByQueryText('rta-mysql-short')).toBeVisible({
        timeout: Timeouts.TEN_SECONDS,
      });
      await expect(rta.builders.truncatedChipForQuery('rta-mysql-short')).toHaveCount(0);
    });

    await pmmTest.step(
      'Verify the same statement on a server with a raised limit is shown whole',
      async () => {
        void longSqlTextDb.simulateLongRunningQuery({
          delayMs: Timeouts.THIRTY_SECONDS,
          queryLabel: 'rta-mysql-not-truncated',
          trailingValues,
        });

        await expect(rta.builders.rowByQueryText('rta-mysql-not-truncated')).toBeVisible({
          timeout: Timeouts.TEN_SECONDS,
        });
        await expect(rta.builders.truncatedChipForQuery('rta-mysql-not-truncated')).toHaveCount(0);

        await rta.builders.rowByQueryText('rta-mysql-not-truncated').click();

        await expect(rta.elements.detailsTruncatedChip).toHaveCount(0);
        await expect(rta.elements.detailsQueryText).toContainText(`'${endMarker}'`);
      },
    );
  },
);

pmmTest(
  "PMM-T2886 - Verify Query Analytics keeps a MySQL service's queries but not Real-Time Analytics' own polling @mysql-rta",
  async ({
    agentsPage,
    api,
    cliHelper,
    credentials,
    mySqlDbHelper,
    page,
    qanStoredMetrics,
    queryAnalytics,
    urlHelper,
  }) => {
    const { rta } = queryAnalytics;
    const queryLabel = 'rta-qan-independent';
    const slowLogServiceName = 'rta-qan-slowlog';
    const perfSchema = await api.inventoryApi.getServiceDetailsByRegex('^ps_pmm_8_4_');
    const [settings] = await mySqlDbHelper.query(
      'SELECT @@GLOBAL.slow_query_log AS slowQueryLog, @@GLOBAL.long_query_time AS longQueryTime',
    );

    mySqlRestores.push(
      `SET GLOBAL slow_query_log = ${settings.slowQueryLog}, GLOBAL long_query_time = ${settings.longQueryTime}`,
    );
    await mySqlDbHelper.query('SET GLOBAL slow_query_log = ON, GLOBAL long_query_time = 0');

    const slowLog = await pmmTest.step('Add a slow log service on the same Percona Server', async () => {
      cliHelper.removeService(perfSchema.node_name, ServiceType.mysql, slowLogServiceName);
      cliHelper
        .execute(
          `docker exec ${perfSchema.node_name} pmm-admin add mysql --query-source=slowlog --username=${credentials.perconaServer.username} --password=${credentials.perconaServer.password} --host=127.0.0.1 --port=3306 ${slowLogServiceName}`,
        )
        .assertSuccess();

      const service = await api.inventoryApi.getServiceDetailsByRegex(`^${slowLogServiceName}$`);

      serviceIds.push(service.service_id);

      return service;
    });

    await pmmTest.step('Start a session for both services', async () => {
      await page.goto(queryAnalytics.url);
      await queryAnalytics.switchTab(queryAnalytics.tabNames.realTime);
      await rta.inputs.clusterService.click();

      const sessionNames = [perfSchema, slowLog].map(({ cluster, service_name }) => cluster || service_name);

      await queryAnalytics.startSessionFromSelection(
        [perfSchema, slowLog].map((service) => service.service_id),
      );

      for (const sessionName of sessionNames) {
        await expect(rta.builders.sessionRow(sessionName)).toBeVisible();
      }

      await queryAnalytics.openSessionFromList(sessionNames[0], [slowLog.service_id]);
    });

    // Query Analytics stores a minute per bucket: from the next minute on, every SLEEP example is this test's.
    const windowStart = Math.ceil(Date.now() / Timeouts.ONE_MINUTE) * Timeouts.ONE_MINUTE;

    await pmmTest.step('Run the labelled statement four times and verify both services list it', async () => {
      await rta.setQueryTextFilter(queryLabel);
      // eslint-disable-next-line playwright/no-wait-for-timeout -- the examples checked below must come from this test's own minutes
      await page.waitForTimeout(windowStart - Date.now());

      // One connection: Performance Schema drops a closed connection's statement history, and the example with it.
      const connection = await mySqlDbHelper.connect();

      for (let run = 1; run <= 4; run++) {
        const statement = connection.query('SELECT ?, SLEEP(5)', [queryLabel]);

        for (const { service_name } of [perfSchema, slowLog]) {
          await expect(rta.builders.rowByQueryTextAndHost(queryLabel, service_name)).toBeVisible({
            timeout: Timeouts.FIVE_SECONDS,
          });
        }

        await statement;
      }
    });

    await pmmTest.step(
      'After 3 minutes, verify Stored metrics has no Real-Time Analytics polling query',
      async () => {
        // eslint-disable-next-line playwright/no-wait-for-timeout -- an absent query means something only after two collection windows
        await page.waitForTimeout(3 * Timeouts.ONE_MINUTE);
        await qanStoredMetrics.openAndWaitForReport(
          urlHelper.buildUrlWithParameters(qanStoredMetrics.url, {
            from: 'now-15m',
            search: 'pmm_agent_rta',
            to: 'now',
          }),
        );

        await expect(qanStoredMetrics.inputs.search).toHaveValue('pmm_agent_rta');
        await expect(qanStoredMetrics.elements.noData).toBeVisible();
      },
    );

    for (const { service_name } of [perfSchema, slowLog]) {
      await pmmTest.step(`Verify the labelled statement is stored for ${service_name}`, async () => {
        await qanStoredMetrics.openQueryDetails(
          urlHelper.buildUrlWithParameters(qanStoredMetrics.url, {
            from: String(windowStart),
            search: 'sleep',
            serviceName: service_name,
            to: 'now',
          }),
        );
        await qanStoredMetrics.openExamplesTab();

        await expect(qanStoredMetrics.elements.codeBlock).toContainText([queryLabel]);
      });
    }

    await pmmTest.step('Stop both sessions from All sessions', async () => {
      await page.goto(queryAnalytics.rtaSessionsUrl);
      await rta.stopAllSessions();

      for (const { cluster, service_name } of [perfSchema, slowLog]) {
        await expect(rta.builders.sessionRow(cluster || service_name)).toHaveCount(0);
      }
    });

    for (const [service, qanAgent] of [
      [perfSchema, 'QAN MySQL Performance Schema agent'],
      [slowLog, 'QAN MySQL Slow Query Log agent'],
    ] as const) {
      await pmmTest.step(`Verify the agents of ${service.service_name} keep running`, async () => {
        await page.goto(agentsPage.serviceAgentsUrl(service.service_id));

        await expect(agentsPage.builders.agentStatus(qanAgent)).toHaveText('Running');
        await expect(agentsPage.builders.agentStatus('MySQL exporter')).toHaveText('Running');
      });
    }
  },
);

pmmTest(
  'PMM-T2887 - Verify MongoDB and MySQL sessions run side by side and each overview shows only its own technology @mysql-rta',
  async ({ api, mongoDbHelper, mySqlDbHelper, page, queryAnalytics }) => {
    const { rta } = queryAnalytics;
    const queryLabel = 'rta-side-by-side';
    const mongoDb = await api.inventoryApi.getServiceDetailsByRegex('^rs101_');
    const mySql = await api.inventoryApi.getServiceDetailsByRegex('^ps_pmm_8_4_');
    const mongoDbSession = mongoDb.cluster || mongoDb.service_name;
    const mySqlSession = mySql.cluster || mySql.service_name;

    await pmmTest.step('Start rs101 and Percona Server 8.4 and verify both sessions are listed', async () => {
      await page.goto(queryAnalytics.url);
      await queryAnalytics.switchTab(queryAnalytics.tabNames.realTime);
      await rta.inputs.clusterService.click();
      await rta.selectServiceOptions([mongoDb.service_id, mySql.service_id]);
      await queryAnalytics.buttons.startSessionButton.click();

      await expect(rta.elements.sessionRows).toHaveCount(2);
      await expect(rta.builders.technologyForSession(mongoDbSession)).toHaveText('MongoDB');
      await expect(rta.builders.technologyForSession(mySqlSession)).toHaveText('MySQL');

      // A new session reads Unspecified until its agent reports, and the list polls every 5 seconds.
      for (const sessionName of [mongoDbSession, mySqlSession]) {
        await expect(rta.builders.sessionStatus(sessionName)).toHaveText(/^Running for /, {
          timeout: Timeouts.THIRTY_SECONDS,
        });
      }
    });

    void mongoDbHelper.simulateLongRunningQuery({ delayMs: Timeouts.THIRTY_SECONDS, queryLabel });
    void mySqlDbHelper.simulateLongRunningQuery({ delayMs: Timeouts.THIRTY_SECONDS, queryLabel });

    await pmmTest.step(
      'Open the MySQL session and verify only the MySQL statement and toggles show',
      async () => {
        await rta.builders.sessionLink(mySqlSession).click();
        await rta.setQueryTextFilter(queryLabel);

        await expect(rta.builders.hostForQueryByText(queryLabel)).toHaveText(mySql.service_name, {
          timeout: Timeouts.TEN_SECONDS,
        });
        await expect(rta.toggles.hideBeginCommit).toBeVisible();
        await expect(rta.toggles.blockedOnly).toBeVisible();
      },
    );

    await pmmTest.step('Verify rs101 cannot be added to the MySQL view', async () => {
      await rta.inputs.clusterService.click();

      await expect(rta.builders.serviceOption(mongoDb.service_id)).toHaveAttribute('aria-disabled', 'true');

      await page.keyboard.press('Escape');
    });

    await pmmTest.step('Open the rs101 session and verify only the MongoDB operation shows', async () => {
      await rta.buttons.allSessions.click();
      await rta.builders.sessionLink(mongoDbSession).click();
      await rta.setQueryTextFilter(queryLabel);

      await expect(rta.builders.hostForQueryByText(queryLabel)).toHaveText(mongoDb.service_name, {
        timeout: Timeouts.TEN_SECONDS,
      });
      await expect(rta.toggles.hideBeginCommit).toHaveCount(0);
      await expect(rta.toggles.blockedOnly).toHaveCount(0);
    });

    await rta.buttons.allSessions.click();
    await rta.stopAllSessions();
  },
);

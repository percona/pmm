import pmmTest from '@fixtures/pmmTest';
import { CleanupStep, runCleanups } from '@helpers/cleanup.helper';
import { remotePostgresql } from '@helpers/remoteDatabases.helper';
import { Timeouts } from '@helpers/timeouts';
import { ServiceType } from '@interfaces/inventory';
import { expect } from '@playwright/test';

const pdpgsqlService = '^pdpgsql_pmm_\\d+_1_\\d+$';
const cleanups: CleanupStep[] = [];
const containers: string[] = [];
const nodeNames: string[] = [];
const serviceIds: string[] = [];

pmmTest.beforeEach(async ({ api, grafanaHelper }) => {
  await grafanaHelper.authorize();
  await api.realTimeAnalyticsApi.stopAllSessions();
});

pmmTest.afterEach(async ({ api, cliHelper, postgresqlHelper }) => {
  await runCleanups([
    ['stop sessions', () => api.realTimeAnalyticsApi.stopAllSessions()],
    ['close psql sessions', () => postgresqlHelper.closeSessions()],
    ...serviceIds
      .splice(0)
      .map((id): CleanupStep => [`remove service ${id}`, () => api.managementApi.removeService(id)]),
    ...nodeNames
      .splice(0)
      .map((name): CleanupStep => [`remove node ${name}`, () => api.inventoryApi.removeNodesByName([name])]),
    ...containers
      .splice(0)
      .map((name): CleanupStep => [`remove ${name}`, () => cliHelper.removeContainer(name)]),
    ...cleanups.splice(0),
  ]);
});

pmmTest(
  'PMM-T2949 - Verify PostgreSQL services can be picked in Real-Time Analytics and their running queries show within 5 seconds @postgresql-rta',
  async ({ agentsPage, api, cliHelper, page, postgresqlHelper, queryAnalytics }) => {
    const { rta } = queryAnalytics;
    const queryLabel = 'rta-pg-latency';
    const patroniCluster = 'pdpgsql_patroni_cluster';
    const tcp = await api.inventoryApi.getServiceDetailsByRegex(pdpgsqlService);
    const socket = await api.inventoryApi.getServiceDetailsByRegex(`^socket_${tcp.service_name}$`);
    const pmmServerDatabase = await api.inventoryApi.getServiceDetailsByRegex('^pmm-server-postgresql$');
    const postgresql = await api.inventoryApi.getServicesByType(ServiceType.postgresql);
    const standalone = postgresql.filter(({ cluster }) => !cluster).map(({ service_name }) => service_name);
    const patroni = postgresql
      .filter(({ cluster }) => cluster === patroniCluster)
      .map(({ service_name }) => service_name);

    expect(patroni, 'pmm-framework set up a three-node Patroni cluster').toHaveLength(3);

    await pmmTest.step('Open the Real-Time tab of Query Analytics', async () => {
      await page.goto(queryAnalytics.url);
      await queryAnalytics.switchTab(queryAnalytics.tabNames.realTime);

      await expect(rta.inputs.clusterService).toBeVisible();
      await expect(queryAnalytics.buttons.startSessionButton).toBeVisible();
      await expect(queryAnalytics.elements.rtaAvailability).toBeVisible();
    });

    await pmmTest.step(
      'Verify the PostgreSQL group lists the standalone services, then the Patroni cluster over its services',
      async () => {
        await rta.inputs.clusterService.click();

        await expect(rta.builders.serviceOptionsInGroup('PostgreSQL')).toHaveCount(
          standalone.length + 1 + patroni.length,
        );

        const options = await rta.builders.serviceOptionsInGroup('PostgreSQL').allTextContents();

        expect(options.slice(0, standalone.length).toSorted(), 'the standalone services come first').toEqual(
          standalone.toSorted(),
        );
        expect(options.slice(standalone.length), 'the cluster row heads its own services').toEqual([
          patroniCluster,
          ...patroni.toSorted(),
        ]);
        await expect(rta.builders.serviceOption(pmmServerDatabase.service_id)).toHaveCount(0);
      },
    );

    await pmmTest.step('Start a session for the TCP and the socket service of the instance', async () => {
      await queryAnalytics.startSessionFromSelection([tcp.service_id, socket.service_id]);

      await expect(queryAnalytics.messages.rtaSessionStarted).toBeVisible();
      await expect(page).toHaveURL(/\/rta\/(sessions|overview)/);
    });

    await pmmTest.step('Open the TCP service from the sessions list and add the socket service', async () => {
      await page.goto(queryAnalytics.rtaSessionsUrl);
      await queryAnalytics.openSessionFromList(tcp.service_name, [socket.service_id]);

      await expect(rta.inputs.realTimeServiceInput).toContainText(`${tcp.service_name}+1`);

      await rta.elements.selectedServicesCount.hover();

      await expect(rta.elements.tooltip).toHaveText(`${tcp.service_name}, ${socket.service_name}`);
    });

    await pmmTest.step('Run a labelled query and verify both services list it within 5 seconds', async () => {
      const session = await postgresqlHelper.openSession(tcp.node_name);

      await rta.setQueryTextFilter(queryLabel);
      void session.run(`SELECT pg_sleep(60) /* ${queryLabel} */;`);

      await expect
        .poll(
          () =>
            Promise.all([
              rta.builders.rowByQueryText(queryLabel).count(),
              ...[tcp, socket].map(({ service_name }) =>
                rta.builders.rowByQueryTextAndHost(queryLabel, service_name).count(),
              ),
            ]),
          {
            message: 'rows in total, then rows of the TCP and the socket service',
            timeout: Timeouts.FIVE_SECONDS,
          },
        )
        .toEqual([2, 1, 1]);
    });

    await pmmTest.step('Verify both sessions are listed as running PostgreSQL sessions', async () => {
      await rta.buttons.allSessions.click();

      for (const { service_name } of [tcp, socket]) {
        await expect(rta.builders.technologyForSession(service_name)).toHaveText('PostgreSQL');
        await expect(rta.builders.sessionStatus(service_name)).toHaveText(rta.expectedTexts.runningFor, {
          timeout: Timeouts.THIRTY_SECONDS,
        });
      }
    });

    await pmmTest.step(
      'Verify Inventory lists a running Real-Time Analytics agent for the TCP service',
      async () => {
        await page.goto(agentsPage.serviceAgentsUrl(tcp.service_id));

        await expect(agentsPage.builders.agentStatus('Real-Time Analytics PostgreSQL agent')).toHaveText(
          'Running',
        );
      },
    );

    await pmmTest.step(
      'Verify pmm-admin lists a running rta_postgresql_agent for both services',
      async () => {
        for (const { service_id } of [tcp, socket]) {
          expect(cliHelper.getPmmAdminServiceAgents(tcp.node_name, service_id)).toContainEqual(
            expect.objectContaining({ agent_type: 'AGENT_TYPE_RTA_POSTGRESQL_AGENT', status: 'RUNNING' }),
          );
        }
      },
    );

    await pmmTest.step("Verify the API refuses a session for PMM Server's own database", async () => {
      const response = await api.realTimeAnalyticsApi.startRealTimeAnalytics(pmmServerDatabase.service_id);

      expect(response.status()).toBe(400);
      expect(await response.json()).toMatchObject({
        code: 3,
        message: rta.expectedTexts.pmmServerDatabase(pmmServerDatabase.service_id),
      });
    });

    await pmmTest.step(
      'Open the Real-Time tab again and verify only the two sessions are listed',
      async () => {
        await page.goto(queryAnalytics.url);
        await queryAnalytics.switchTab(queryAnalytics.tabNames.realTime);

        await expect(rta.elements.sessionRows).toHaveCount(2);

        for (const { service_name } of [tcp, socket]) {
          await expect(rta.builders.sessionRow(service_name)).toBeVisible();
        }
      },
    );

    await pmmTest.step('Stop all sessions', async () => {
      await rta.stopAllSessions();

      await expect(page).toHaveURL(queryAnalytics.rtaSelectionUrl);
    });
  },
);

pmmTest(
  'PMM-T2950 - Verify Real-Time Analytics shows which session blocks a PostgreSQL query on a row, table or advisory lock @postgresql-rta',
  async ({ api, page, postgresqlHelper, queryAnalytics }) => {
    const { rta } = queryAnalytics;
    const table = 'rta_qa_t2950';
    const rowLabel = 'rta-pg-row';
    const ddlLabel = 'rta-pg-ddl';
    const advisoryLabel = 'rta-pg-advisory';
    const updateRow = `UPDATE ${table} SET v = v + 1 WHERE id = 1 /* ${rowLabel} */;`;
    const takeAdvisoryLock = `SELECT pg_advisory_lock(42) /* ${advisoryLabel} */;`;
    const rowUpdates: Promise<string>[] = [];
    const ddlStatements: Promise<string>[] = [];
    const pdpgsql = await api.inventoryApi.getServiceDetailsByRegex(pdpgsqlService);

    postgresqlHelper.createTable(pdpgsql.node_name, table);
    cleanups.push([`drop ${table}`, () => postgresqlHelper.dropTable(pdpgsql.node_name, table)]);

    const a = await postgresqlHelper.openSession(pdpgsql.node_name);
    const b = await postgresqlHelper.openSession(pdpgsql.node_name);
    const c = await postgresqlHelper.openSession(pdpgsql.node_name);

    await pmmTest.step('Open the live table of a session for the TCP service', async () => {
      const response = await api.realTimeAnalyticsApi.startRealTimeAnalytics(pdpgsql.service_id);

      expect(response.status(), await response.text()).toBe(200);

      await page.goto(rta.getUrlWithServices([pdpgsql.service_id]));

      await expect(rta.elements.realTimeTable).toBeVisible();
    });

    await pmmTest.step(
      'Update row 1 in an open transaction of A, then the same row in B and in C',
      async () => {
        expect(await a.run('BEGIN;')).toBe('BEGIN');
        expect(await a.run(updateRow)).toBe('UPDATE 1');

        for (const session of [b, c]) {
          rowUpdates.push(session.run(updateRow));
          await postgresqlHelper.waitForLock(session);
        }
      },
    );

    await pmmTest.step('Filter by the label and verify A is listed idle in its transaction', async () => {
      await rta.setQueryTextFilter(rowLabel);

      for (const { pid } of [a, b, c]) {
        await expect(rta.builders.rowByOperation(pid, rowLabel)).toBeVisible();
      }

      await expect(rta.builders.idleInTransactionChip(a.pid, rowLabel)).toHaveText('idle in transaction');
    });

    await pmmTest.step("Verify A's elapsed time is the growing age of its transaction", async () => {
      await expect
        .poll(() => rta.getElapsedTimeForOperation(a.pid, rowLabel), {
          message: "A's transaction is over 30 seconds old",
          timeout: Timeouts.ONE_MINUTE,
        })
        .toBeGreaterThan(30);

      const elapsed = await rta.getElapsedTimeForOperation(a.pid, rowLabel);

      await expect
        .poll(() => rta.getElapsedTimeForOperation(a.pid, rowLabel), {
          message: "A's elapsed time keeps growing",
          timeout: Timeouts.TEN_SECONDS,
        })
        .toBeGreaterThan(elapsed);
    });

    await pmmTest.step('Verify B and C are blocked by A', async () => {
      for (const { pid } of [b, c]) {
        await expect(rta.builders.blockedChipForOperation(pid, rowLabel)).toHaveText(
          rta.expectedTexts.blockedBy(a.pid),
        );
      }
    });

    const queryId = await pmmTest.step(
      "Open C's details and verify A blocks it with B queued ahead",
      async () => {
        await rta.builders.rowByOperation(c.pid, rowLabel).click();

        await expect(rta.elements.blockedByHeading).toHaveText(rta.expectedTexts.blockedBy(a.pid));
        await expect(rta.elements.blockerQuery).toHaveText(updateRow);
        await expect(rta.builders.blockedByFact('Blocker state')).toHaveText(
          rta.expectedTexts.idleInTransactionFor,
        );
        await expect(rta.builders.blockedByPanelText(rta.expectedTexts.queuedAhead)).toBeVisible();
        await expect(rta.builders.blockedByPanelText(String(b.pid))).toBeVisible();
        await expect(
          rta.builders.blockedByPanelText(rta.expectedTexts.releasedByCommitOrRollback(a.pid)),
        ).toBeVisible();
        await expect(rta.elements.detailsQueryId).toHaveText(/^-?\d+$/);

        return rta.elements.detailsQueryId.innerText();
      },
    );

    await pmmTest.step('Close the details and verify Blocked only keeps B and C', async () => {
      await rta.buttons.closeDetailsPane.click();
      await rta.toggles.blockedOnly.click();

      await expect(rta.toggles.blockedOnly).toHaveText(rta.expectedTexts.blockedOnly(2));
      await expect(rta.elements.realTimeTableRow).toHaveCount(2);

      for (const { pid } of [b, c]) {
        await expect(rta.builders.rowByOperation(pid, rowLabel)).toBeVisible();
      }
    });

    await pmmTest.step('Pause, export, and verify the CSV names A as the blocker of B and C', async () => {
      await rta.buttons.pauseRealTimeAnalytics.click();

      const { fileName, rows } = await rta.exportQueries();

      expect(fileName).toMatch(rta.expectedTexts.postgresqlExportFileName);

      for (const { pid } of [b, c]) {
        expect(
          rows.find(({ operation_id }) => operation_id === String(pid)),
          `exported row of ${pid}`,
        ).toMatchObject({
          blocking_conn_id: String(a.pid),
          blocking_query: updateRow,
          pg_query_id: rta.expectedTexts.csvQueryId(queryId),
        });
      }
    });

    await pmmTest.step('Resume, show every statement, roll back A and verify B and C finish', async () => {
      await rta.buttons.resumeRealTimeAnalytics.click();
      await rta.toggles.blockedOnly.click();

      await expect(rta.toggles.blockedOnlySwitch).toBeChecked({ checked: false });
      expect(await a.run('ROLLBACK;')).toBe('ROLLBACK');
      expect(await Promise.all(rowUpdates)).toEqual(['UPDATE 1', 'UPDATE 1']);
    });

    await pmmTest.step(
      'Read the table in a transaction of A, then alter it in B and read row 5 in C',
      async () => {
        expect(await a.run('BEGIN;')).toBe('BEGIN');
        expect(await a.run(`SELECT count(*) FROM ${table} /* ${ddlLabel} */;`)).toBe('1000');

        for (const [session, sql] of [
          [b, `ALTER TABLE ${table} ADD COLUMN c int /* ${ddlLabel} */;`],
          [c, `SELECT * FROM ${table} WHERE id = 5 /* ${ddlLabel} */;`],
        ] as const) {
          ddlStatements.push(session.run(sql));
          await postgresqlHelper.waitForLock(session);
        }
      },
    );

    await pmmTest.step('Verify B and C are blocked by A, and C waits to open the table', async () => {
      await rta.setQueryTextFilter(ddlLabel);

      for (const { pid } of [b, c]) {
        await expect(rta.builders.blockedChipForOperation(pid, ddlLabel)).toHaveText(
          rta.expectedTexts.blockedBy(a.pid),
        );
      }

      await rta.builders.rowByOperation(c.pid, ddlLabel).click();

      await expect(rta.builders.blockedByPanelText(rta.expectedTexts.queuedAhead)).toBeVisible();
      await expect(rta.builders.blockedByPanelText(String(b.pid))).toBeVisible();
      await expect(rta.elements.detailsWaitEvent).toHaveText('Lock: relation');
      await expect(rta.elements.detailsQueryId).toHaveText(rta.expectedTexts.unavailable);
    });

    await pmmTest.step(
      'Close the details, roll back A and verify B alters the table and C reads row 5',
      async () => {
        await rta.buttons.closeDetailsPane.click();

        expect(await a.run('ROLLBACK;')).toBe('ROLLBACK');
        expect(await Promise.all(ddlStatements)).toEqual(['ALTER TABLE', '5|0|']);
      },
    );

    await pmmTest.step('Take advisory lock 42 in A, then in B', async () => {
      expect(await a.run(takeAdvisoryLock)).toBe('');

      void b.run(takeAdvisoryLock);
      await postgresqlHelper.waitForLock(b);
    });

    await pmmTest.step('Verify only B is listed, blocked by the idle A', async () => {
      await rta.setQueryTextFilter(advisoryLabel);

      await expect(rta.builders.blockedChipForOperation(b.pid, advisoryLabel)).toHaveText(
        rta.expectedTexts.blockedBy(a.pid),
      );
      await expect(rta.elements.realTimeTableRow).toHaveCount(1);
    });

    await pmmTest.step("Open B's details and verify they explain the session-level lock of A", async () => {
      await rta.builders.rowByOperation(b.pid, advisoryLabel).click();

      await expect(rta.builders.blockedByFact('Blocker state')).toHaveText('idle');
      await expect(rta.elements.detailsWaitEvent).toHaveText('Lock: advisory');
      await expect(
        rta.builders.blockedByPanelText(rta.expectedTexts.releasedByAdvisoryUnlock(a.pid)),
      ).toBeVisible();
    });
  },
);

pmmTest(
  'PMM-T2951 - Verify Real-Time Analytics shows PostgreSQL session details, one row per parallel query and a Truncated label on cut-off queries @postgresql-rta',
  async ({ api, page, postgresqlHelper, queryAnalytics }) => {
    const { rta } = queryAnalytics;
    const table = 'rta_qa_t2951';
    const detailsLabel = 'rta-pg-details';
    const parallelLabel = 'rta_pg_parallel';
    const longLabel = 'rta-pg-long';
    const shortLabel = 'rta-pg-short';
    const pdpgsql = await api.inventoryApi.getServiceDetailsByRegex(pdpgsqlService);

    postgresqlHelper.createTable(pdpgsql.node_name, table);
    cleanups.push([`drop ${table}`, () => postgresqlHelper.dropTable(pdpgsql.node_name, table)]);

    const details = await postgresqlHelper.openSession(pdpgsql.node_name);
    const parallel = await postgresqlHelper.openSession(pdpgsql.node_name);
    const long = await postgresqlHelper.openSession(pdpgsql.node_name);
    const short = await postgresqlHelper.openSession(pdpgsql.node_name);

    await pmmTest.step('Open the live table of a session for the TCP service', async () => {
      const response = await api.realTimeAnalyticsApi.startRealTimeAnalytics(pdpgsql.service_id);

      expect(response.status(), await response.text()).toBe(200);

      await page.goto(rta.getUrlWithServices([pdpgsql.service_id]));

      await expect(rta.elements.realTimeTable).toBeVisible();
    });

    await pmmTest.step(
      'Run a 60-second query 2 seconds into a transaction and look up its pid and query ID in pg_stat_activity',
      async () => {
        expect(await details.run('BEGIN;')).toBe('BEGIN');
        expect(await details.run('SELECT pg_sleep(2);')).toBe('');
        void details.run(`SELECT pg_sleep(60) /* ${detailsLabel} */;`);

        await expect
          .poll(() => postgresqlHelper.getActivity(pdpgsql.node_name, detailsLabel), {
            message: 'one backend runs the query and has a query ID',
            timeout: Timeouts.TEN_SECONDS,
          })
          .toEqual([
            expect.objectContaining({ pid: details.pid, query_id: expect.stringMatching(/^-?\d+$/) }),
          ]);
      },
    );

    const [activity] = postgresqlHelper.getActivity(pdpgsql.node_name, detailsLabel);

    expect(activity.xact_start, 'the transaction starts before the query').not.toBe(activity.query_start);

    await pmmTest.step(
      'Open the details of the query and verify what PostgreSQL reports for it',
      async () => {
        await rta.setQueryTextFilter(detailsLabel);
        await rta.builders.rowByOperation(details.pid, detailsLabel).click();

        await expect(rta.elements.detailsOperationId).toHaveText(String(details.pid));
        await expect(rta.elements.detailsState).toHaveText('active');
        await expect(rta.elements.detailsWaitEvent).toHaveText('Timeout: PgSleep');
        await expect(rta.elements.detailsClientAppName).toHaveText('psql');
        await expect(rta.elements.detailsQueryId).toHaveText(String(activity.query_id));
        await expect(rta.elements.detailsOperationStartTime).toHaveText(activity.query_start);
        await expect(rta.elements.detailsTransactionStartTime).toHaveText(activity.xact_start);
      },
    );

    await pmmTest.step('Verify the Raw data tab shows the pg_stat_activity row of the session', async () => {
      await rta.buttons.detailsRawDataTab.click();

      for (const field of [
        `"pid": ${details.pid},`,
        `"query": "SELECT pg_sleep(60) /* ${detailsLabel} */;",`,
        '"state": "active",',
        `"query_id": ${activity.query_id},`,
        '"backend_type": "client backend",',
      ]) {
        await expect(rta.elements.detailsRawData).toContainText(field);
      }
    });

    await pmmTest.step(
      'Close the details and verify the toolbar offers Blocked only but no Hide transaction control',
      async () => {
        await rta.buttons.closeDetailsPane.click();

        await expect(rta.toggles.blockedOnly).toBeVisible();
        await expect(rta.toggles.hideBeginCommit).toHaveCount(0);
      },
    );

    await pmmTest.step('Run a query with parallel workers and verify they work for its backend', async () => {
      for (const setting of [
        'max_parallel_workers_per_gather = 2',
        'parallel_setup_cost = 0',
        'parallel_tuple_cost = 0',
        'min_parallel_table_scan_size = 0',
      ]) {
        expect(await parallel.run(`SET ${setting};`)).toBe('SET');
      }

      void parallel.run(`SELECT count(*) AS ${parallelLabel} FROM ${table} WHERE pg_sleep(0.3)::text = '';`);

      await expect
        .poll(() => postgresqlHelper.getActivity(pdpgsql.node_name, parallelLabel), {
          message: 'a parallel worker runs the query for its client backend',
          timeout: Timeouts.TEN_SECONDS,
        })
        .toEqual(
          expect.arrayContaining([
            expect.objectContaining({ backend_type: 'client backend', pid: parallel.pid }),
            expect.objectContaining({ backend_type: 'parallel worker', leader_pid: parallel.pid }),
          ]),
        );
    });

    await pmmTest.step(
      'Verify the live table lists the parallel query once, as its client backend',
      async () => {
        await rta.setQueryTextFilter(parallelLabel);

        await expect(rta.builders.rowByOperation(parallel.pid, parallelLabel)).toBeVisible();
        await expect(rta.elements.realTimeTableRow).toHaveCount(1);
      },
    );

    await pmmTest.step(
      'Verify a query longer than track_activity_query_size is marked Truncated',
      async () => {
        void long.run(
          `SELECT format('SELECT pg_sleep(60) /* ${longLabel} %s */', repeat('x', 3000)) \\gexec`,
        );
        await rta.setQueryTextFilter(longLabel);

        await expect(rta.builders.truncatedChipForQuery(longLabel)).toHaveText('Truncated', {
          timeout: Timeouts.TEN_SECONDS,
        });

        await rta.builders.truncatedChipForQuery(longLabel).hover();

        await expect(rta.elements.tooltip).toHaveText(rta.expectedTexts.postgresqlTruncatedTooltip);
      },
    );

    await pmmTest.step('Verify a query well under the limit has no Truncated label', async () => {
      void short.run(`SELECT pg_sleep(60) /* ${shortLabel} */;`);
      await rta.setQueryTextFilter(shortLabel);

      await expect(rta.builders.rowByOperation(short.pid, shortLabel)).toBeVisible({
        timeout: Timeouts.TEN_SECONDS,
      });
      await expect(rta.builders.truncatedChipForQuery(shortLabel)).toHaveCount(0);
    });
  },
);

pmmTest(
  "PMM-T2952 - Verify Real-Time Analytics explains a PostgreSQL monitoring user that can't read other users' sessions or can't log in @postgresql-rta",
  async ({ api, page, postgresqlHelper, queryAnalytics }) => {
    const { rta } = queryAnalytics;
    const role = 'limited';
    const serviceName = 'pg-limited';
    const otherUserLabel = 'rta-pg-other-user';
    const ownUserLabel = 'rta-pg-own-user';
    const unfilteredLabel = 'rta-pg-unfiltered';
    const pdpgsql = await api.inventoryApi.getServiceDetailsByRegex(pdpgsqlService);

    postgresqlHelper.query(pdpgsql.node_name, `CREATE ROLE ${role} LOGIN PASSWORD '${role}';`);
    cleanups.push([
      `drop role ${role}`,
      () => postgresqlHelper.query(pdpgsql.node_name, `DROP ROLE IF EXISTS ${role};`),
    ]);

    const serviceId = postgresqlHelper.addService(
      pdpgsql.node_name,
      `--username=${role} --password=${role} --query-source=none ${serviceName} 127.0.0.1:5432`,
    );

    serviceIds.push(serviceId);

    await pmmTest.step('Start a session for the service of the role', async () => {
      await page.goto(queryAnalytics.url);
      await queryAnalytics.switchTab(queryAnalytics.tabNames.realTime);
      await rta.inputs.clusterService.click();
      await queryAnalytics.startSessionFromSelection([serviceId]);

      await expect(queryAnalytics.messages.rtaSessionStarted).toBeVisible();
    });

    await pmmTest.step(
      "Verify the live table lists the role's own query but not one of another user",
      async () => {
        const otherUser = await postgresqlHelper.openSession(pdpgsql.node_name);
        const ownUser = await postgresqlHelper.openSession(pdpgsql.node_name, {
          host: '127.0.0.1',
          password: role,
          user: role,
        });
        const unfiltered = await postgresqlHelper.openSession(pdpgsql.node_name, {
          host: '127.0.0.1',
          password: role,
          user: role,
        });

        void otherUser.run(`SELECT pg_sleep(60) /* ${otherUserLabel} */;`);
        await page.goto(rta.getUrlWithServices([serviceId]));
        void ownUser.run(`SELECT pg_sleep(60) /* ${ownUserLabel} */;`);
        void unfiltered.run(`SELECT pg_sleep(60) /* ${unfilteredLabel} */;`);
        await rta.setQueryTextFilter(ownUserLabel);

        await expect(rta.builders.rowByOperation(ownUser.pid, ownUserLabel)).toBeVisible({
          timeout: Timeouts.TEN_SECONDS,
        });
        expect(postgresqlHelper.getActivity(pdpgsql.node_name, otherUserLabel)).toEqual([
          expect.objectContaining({ pid: otherUser.pid }),
        ]);

        await expect(rta.builders.rowByOperation(unfiltered.pid, unfilteredLabel)).toHaveCount(0);

        await rta.setQueryTextFilter('');

        await expect(rta.builders.rowByOperation(unfiltered.pid, unfilteredLabel)).toBeVisible({
          timeout: Timeouts.TEN_SECONDS,
        });
        await expect(rta.builders.rowByOperation(ownUser.pid, ownUserLabel)).toBeVisible();
        await expect(rta.builders.rowsByOperation(otherUser.pid)).toHaveCount(0);
      },
    );

    await pmmTest.step('Verify the session runs with a warning that other users are not shown', async () => {
      await rta.buttons.allSessions.click();

      await expect(rta.builders.sessionStatus(serviceName)).toHaveText(rta.expectedTexts.runningFor, {
        timeout: Timeouts.THIRTY_SECONDS,
      });
      await expect(rta.builders.sessionStatusIcon(serviceName)).toBeVisible();

      await rta.builders.sessionStatusMessage(serviceName).hover();

      await expect(rta.elements.sessionStatusMessageTooltip).toContainText(
        rta.expectedTexts.sessionWarningsIntro,
      );
      await expect(rta.elements.sessionStatusMessageTooltip).toContainText(
        rta.expectedTexts.readAllStatsMissing,
      );
    });

    await pmmTest.step('Stop the session and verify the start page opens', async () => {
      await page.mouse.move(0, 0);
      await rta.builders.sessionStopButton(serviceName).click();
      await rta.buttons.confirmStopSession.click();

      await expect(page).toHaveURL(queryAnalytics.rtaSelectionUrl);
    });

    await pmmTest.step('Stop the role from logging in and start the session again', async () => {
      expect(postgresqlHelper.query(pdpgsql.node_name, `ALTER ROLE ${role} NOLOGIN;`)).toBe('ALTER ROLE');
      // eslint-disable-next-line playwright/no-wait-for-timeout -- PMM-16066: Real-Time Analytics returns a stopped session's queries for 30 s after Stop, and they would show in the restarted session's live table
      await page.waitForTimeout(Timeouts.THIRTY_SECONDS + Timeouts.FIVE_SECONDS);
      await rta.inputs.clusterService.click();
      await rta.selectServiceOptions([serviceId]);
      await queryAnalytics.buttons.startSessionButton.click();

      await expect(queryAnalytics.messages.rtaSessionStarted).toBeVisible();
    });

    await pmmTest.step('Verify the session fails and says the role cannot log in', async () => {
      await page.goto(queryAnalytics.rtaSessionsUrl);

      await expect(rta.builders.sessionStatus(serviceName)).toHaveText('Error', {
        timeout: Timeouts.THIRTY_SECONDS,
      });

      await rta.builders.sessionStatusMessage(serviceName).hover();

      await expect(rta.elements.sessionStatusMessageTooltip).toHaveText(rta.expectedTexts.cannotLogIn(role));
    });

    await pmmTest.step('Open the session and verify its live table says why it could not start', async () => {
      await page.mouse.move(0, 0);
      await rta.builders.sessionLink(serviceName).click();

      await expect(rta.elements.realTimeTableRow).toHaveText(
        rta.expectedTexts.sessionError(serviceName, rta.expectedTexts.cannotLogIn(role)),
      );
    });
  },
);

pmmTest(
  'PMM-T2953 - Verify Real-Time Analytics refuses a PostgreSQL service whose PMM Client is older than 3.12.0 @postgresql-rta',
  async ({ api, cliHelper, dockerHelper, page, postgresqlHelper, queryAnalytics }) => {
    const { rta } = queryAnalytics;
    const oldClient = 'pmm-client-3110';
    const serviceName = 'pg-old-client';
    const pdpgsql = await api.inventoryApi.getServiceDetailsByRegex(pdpgsqlService);

    containers.push(oldClient);
    nodeNames.push(oldClient);
    await dockerHelper.startPmmClient(oldClient, 'percona/pmm-client:3.11.0');

    expect(cliHelper.getPmmAdminStatusField(oldClient, 'Node name')).toBe(oldClient);
    expect(cliHelper.getPmmAdminStatusField(oldClient, 'pmm-agent version')).toBe('3.11.0');

    const serviceId = postgresqlHelper.addService(
      oldClient,
      `--username=pmm --password=pmm --query-source=none ${serviceName} ${pdpgsql.node_name}:5432`,
    );

    await pmmTest.step(
      'Verify the Cluster/Service drop-down offers pdpgsql but not the service',
      async () => {
        await page.goto(queryAnalytics.url);
        await queryAnalytics.switchTab(queryAnalytics.tabNames.realTime);
        await rta.inputs.clusterService.click();

        await expect(rta.builders.serviceOptionInGroup('PostgreSQL', pdpgsql.service_id)).toBeVisible();
        await expect(rta.builders.serviceOption(serviceId)).toHaveCount(0);
      },
    );

    await pmmTest.step(
      'Verify the API refuses a session for the service and names the version needed',
      async () => {
        const response = await api.realTimeAnalyticsApi.startRealTimeAnalytics(serviceId);

        expect(response.status()).toBe(400);
        expect(await response.json()).toMatchObject({
          code: 9,
          message: rta.expectedTexts.oldPmmAgent(serviceName, serviceId, '3.11.0'),
        });
      },
    );

    await pmmTest.step('Reload and verify the start page opens', async () => {
      await page.reload();

      await expect(page).toHaveURL(queryAnalytics.rtaSelectionUrl);
      await expect(queryAnalytics.buttons.startSessionButton).toBeVisible();
    });
  },
);

pmmTest(
  "PMM-T2954 - Verify Query Analytics keeps PostgreSQL queries but not Real-Time Analytics' own polling, with pg_stat_monitor and pg_stat_statements @postgresql-rta",
  async ({ agentsPage, api, page, postgresqlHelper, qanStoredMetrics, queryAnalytics, urlHelper }) => {
    const { rta } = queryAnalytics;
    const queryLabel = 'rta_pg_qan_marker';
    const pgStatMonitor = await api.inventoryApi.getServiceDetailsByRegex(pdpgsqlService);
    const pgStatStatements = await api.inventoryApi.getServiceDetailsByRegex('^pgsql_pgss_pmm_\\d+_service_');
    const services = [
      [pgStatMonitor, 'QAN PostgreSQL pg_stat_monitor agent'],
      [pgStatStatements, 'QAN PostgreSQL pg_stat_statements agent'],
    ] as const;

    await pmmTest.step('Start a session for both services', async () => {
      await page.goto(queryAnalytics.url);
      await queryAnalytics.switchTab(queryAnalytics.tabNames.realTime);
      await rta.inputs.clusterService.click();
      await queryAnalytics.startSessionFromSelection(services.map(([{ service_id }]) => service_id));

      await expect(queryAnalytics.messages.rtaSessionStarted).toBeVisible();
    });

    await pmmTest.step('Verify both sessions run', async () => {
      await page.goto(queryAnalytics.rtaSessionsUrl);

      for (const [{ service_name }] of services) {
        await expect(rta.builders.sessionStatus(service_name)).toHaveText(rta.expectedTexts.runningFor, {
          timeout: Timeouts.THIRTY_SECONDS,
        });
      }
    });

    const windowStart = Math.ceil(Date.now() / Timeouts.ONE_MINUTE) * Timeouts.ONE_MINUTE;

    await pmmTest.step('Run the labelled query three times on each instance', async () => {
      // eslint-disable-next-line playwright/no-wait-for-timeout -- Query Analytics stores a minute per bucket, so the runs it lists below must come from a minute of this test's own
      await page.waitForTimeout(windowStart - Date.now());

      for (const [{ node_name }] of services) {
        for (let run = 0; run < 3; run++) {
          const startedAt = Date.now();

          postgresqlHelper.query(node_name, `SELECT pg_sleep(1)::text AS ${queryLabel};`);

          expect(Date.now() - startedAt, 'the query sleeps for a second').toBeGreaterThanOrEqual(
            Timeouts.ONE_SECOND,
          );
        }
      }
    });

    for (const [{ service_name }] of services) {
      await pmmTest.step(`Verify Stored metrics lists the labelled query for ${service_name}`, async () => {
        await qanStoredMetrics.openQueryDetails(
          urlHelper.buildUrlWithParameters(qanStoredMetrics.url, {
            from: String(windowStart),
            search: queryLabel,
            serviceName: service_name,
            to: 'now',
          }),
        );

        await expect(qanStoredMetrics.elements.selectedRowQueryText).toContainText(queryLabel);
      });
    }

    await pmmTest.step('Verify Stored metrics has no Real-Time Analytics polling query', async () => {
      await qanStoredMetrics.openAndWaitForReport(
        urlHelper.buildUrlWithParameters(qanStoredMetrics.url, {
          from: 'now-15m',
          search: 'pmm_agent_rta',
          to: 'now',
        }),
      );

      await expect(qanStoredMetrics.inputs.search).toHaveValue('pmm_agent_rta');
      await expect(qanStoredMetrics.elements.noDataMessage).toHaveText(
        'No queries available for this combination of filters in the selected time frame',
      );
    });

    for (const [{ service_id, service_name }, qanAgent] of services) {
      await pmmTest.step(
        `Verify the exporter and the QAN agent of ${service_name} keep running`,
        async () => {
          await page.goto(agentsPage.serviceAgentsUrl(service_id));

          await expect(agentsPage.builders.agentStatus('PostgreSQL exporter')).toHaveText('Running');
          await expect(agentsPage.builders.agentStatus(qanAgent)).toHaveText('Running');
        },
      );
    }

    await pmmTest.step('Stop both sessions from All sessions', async () => {
      await page.goto(queryAnalytics.rtaSessionsUrl);
      await rta.stopAllSessions();

      await expect(page).toHaveURL(queryAnalytics.rtaSelectionUrl);
    });
  },
);

pmmTest(
  'PMM-T2956 - Verify Real-Time Analytics works on PostgreSQL 12 without a Query ID and shows a prepared transaction as the blocker @postgresql-rta',
  async ({ page, postgresqlHelper, queryAnalytics, remoteDatabasesHelper }) => {
    const { rta } = queryAnalytics;
    const table = 'rta_qa_t2956';
    const queryLabel = 'rta-pg12';
    const preparedLabel = 'rta-pg12-prepared';
    const { pg12 } = await remoteDatabasesHelper.add({
      pg12: remotePostgresql('postgres:12.22 -c max_prepared_transactions=10'),
    });

    postgresqlHelper.createTable(pg12.name, table);

    const a = await postgresqlHelper.openSession(pg12.name);
    const b = await postgresqlHelper.openSession(pg12.name);
    const c = await postgresqlHelper.openSession(pg12.name);

    await pmmTest.step('Start a session for the PostgreSQL 12 service', async () => {
      await page.goto(queryAnalytics.url);
      await queryAnalytics.switchTab(queryAnalytics.tabNames.realTime);
      await rta.inputs.clusterService.click();
      await queryAnalytics.startSessionFromSelection([pg12.serviceId]);

      await expect(queryAnalytics.messages.rtaSessionStarted).toBeVisible();
    });

    await pmmTest.step('Run a labelled query in A and verify it is listed within 5 seconds', async () => {
      await page.goto(queryAnalytics.rtaSessionsUrl);
      await queryAnalytics.openSessionFromList(pg12.name);
      await rta.setQueryTextFilter(queryLabel);
      void a.run(`SELECT pg_sleep(60) /* ${queryLabel} */;`);

      await expect(rta.builders.rowByOperation(a.pid, queryLabel)).toBeVisible({
        timeout: Timeouts.FIVE_SECONDS,
      });
    });

    await pmmTest.step('Open the details and verify PostgreSQL 12 reports no query ID', async () => {
      await rta.builders.rowByOperation(a.pid, queryLabel).click();

      await expect(rta.elements.detailsQueryId).toHaveText(rta.expectedTexts.unavailable);

      await rta.buttons.detailsRawDataTab.click();

      await expect(rta.elements.detailsRawData).toContainText(`"pid": ${a.pid},`);
      await expect(rta.elements.detailsRawData).not.toContainText('"query_id"');
      await expect(rta.elements.detailsRawData).not.toContainText('"leader_pid"');
    });

    await pmmTest.step('Prepare a transaction that updates row 2 in B', async () => {
      expect(await b.run('BEGIN;')).toBe('BEGIN');
      expect(await b.run(`UPDATE ${table} SET v = 1 WHERE id = 2;`)).toBe('UPDATE 1');
      expect(await b.run("PREPARE TRANSACTION 'rta-qa';")).toBe('PREPARE TRANSACTION');
    });

    const blockedUpdate = c.run(`UPDATE ${table} SET v = 2 WHERE id = 2 /* ${preparedLabel} */;`);

    await pmmTest.step('Verify C waits for row 2, blocked by a prepared transaction', async () => {
      await postgresqlHelper.waitForLock(c);
      await rta.buttons.closeDetailsPane.click();
      await rta.setQueryTextFilter(preparedLabel);

      await expect(rta.builders.blockedChipForOperation(c.pid, preparedLabel)).toHaveText(
        rta.expectedTexts.blockedByPrepared,
      );
    });

    await pmmTest.step("Verify C's details name the prepared transaction as the blocker", async () => {
      await rta.builders.rowByOperation(c.pid, preparedLabel).click();
      await rta.buttons.detailsDetailsTab.click();

      await expect(rta.elements.blockedByHeading).toHaveText(rta.expectedTexts.blockedByPrepared);
      await expect(rta.elements.blockerQueryUnavailable).toHaveText(
        rta.expectedTexts.noPreparedBlockerStatement,
      );
      await expect(rta.builders.blockedByFact('Blocker state')).toHaveText('prepared transaction');
      await expect(rta.builders.blockedByFact('Blocker user')).toHaveCount(0);
      await expect(rta.builders.blockedByPanelText(rta.expectedTexts.releasedByPreparedCommit)).toBeVisible();
    });

    await pmmTest.step('Roll back the prepared transaction in B and verify C finishes', async () => {
      expect(await b.run("ROLLBACK PREPARED 'rta-qa';")).toBe('ROLLBACK PREPARED');
      expect(await blockedUpdate).toBe('UPDATE 1');
    });
  },
);

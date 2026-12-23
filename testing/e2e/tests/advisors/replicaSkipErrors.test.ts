import pmmTest from '@fixtures/pmmTest';
import { execRootSql } from '@helpers/mysql.helper';
import { remoteDatabasePassword, remoteMysql } from '@helpers/remoteDatabases.helper';
import { AdvisorCheck } from '@interfaces/advisors';
import { expect } from '@playwright/test';

const dataDir = '--tmpfs /var/lib/mysql:mode=1777';

pmmTest.describe('Replica skipping errors or idempotent mode Advisor check', () => {
  pmmTest.beforeEach(async ({ grafanaHelper }) => {
    await grafanaHelper.authorize();
  });

  pmmTest(
    'PMM-T2973 + PMM-T2974 + PMM-T2975 - Verify the replica skipping errors Advisor reports skipped errors and idempotent mode on MySQL 9.7 and 26.x, Verify it reports them on MariaDB, Verify it still reports correctly on MySQL 8.0 and 8.4 @advisor-databases',
    async ({ advisorInsightsPage, advisorsCatalogPage, api, page, remoteDatabasesHelper }) => {
      const checkName = 'mysql_replica_running_skipping_errors_or_idempotent_mode';
      const databases = await remoteDatabasesHelper.add({
        mariadb118: remoteMysql(`${dataDir} mariadb:11.8 --slave-skip-errors=1062`, 'MARIADB_ROOT_PASSWORD'),
        mariadb1011: remoteMysql(`${dataDir} mariadb:10.11`, 'MARIADB_ROOT_PASSWORD'),
        mysql97: remoteMysql(`${dataDir} mysql:9.7.4 --replica-skip-errors=1062`),
        mysql267: remoteMysql(`${dataDir} mysql:26.7.0`),
        mysql2610: remoteMysql(`${dataDir} mysql:26.10.0`),
        mysql8025: remoteMysql(`${dataDir} mysql:8.0.25 --slave-skip-errors=1062`),
        mysql8413: remoteMysql(`${dataDir} mysql:8.4.13`),
        mysqlInnovation: remoteMysql(`${dataDir} mysql:26.10.0.1 --replica-skip-errors=1032`),
        ps97: remoteMysql(`${dataDir} percona/percona-server:9.7.4`),
        ps8413: remoteMysql(`${dataDir} percona/percona-server:8.4.13 --replica-skip-errors=1062`),
      });
      const failedSummaries: Record<keyof typeof databases, string[]> = {
        mariadb118: ['slave_exec_mode is IDEMPOTENT.', 'slave_skip_errors is configured as 1062.'],
        mariadb1011: [],
        mysql97: ['replica_skip_errors is configured as 1062.'],
        mysql267: [],
        mysql2610: ['replica_exec_mode is IDEMPOTENT.'],
        mysql8025: ['slave_skip_errors is configured as 1062.'],
        mysql8413: [],
        mysqlInnovation: ['replica_skip_errors is configured as 1032.'],
        ps97: ['replica_exec_mode is IDEMPOTENT.'],
        ps8413: ['replica_skip_errors is configured as 1062.'],
      };
      const check = await api.advisorsApi.findCheck(checkName);

      expect(check, `No ${checkName} check`).toBeDefined();

      const { summary: checkSummary } = check as AdvisorCheck;
      const { builders, elements } = advisorInsightsPage;

      await pmmTest.step('Set the replica exec mode to IDEMPOTENT', async () => {
        execRootSql(
          databases.mysql2610.name,
          remoteDatabasePassword,
          "SET GLOBAL replica_exec_mode = 'IDEMPOTENT'",
        );
        execRootSql(
          databases.ps97.name,
          remoteDatabasePassword,
          "SET GLOBAL replica_exec_mode = 'IDEMPOTENT'",
        );
        execRootSql(
          databases.mariadb118.name,
          remoteDatabasePassword,
          "SET GLOBAL slave_exec_mode = 'IDEMPOTENT'",
        );
      });

      const run = await pmmTest.step('Run the check from the Catalog', async () => {
        await api.advisorsApi.waitForNoActiveRun();
        await page.goto(advisorsCatalogPage.url);
        await advisorsCatalogPage.inputs.search.fill(checkName);

        const runId = await advisorsCatalogPage.runCheck(checkName);

        await expect(advisorsCatalogPage.builders.checkStarted(checkSummary)).toBeVisible();

        return await api.advisorsApi.waitForRun(runId);
      });

      await page.goto(advisorInsightsPage.runUrl(run.id));

      for (const [key, summaries] of Object.entries(failedSummaries) as [
        keyof typeof databases,
        string[],
      ][]) {
        const { name } = databases[key];
        const rows =
          summaries.length > 0
            ? summaries.map((summary) => [summary, 'Error', 'Failed'])
            : [[checkSummary, 'Info', 'OK']];

        await pmmTest.step(`${name} gets ${summaries.length} failed insights`, async () => {
          await advisorInsightsPage.selectFilter('serviceName', name);
          await expect(elements.rows).toHaveCount(rows.length);

          for (const cells of rows) await expect(builders.rowsWithCells(cells)).toHaveCount(1);
        });
      }

      await pmmTest.step('No insight is listed with an empty value', async () => {
        const insights = await api.advisorsApi.listInsights({ page_size: '500', run_id: run.id });

        await page.goto(advisorInsightsPage.runUrl(run.id));
        await expect(builders.rowsWithCell(failedSummaries.mysql97[0])).not.toHaveCount(0);
        await expect(builders.rowsWithText('is configured as .')).toHaveCount(0);
        expect(
          insights.filter(({ summary }) => summary.endsWith('is configured as .')),
          'Insights with an empty value',
        ).toEqual([]);
      });

      await pmmTest.step('pmm-managed logs no "not in dict" error since the run started', async () => {
        const errors = (await api.serverApi.getLogFile('pmm-managed.log'))
          .split('\n')
          .filter((line) => line.includes('not in dict'))
          .filter((line) => Date.parse(/time="([^"]+)"/.exec(line)?.[1] ?? '') >= Date.parse(run.started_at));

        expect(errors, 'pmm-managed "not in dict" errors since the run started').toEqual([]);
      });
    },
  );
});

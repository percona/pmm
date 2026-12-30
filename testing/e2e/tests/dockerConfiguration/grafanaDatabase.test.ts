import { expect } from '@playwright/test';
import pmmTest from '@fixtures/pmmTest';
import GrafanaDatabaseHelper, {
  authenticationFailed,
  canary,
  ensuringGrafanaDatabase,
  grafanaDatabaseServer,
  grafanaDatabaseServerUrl,
  supervisordLog,
  supervisordStarted,
} from '@helpers/grafanaDatabase.helper';
import { Timeouts } from '@helpers/timeouts';

const imageUnderTest = process.env.DOCKER_VERSION || 'perconalab/pmm-server:3-dev-latest';
const pmm391 = 'percona/pmm-server:3.9.1';
const pmm391Unavailable = process.arch === 'arm64';
const pmm3100 = 'percona/pmm-server:3.10.0';
const { randomPassword } = GrafanaDatabaseHelper;

pmmTest.describe('PMM Server creates and keeps Grafana database', () => {
  pmmTest.describe.configure({ mode: 'default' });
  pmmTest.use({ baseURL: grafanaDatabaseServerUrl });

  pmmTest.beforeEach(async ({ cliHelper }) => {
    cliHelper.execSilent('docker network create pmm-qa || true');
  });

  pmmTest.afterEach(async ({ grafanaDatabaseHelper }) => {
    grafanaDatabaseHelper.removeAll();
  });

  pmmTest(
    'PMM-T2915 - Verify Grafana starts on the first try on a fresh PMM Server @docker-configuration',
    async ({ dashboard, grafanaDatabaseHelper, grafanaHelper, page }) => {
      // Steps 1-2, the 3.10.0 control, are manual: a race, verified in Zephyr cycle PMM-R250 (6 Grafana exits, 3D000).
      for (const run of [1, 2, 3]) {
        await pmmTest.step(
          `Run ${run}: start the image under test on an empty volume with one CPU`,
          async () => {
            await grafanaDatabaseHelper.startServer(
              imageUnderTest,
              grafanaDatabaseHelper.newVolume(`t2915-run${run}`),
              '--cpus=1',
            );
          },
        );

        await pmmTest.step(`Run ${run}: verify Grafana started once, on an existing database`, async () => {
          grafanaDatabaseHelper.verifyGrafanaDidNotExit();
          expect(
            grafanaDatabaseHelper.grafanaLogSinceStart('3D000|database "grafana" does not exist'),
            'Missing-database errors in grafana.log',
          ).toEqual([]);

          const output = grafanaDatabaseHelper.containerOutput().split('\n');
          const ensured = output.filter((line) => line.includes(ensuringGrafanaDatabase));
          const supervisordStart = output.find((line) => line.includes('supervisord started'));

          expect(ensured, 'The Grafana role and database step must run once').toHaveLength(1);
          expect(supervisordStart, 'The container output must show supervisord starting').toBeDefined();
          expect(
            ensured[0].split(' ')[0] < (supervisordStart ?? '').split(' ')[0],
            `"${ensured[0]}" must come before "${supervisordStart}"`,
          ).toBeTruthy();
        });

        await pmmTest.step(`Run ${run}: log in as Admin and open the Home dashboard`, async () => {
          await grafanaHelper.authorize('admin', 'admin');
          await page.goto(dashboard.home.url);
          await expect(dashboard.home.elements.homeDashboardLocator).toBeVisible({
            timeout: Timeouts.ONE_MINUTE,
          });
          grafanaDatabaseHelper.stopServer();
        });
      }
    },
  );

  pmmTest(
    'PMM-T2916 - Verify Grafana uses the Grafana database password supplied in a file on a fresh install @docker-configuration',
    async ({ api, grafanaDatabaseHelper, grafanaHelper, page, searchDashboardsPage }) => {
      const passwordA = randomPassword();
      const passwordB = randomPassword();

      grafanaDatabaseHelper.writePasswordFiles({ 'gdb-a': `${passwordA}\n`, 'gdb-b': `  ${passwordB}\n\n` });

      await pmmTest.step('Start PMM Server with password file gdb-a on an empty volume', async () => {
        await grafanaDatabaseHelper.startServer(
          imageUnderTest,
          grafanaDatabaseHelper.newVolume('t2916-a'),
          grafanaDatabaseHelper.passwordFileArgs('gdb-a'),
        );
        grafanaDatabaseHelper.verifyGrafanaDidNotExit();
      });

      await pmmTest.step(
        `Log in as Admin, save dashboard "${canary.dashboard}" and find it under Dashboards`,
        async () => {
          grafanaDatabaseHelper.setAdminPassword();
          await grafanaHelper.authorize();
          await api.grafanaApi.createDashboard(canary.dashboard, canary.panel);
          await page.goto(searchDashboardsPage.url);
          await expect(searchDashboardsPage.builders.dashboardRow(canary.dashboard)).toBeVisible({
            timeout: Timeouts.ONE_MINUTE,
          });
        },
      );

      await pmmTest.step('Verify the grafana role takes password A and refuses the default one', async () => {
        expect(
          grafanaDatabaseHelper.connectAsGrafana(passwordA).assertSuccess().stdout.trim(),
          'The grafana role must log in with password A',
        ).toEqual('1');
        grafanaDatabaseHelper.connectAsGrafana('grafana').assertFailure(authenticationFailed);
      });

      await pmmTest.step('Verify no recorded statement contains password A', async () => {
        const marker = grafanaDatabaseHelper.recordMarkerPassword();

        expect(
          grafanaDatabaseHelper.countStatementsContaining(marker),
          'pg_stat_statements must record a role password set with utility tracking on',
        ).toBeGreaterThan(0);
        expect(
          grafanaDatabaseHelper.countStatementsContaining(passwordA),
          'Recorded statements containing the Grafana database password',
        ).toEqual(0);
      });

      await pmmTest.step('Start again on a new empty volume with password file gdb-b', async () => {
        grafanaDatabaseHelper.stopServer();
        await grafanaDatabaseHelper.startServer(
          imageUnderTest,
          grafanaDatabaseHelper.newVolume('t2916-b'),
          grafanaDatabaseHelper.passwordFileArgs('gdb-b'),
        );
        grafanaDatabaseHelper.verifyGrafanaDidNotExit();
      });

      await pmmTest.step(
        'Verify the grafana role takes password B without its spaces and newlines',
        async () => {
          expect(
            grafanaDatabaseHelper.connectAsGrafana(passwordB).assertSuccess().stdout.trim(),
            'The grafana role must log in with password B trimmed',
          ).toEqual('1');
        },
      );
    },
  );

  pmmTest(
    'PMM-T2917 - Verify restarting PMM Server keeps Grafana data and applies a changed Grafana database password @docker-configuration',
    async ({ cliHelper, grafanaDatabaseHelper }) => {
      const passwordA = randomPassword();
      const passwordC = randomPassword();
      const volume = grafanaDatabaseHelper.newVolume('t2917');

      grafanaDatabaseHelper.writePasswordFiles({ 'gdb-a': `${passwordA}\n`, 'gdb-c': `${passwordC}\n` });

      const url = await pmmTest.step(
        'Start PMM Server with password file gdb-a and seed Grafana data',
        async () => {
          await grafanaDatabaseHelper.startServer(
            imageUnderTest,
            volume,
            grafanaDatabaseHelper.passwordFileArgs('gdb-a'),
          );

          return await grafanaDatabaseHelper.seedCanary();
        },
      );

      await pmmTest.step('Restart the container and verify Grafana does not exit', async () => {
        cliHelper.execSilent(`docker restart ${grafanaDatabaseServer}`).assertSuccess();
        await grafanaDatabaseHelper.waitForServer();
        expect(
          grafanaDatabaseHelper.countInContainer(supervisordLog, supervisordStarted),
          'supervisord must have started twice on the volume',
        ).toEqual(2);
        grafanaDatabaseHelper.verifyGrafanaDidNotExit();
      });

      await pmmTest.step(
        'Note "database system is starting up" errors in grafana.log since the restart',
        async () => {
          const startingUp = grafanaDatabaseHelper.grafanaLogSinceStart('57P03|starting up');

          // The case notes these without failing on them: an earlier QA run saw one and put it outside this fix.
          pmmTest.info().annotations.push({
            description: `${startingUp.length} line(s) since the restart`,
            type: '57P03 in grafana.log',
          });
        },
      );

      await pmmTest.step('Verify the dashboard opens and qa-viewer is listed', async () => {
        await grafanaDatabaseHelper.verifyCanaryData(url);
      });

      await pmmTest.step('Recreate the container on the same volume and password file', async () => {
        grafanaDatabaseHelper.stopServer();
        await grafanaDatabaseHelper.startServer(
          imageUnderTest,
          volume,
          grafanaDatabaseHelper.passwordFileArgs('gdb-a'),
        );
        grafanaDatabaseHelper.verifyGrafanaDidNotExit();
        await grafanaDatabaseHelper.verifyCanaryData(url);
      });

      await pmmTest.step('Recreate the container on the same volume with password file gdb-c', async () => {
        grafanaDatabaseHelper.stopServer();
        await grafanaDatabaseHelper.startServer(
          imageUnderTest,
          volume,
          grafanaDatabaseHelper.passwordFileArgs('gdb-c'),
        );
        grafanaDatabaseHelper.verifyGrafanaDidNotExit();
      });

      await pmmTest.step('Verify the grafana role takes password C and refuses password A', async () => {
        expect(
          grafanaDatabaseHelper.connectAsGrafana(passwordC).assertSuccess().stdout.trim(),
          'The grafana role must log in with password C',
        ).toEqual('1');
        grafanaDatabaseHelper.connectAsGrafana(passwordA).assertFailure(authenticationFailed);
      });
    },
  );

  pmmTest(
    'PMM-T2918 - Verify upgrading from PMM 3.9 with a custom Grafana database password keeps Grafana up @docker-configuration',
    async ({ grafanaDatabaseHelper, request }) => {
      // eslint-disable-next-line playwright/no-skipped-test -- percona/pmm-server:3.9.1 has no arm64 image.
      pmmTest.skip(pmm391Unavailable, `${pmm391} has no arm64 image`);

      const passwordD = randomPassword();
      const customPassword = `-e GF_DATABASE_PASSWORD=${passwordD}`;
      const controlVolume = grafanaDatabaseHelper.newVolume('t2918-control');
      const customVolume = grafanaDatabaseHelper.newVolume('t2918-custom');
      const defaultVolume = grafanaDatabaseHelper.newVolume('t2918-default');

      pmmTest.setTimeout(Timeouts.THIRTY_MINUTES);

      const [customUrl, defaultUrl] = await pmmTest.step(
        'Prepare three PMM 3.9.1 volumes with Grafana data',
        async () => {
          await grafanaDatabaseHelper.prepareOlderVolume(pmm391, controlVolume, passwordD);

          return [
            await grafanaDatabaseHelper.prepareOlderVolume(pmm391, customVolume, passwordD),
            await grafanaDatabaseHelper.prepareOlderVolume(pmm391, defaultVolume),
          ];
        },
      );

      await pmmTest.step(
        'Upgrade the control volume to PMM 3.10.0 and verify Grafana is locked out (bug reproduced)',
        async () => {
          await grafanaDatabaseHelper.startServer(pmm3100, controlVolume, customPassword, false);
          await expect
            .poll(() => grafanaDatabaseHelper.grafanaLogSinceStart('password authentication failed').length, {
              timeout: Timeouts.FIVE_MINUTES,
            })
            .toBeGreaterThan(0);
          expect(
            (await request.get('graph/login')).status(),
            'The login page must not load while Grafana cannot reach its database',
          ).toBeGreaterThanOrEqual(500);
          grafanaDatabaseHelper.stopServer();
        },
      );

      await pmmTest.step('Upgrade the custom-password volume to the image under test', async () => {
        await grafanaDatabaseHelper.startServer(imageUnderTest, customVolume, customPassword);
        expect(grafanaDatabaseHelper.containerOutput()).toContain(
          'PostgreSQL 14 to 18 migration completed successfully.',
        );
      });

      await pmmTest.step('Verify Grafana neither exited nor failed to log in since the upgrade', async () => {
        grafanaDatabaseHelper.verifyGrafanaDidNotExit();
        expect(grafanaDatabaseHelper.grafanaLogSinceStart('password authentication failed')).toEqual([]);
      });

      await pmmTest.step('Verify the dashboard opens and qa-viewer is listed', async () => {
        await grafanaDatabaseHelper.verifyCanaryData(customUrl);
      });

      await pmmTest.step('Verify the grafana role takes password D and refuses the default one', async () => {
        expect(
          grafanaDatabaseHelper.connectAsGrafana(passwordD).assertSuccess().stdout.trim(),
          'The grafana role must log in with password D',
        ).toEqual('1');
        grafanaDatabaseHelper.connectAsGrafana('grafana').assertFailure(authenticationFailed);
      });

      await pmmTest.step('Verify no recorded statement contains password D', async () => {
        const marker = grafanaDatabaseHelper.recordMarkerPassword();

        expect(
          grafanaDatabaseHelper.countStatementsContaining(marker),
          'pg_stat_statements must record a role password set with utility tracking on',
        ).toBeGreaterThan(0);
        expect(
          grafanaDatabaseHelper.countStatementsContaining(passwordD),
          'Recorded statements containing the Grafana database password',
        ).toEqual(0);
      });

      await pmmTest.step('Upgrade the default volume and verify Grafana and its data', async () => {
        grafanaDatabaseHelper.stopServer();
        await grafanaDatabaseHelper.startServer(imageUnderTest, defaultVolume);
        grafanaDatabaseHelper.verifyGrafanaDidNotExit();
        await grafanaDatabaseHelper.verifyCanaryData(defaultUrl);
      });
    },
  );

  pmmTest(
    "PMM-T2919 - Verify upgrading from PMM 3.10.0 keeps Grafana's database and password @docker-configuration",
    async ({ grafanaDatabaseHelper }) => {
      const passwordE = randomPassword();
      const customVolume = grafanaDatabaseHelper.newVolume('t2919-custom');
      const defaultVolume = grafanaDatabaseHelper.newVolume('t2919-default');

      pmmTest.setTimeout(Timeouts.THIRTY_MINUTES);

      const [customUrl, defaultUrl] = await pmmTest.step(
        'Prepare two PMM 3.10.0 volumes with Grafana data',
        async () => [
          await grafanaDatabaseHelper.prepareOlderVolume(pmm3100, customVolume, passwordE),
          await grafanaDatabaseHelper.prepareOlderVolume(pmm3100, defaultVolume),
        ],
      );

      await pmmTest.step('Upgrade the custom-password volume to the image under test', async () => {
        await grafanaDatabaseHelper.startServer(
          imageUnderTest,
          customVolume,
          `-e GF_DATABASE_PASSWORD=${passwordE}`,
        );
        grafanaDatabaseHelper.verifyGrafanaDidNotExit();
      });

      await pmmTest.step('Verify the dashboard opens and qa-viewer is listed', async () => {
        await grafanaDatabaseHelper.verifyCanaryData(customUrl);
      });

      await pmmTest.step('Verify the grafana role takes password E and refuses the default one', async () => {
        expect(
          grafanaDatabaseHelper.connectAsGrafana(passwordE).assertSuccess().stdout.trim(),
          'The grafana role must log in with password E',
        ).toEqual('1');
        grafanaDatabaseHelper.connectAsGrafana('grafana').assertFailure(authenticationFailed);
      });

      await pmmTest.step('Upgrade the default volume and verify Grafana and its data', async () => {
        grafanaDatabaseHelper.stopServer();
        await grafanaDatabaseHelper.startServer(imageUnderTest, defaultVolume);
        grafanaDatabaseHelper.verifyGrafanaDidNotExit();
        await grafanaDatabaseHelper.verifyCanaryData(defaultUrl);
      });
    },
  );

  pmmTest(
    'PMM-T2920 - Verify PMM Server with an external Grafana database creates nothing for Grafana in its own PostgreSQL @docker-configuration',
    async ({ api, dashboard, grafanaDatabaseHelper, grafanaHelper, page }) => {
      const databaseUrl = await pmmTest.step(
        'Start PostgreSQL 17 with role grafana_ext owning database grafana_ext',
        async () => await grafanaDatabaseHelper.startExternalPostgres(randomPassword()),
      );

      await pmmTest.step('Start PMM Server with Grafana on the external database', async () => {
        await grafanaDatabaseHelper.startServer(
          imageUnderTest,
          grafanaDatabaseHelper.newVolume('t2920'),
          `-e GF_DATABASE_URL=${databaseUrl}`,
        );
        grafanaDatabaseHelper.verifyGrafanaDidNotExit();
      });

      await pmmTest.step('Verify the Grafana role and database step did not run', async () => {
        const output = grafanaDatabaseHelper.containerOutput();

        expect(output, 'The container output must have been read').toContain('supervisord started');
        expect(output).not.toContain(ensuringGrafanaDatabase);
      });

      await pmmTest.step('Verify the built-in PostgreSQL has no grafana role or database', async () => {
        expect(
          grafanaDatabaseHelper.queryAsPostgres(
            "select count(*) from pg_database where datname = 'pmm-managed'",
          ),
          'The built-in PostgreSQL must hold the pmm-managed database',
        ).toEqual('1');
        expect(
          grafanaDatabaseHelper.queryAsPostgres("select count(*) from pg_roles where rolname = 'grafana'"),
        ).toEqual('0');
        expect(
          grafanaDatabaseHelper.queryAsPostgres("select count(*) from pg_database where datname = 'grafana'"),
        ).toEqual('0');
      });

      await pmmTest.step("Verify Grafana's tables are in the external database", async () => {
        expect(grafanaDatabaseHelper.queryExternalPostgres("select to_regclass('public.resource')")).toEqual(
          'resource',
        );
      });

      await pmmTest.step("Verify pmm-managed found and read Grafana's database", async () => {
        const pmmManagedLog = '/srv/logs/pmm-managed.log';

        expect(
          grafanaDatabaseHelper.countInContainer(pmmManagedLog, '.'),
          'pmm-managed.log lines',
        ).toBeGreaterThan(0);
        expect(
          grafanaDatabaseHelper.countInContainer(
            pmmManagedLog,
            "Cannot locate Grafana's database|Cannot read the Metrics datasource UID",
          ),
        ).toEqual(0);
      });

      await pmmTest.step(
        'Save dashboard "pmm-15919-ext" and find it in the UI and in the external database',
        async () => {
          grafanaDatabaseHelper.setAdminPassword();
          await grafanaHelper.authorize();

          const { uid, url } = await api.grafanaApi.createDashboard('pmm-15919-ext', canary.panel);

          await page.goto(url);
          await expect(dashboard.elements.panelName).toHaveText(canary.panel, {
            timeout: Timeouts.ONE_MINUTE,
          });
          expect(
            grafanaDatabaseHelper.queryExternalPostgres(
              `select count(*) from resource where "group" = 'dashboard.grafana.app' and name = '${uid}'`,
            ),
          ).toEqual('1');
        },
      );
    },
  );
});

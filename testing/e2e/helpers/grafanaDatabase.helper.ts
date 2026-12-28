import { randomBytes } from 'node:crypto';
import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { APIRequestContext, expect, Page } from '@playwright/test';
import type Api from '@api/api';
import CliHelper from '@helpers/cli.helper';
import type DockerHelper from '@helpers/docker.helper';
import ExternalPostgresHelper from '@helpers/externalPostgres.helper';
import type GrafanaHelper from '@helpers/grafana.helper';
import { Timeouts } from '@helpers/timeouts';
import type Dashboard from '@pages/dashboards/dashboards.page';
import type UsersPage from '@pages/users.page';

const { shellQuote } = CliHelper;
const externalPostgres = 'grafana-db-external-postgres';
const passwordFileMount = '/etc/pmm/gdb';
const port = 8_460;

export const authenticationFailed = 'password authentication failed for user "grafana"';
export const canary = { dashboard: 'pmm-15919-canary', panel: 'PMM-15919 canary panel', viewer: 'qa-viewer' };
export const ensuringGrafanaDatabase = 'Ensuring grafana role and database';
export const grafanaDatabaseServer = 'pmm-server-grafana-db';
export const grafanaDatabaseServerUrl = `https://127.0.0.1:${port}/`;
export const grafanaExited = 'exited: grafana';
export const supervisordLog = '/srv/logs/supervisord.log';
export const supervisordStarted = 'supervisord started';

export default class GrafanaDatabaseHelper {
  private readonly volumes = new Set<string>();
  private externalPostgresDir = '';
  private passwordDir = '';

  constructor(
    private readonly api: Api,
    private readonly cliHelper: CliHelper,
    private readonly dashboard: Dashboard,
    private readonly dockerHelper: DockerHelper,
    private readonly grafanaHelper: GrafanaHelper,
    private readonly page: Page,
    private readonly request: APIRequestContext,
    private readonly usersPage: UsersPage,
  ) {}

  connectAsGrafana = (password: string) =>
    this.cliHelper.execSilent(
      `docker exec -e PGPASSWORD=${shellQuote(password)} ${grafanaDatabaseServer} psql -h 127.0.0.1 -U grafana -d grafana -Atc 'select 1'`,
    );

  containerOutput = (): string =>
    this.cliHelper.execSilent(`docker logs --timestamps ${grafanaDatabaseServer} 2>&1`).assertSuccess()
      .stdout;

  countInContainer = (file: string, pattern: string, startPattern?: string): number =>
    Number(
      this.cliHelper
        .execSilent(
          `docker exec ${grafanaDatabaseServer} ${GrafanaDatabaseHelper.countLines(file, pattern, startPattern)}`,
        )
        .assertSuccess()
        .stdout.trim(),
    );

  /**
   * A shell command printing how many lines of `file` match the extended regex `pattern`, counting only after the
   * last line that matches `startPattern` when one is given.
   */
  static countLines = (file: string, pattern: string, startPattern?: string): string =>
    `awk -v pattern=${shellQuote(pattern)} -v start=${shellQuote(startPattern ?? '')} 'start != "" && $0 ~ start { n = 0 } $0 ~ pattern { n++ } END { print n + 0 }' ${file}`;

  countStatementsContaining = (text: string): number =>
    Number(
      this.queryAsPostgres(`select count(*) from pg_stat_statements where strpos(query, '${text}') > 0`),
    );

  /**
   * Lines of grafana.log written since the container last started that match the extended regex `pattern`. Grafana
   * prints its database errors without a time, so every line after the first one timed since the start counts.
   */
  grafanaLogSinceStart = (pattern: string): string[] => {
    const startedAt = this.cliHelper
      .execSilent(`docker inspect -f '{{.State.StartedAt}}' ${grafanaDatabaseServer}`)
      .assertSuccess()
      .stdout.trim()
      .slice(0, 19);

    return this.cliHelper
      .execSilent(
        `docker exec ${grafanaDatabaseServer} awk -v since=${startedAt} -v pattern=${shellQuote(pattern)} 'match($0, / t=[0-9TZ:.-]+/) && substr($0, RSTART + 3, 19) >= since { on = 1 } on && $0 ~ pattern' /srv/logs/grafana.log`,
      )
      .assertSuccess()
      .getStdOutLines();
  };

  newVolume = (label: string): string => {
    const volume = `grafana-db-${label}-${Date.now()}`;

    this.volumes.add(volume);

    return volume;
  };

  passwordFileArgs = (file: string) =>
    `--volume ${this.passwordDir}/${file}:${passwordFileMount}:ro -e PMM_GRAFANA_DB_PASSWORD_FILE=${passwordFileMount}`;

  prepareOlderVolume = async (image: string, volume: string, password?: string): Promise<string> => {
    await this.startServer(image, volume, password ? `-e GF_DATABASE_PASSWORD=${password}` : '', !password);

    if (password) {
      await expect(() => {
        expect(this.queryAsPostgres("select count(*) from pg_roles where rolname = 'grafana'")).toEqual('1');
      }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.FIVE_MINUTES });
      this.cliHelper
        .execSilent(
          `docker exec -e PGOPTIONS='-c pg_stat_statements.track_utility=off' ${grafanaDatabaseServer} psql -U postgres -d postgres -c "alter role grafana password '${password}'"`,
        )
        .assertSuccess();
      // PMM's initialization can still be loading the supervisord programs, which reports grafana as no such process.
      await expect(() => {
        this.cliHelper
          .execSilent(`docker exec ${grafanaDatabaseServer} supervisorctl restart grafana`)
          .assertSuccess();
      }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TWO_MINUTES });
      await this.waitForServer();
    }

    const url = await this.seedCanary();

    this.stopServer();

    return url;
  };

  queryAsPostgres = (sql: string): string =>
    this.cliHelper
      .execSilent(`docker exec ${grafanaDatabaseServer} psql -U postgres -d postgres -Atc ${shellQuote(sql)}`)
      .assertSuccess()
      .stdout.trim();

  queryExternalPostgres = (sql: string): string =>
    this.cliHelper
      .execSilent(`docker exec ${externalPostgres} psql -U postgres -d grafana_ext -Atc ${shellQuote(sql)}`)
      .assertSuccess()
      .stdout.trim();

  static randomPassword = (): string =>
    randomBytes(48)
      .toString('base64')
      .replaceAll(/[^A-Za-z0-9]/g, '')
      .slice(0, 24);

  /**
   * Records a role password in pg_stat_statements unless utility tracking is off for it, the way a leaked one would be,
   * so a search for a secret that finds nothing is known to search where a leak would be.
   */
  recordMarkerPassword = (): string => {
    const marker = `marker${GrafanaDatabaseHelper.randomPassword()}`;

    this.queryAsPostgres(`create role pmm_qa_marker password '${marker}'`);
    this.queryAsPostgres('drop role pmm_qa_marker');

    return marker;
  };

  /** Removes only what this helper created, so a parallel external-PostgreSQL test keeps its own setup. */
  removeAll = () => {
    this.cliHelper.removeContainer(grafanaDatabaseServer);

    for (const volume of this.volumes) {
      this.cliHelper.execSilent(`docker volume rm --force ${volume}`).assertSuccess();
    }

    this.volumes.clear();

    if (this.externalPostgresDir) {
      this.cliHelper.removeContainer(externalPostgres);
      this.cliHelper.execSilent(`sudo rm -rf ${this.externalPostgresDir}`).assertSuccess();
      this.externalPostgresDir = '';
    }
    if (this.passwordDir) {
      this.cliHelper.execSilent(`sudo rm -rf ${this.passwordDir}`).assertSuccess();
      this.passwordDir = '';
    }
  };

  seedCanary = async (): Promise<string> => {
    this.setAdminPassword();
    await this.grafanaHelper.authorize();

    const { url } = await this.api.grafanaApi.createDashboard(canary.dashboard, canary.panel);

    await this.grafanaHelper.createUser(canary.viewer, `${GrafanaDatabaseHelper.randomPassword()}-Aa1`);

    return url;
  };

  setAdminPassword = () => {
    const password = process.env.ADMIN_PASSWORD || 'admin';

    if (password === 'admin') return;

    this.cliHelper
      .execSilent(`docker exec ${grafanaDatabaseServer} change-admin-password ${shellQuote(password)}`)
      .assertSuccess();
  };

  startExternalPostgres = async (password: string): Promise<string> => {
    this.externalPostgresDir = mkdtempSync(join(tmpdir(), 'grafana-db-external-postgres-'));
    await new ExternalPostgresHelper(this.cliHelper).startPostgres(
      externalPostgres,
      false,
      `${this.externalPostgresDir}/data`,
    );
    this.cliHelper
      .execSilent(
        `docker exec ${externalPostgres} psql -U postgres -c "create role grafana_ext login password '${password}'" -c "create database grafana_ext owner grafana_ext"`,
      )
      .assertSuccess();

    return `postgres://grafana_ext:${password}@${externalPostgres}:5432/grafana_ext`;
  };

  startServer = async (image: string, volume: string, args = '', waitForReady = true) => {
    this.dockerHelper.startContainer(
      grafanaDatabaseServer,
      `--publish ${port}:8443 --volume ${volume}:/srv -e PMM_ENABLE_TELEMETRY=0 ${args} ${image}`,
    );

    if (waitForReady) await this.waitForServer();
  };

  stopServer = () => {
    this.cliHelper.execSilent(`docker stop --time 60 ${grafanaDatabaseServer}`).assertSuccess();
    this.cliHelper.removeContainer(grafanaDatabaseServer);
  };

  verifyCanaryData = async (url: string) => {
    await this.grafanaHelper.authorize();
    await this.page.goto(url);
    await expect(this.dashboard.elements.panelName).toHaveText(canary.panel, {
      timeout: Timeouts.ONE_MINUTE,
    });
    await this.page.goto(this.usersPage.url);
    await expect(this.usersPage.builders.userRow(canary.viewer)).toBeVisible({
      timeout: Timeouts.ONE_MINUTE,
    });
  };

  /** Fails when supervisord logged no start, so 0 exits cannot come from an empty file, or Grafana exited since it. */
  verifyGrafanaDidNotExit = () => {
    expect(
      this.countInContainer(supervisordLog, supervisordStarted),
      `${grafanaDatabaseServer} must have logged a supervisord start`,
    ).toBeGreaterThan(0);
    expect(
      this.countInContainer(supervisordLog, grafanaExited, supervisordStarted),
      'Grafana exits since supervisord started',
    ).toEqual(0);
  };

  /** readyz can answer before Grafana listens, so a login right after it gets a 502 and no session. */
  waitForServer = async () => {
    await this.api.serverApi.waitForReady(Timeouts.FIVE_MINUTES);
    await expect(async () => {
      const response = await this.request.get('graph/api/health');

      expect(response.status()).toEqual(200);
      expect(((await response.json()) as { database?: string }).database).toEqual('ok');
    }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.FIVE_MINUTES });
  };

  writePasswordFiles = (files: Record<string, string>) => {
    this.passwordDir = mkdtempSync(join(tmpdir(), 'grafana-db-'));

    for (const [file, content] of Object.entries(files)) {
      const path = `${this.passwordDir}/${file}`;

      writeFileSync(path, content);
      this.cliHelper.execSilent(`sudo chown 1000:1000 ${path} && sudo chmod 0400 ${path}`).assertSuccess();
    }
  };
}

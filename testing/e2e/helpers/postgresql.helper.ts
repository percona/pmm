import { ChildProcessWithoutNullStreams, spawn } from 'node:child_process';
import CliHelper from '@helpers/cli.helper';
import DockerHelper from '@helpers/docker.helper';
import { Timeouts } from '@helpers/timeouts';
import { expect } from '@playwright/test';

interface PsqlLogin {
  host?: string;
  password?: string;
  user?: string;
}

// A psql kept open in a container, so a transaction or a lock outlives the statement that took it.
class PsqlSession {
  private readonly pending: { marker: string; resolve: (printed: string) => void }[] = [];
  private ended = false;
  private output = '';
  pid = 0;
  private printedUpTo = 0;
  private statements = 0;

  constructor(
    readonly container: string,
    private readonly psql: ChildProcessWithoutNullStreams,
  ) {
    for (const stream of [psql.stdout, psql.stderr]) {
      stream.setEncoding('utf8');
      stream.on('data', this.read);
    }

    // Input to a psql that has ended fails with EPIPE; release() answers its statements.
    psql.stdin.on('error', () => undefined);
    psql.on('error', (error) => {
      this.output += `${error}\n`;
      this.release();
    });
    psql.on('close', this.release);
  }

  close = () => {
    this.psql.stdin.end();
    this.psql.kill();
  };

  // Resolves with what psql printed for the statement, or says that psql ended before it finished.
  run = (sql: string) =>
    new Promise<string>((resolve) => {
      const marker = `rta-qa-statement-${++this.statements}`;

      this.pending.push({ marker, resolve });

      if (this.ended) {
        this.release();
      } else {
        this.psql.stdin.write(`${sql}\n\\echo ${marker}\n`);
      }
    });

  private read = (chunk: string) => {
    this.output += chunk;

    for (let next = this.pending.at(0); next; next = this.pending.at(0)) {
      const end = this.output.indexOf(`${next.marker}\n`, this.printedUpTo);

      if (end === -1) return;

      next.resolve(this.output.slice(this.printedUpTo, end).trim());
      this.printedUpTo = end + next.marker.length + 1;
      this.pending.shift();
    }
  };

  // Only the statement running when psql ended can own the tail; the ones queued behind it never ran.
  private release = () => {
    const tail = this.output.slice(this.printedUpTo).trim();

    this.ended = true;
    this.printedUpTo = this.output.length;
    this.pending
      .splice(0)
      .forEach(({ resolve }, index) =>
        resolve(index === 0 && tail ? `psql ended: ${tail}` : 'psql ended before this statement ran'),
      );
  };
}

export default class PostgresqlHelper {
  private readonly sessions: PsqlSession[] = [];

  constructor(
    private readonly cliHelper: CliHelper,
    private readonly dockerHelper: DockerHelper,
  ) {}

  addService = (container: string, args: string) =>
    (
      JSON.parse(
        this.cliHelper
          .execute(`docker exec ${container} pmm-admin add postgresql --json ${args}`)
          .assertSuccess().stdout,
      ) as { service: { service_id: string } }
    ).service.service_id;

  // bool_and is NULL with no matching connection, so 't' cannot come back with no agent connected.
  allConnectionsUseTls = (container: string, user: string) =>
    this.cliHelper
      .execSilent(
        `docker exec ${container} psql -U postgres -tAc "SELECT bool_and(s.ssl) FROM pg_stat_ssl s JOIN pg_stat_activity a USING (pid) WHERE a.usename = '${user}'"`,
      )
      .assertSuccess()
      .stdout.trim();

  // A psql waiting for a lock reads no more input, so its backend is ended first.
  closeSessions = () => {
    const sessions = this.sessions.splice(0);
    const failures: string[] = [];

    for (const { container, pid } of sessions.filter((session) => session.pid > 0)) {
      try {
        this.query(container, `SELECT pg_terminate_backend(${pid});`);
      } catch (error) {
        failures.push(`pid ${pid} in ${container}: ${error}`);
      }
    }

    for (const session of sessions) session.close();

    if (failures.length > 0) throw new Error(`Could not end psql backends:\n${failures.join('\n')}`);
  };

  createDatabaseIfMissing = (container: string, name: string) => {
    if (this.query(container, `SELECT count(*) FROM pg_database WHERE datname = '${name}';`) === '0') {
      this.query(container, `CREATE DATABASE ${name};`);
    }
  };

  createTable = (container: string, table: string) =>
    this.query(
      container,
      `CREATE TABLE ${table} (id int PRIMARY KEY, v int); INSERT INTO ${table} SELECT g, 0 FROM generate_series(1, 1000) g;`,
    );

  dropTable = (container: string, table: string) =>
    this.query(container, `SET lock_timeout = '10s'; DROP TABLE IF EXISTS ${table};`);

  // The pg_stat_activity rows of the queries that contain LABEL, with start times in UTC to the second.
  getActivity = (container: string, label: string) =>
    this.queryRows<{
      backend_type: string;
      leader_pid: null | number;
      pid: number;
      query_id: null | string;
      query_start: string;
      xact_start: string;
    }>(
      container,
      `SELECT pid, leader_pid, backend_type, query_id::text AS query_id, to_char(query_start AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS') AS query_start, to_char(xact_start AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS') AS xact_start FROM pg_stat_activity WHERE query LIKE '%${label}%' AND pid <> pg_backend_pid()`,
    );

  getSetting = (container: string, name: string) =>
    this.queryRows<{ reset_val: string; setting: string }>(
      container,
      `SELECT setting, reset_val FROM pg_settings WHERE name = '${name}'`,
    )[0];

  loadFile = (container: string, file: string, database?: string) =>
    this.cliHelper
      .execute(
        `docker exec -i ${container} psql -U postgres${database ? ` -d ${database}` : ''} -v ON_ERROR_STOP=1 < ${file}`,
      )
      .assertSuccess();

  openSession = async (container: string, { host, password, user = 'postgres' }: PsqlLogin = {}) => {
    const session = new PsqlSession(
      container,
      spawn('docker', [
        'exec',
        '-i',
        ...(password ? ['-e', `PGPASSWORD=${password}`] : []),
        container,
        'sh',
        '-c',
        'exec psql -X -A -t -d postgres "$@" 2>&1',
        'psql',
        '-U',
        user,
        ...(host ? ['-h', host] : []),
      ]),
    );

    this.sessions.push(session);

    const printed = await session.run('SELECT pg_backend_pid();');
    const pid = Number(printed);

    if (!(pid > 0)) throw new Error(`psql in ${container} did not connect: ${printed}`);

    session.pid = pid;

    return session;
  };

  pgbench = (container: string, args: string) =>
    this.cliHelper.execute(`docker exec ${container} pgbench ${args}`).assertSuccess();

  query = (container: string, query: string, user = 'postgres', database = user) =>
    this.cliHelper
      .execute(`docker exec ${container} psql -U ${user} -d ${database} -tAc ${CliHelper.shellQuote(query)}`)
      .assertSuccess()
      .stdout.trim();

  queryRows = <T>(container: string, query: string, user = 'postgres') =>
    JSON.parse(this.query(container, `SELECT coalesce(json_agg(t), '[]') FROM (${query}) t;`, user)) as T[];

  setPgStatMonitorBucketTime = (container: string, seconds: number) => {
    this.query(container, `ALTER SYSTEM SET pg_stat_monitor.pgsm_bucket_time = ${seconds};`);
    this.cliHelper.execute(`docker exec ${container} service postgresql restart`).assertSuccess();
  };

  setPgStatStatementsMax = (container: string, max: number) => {
    this.query(container, `ALTER SYSTEM SET pg_stat_statements.max = ${max};`);
    this.cliHelper.execute(`docker exec ${container} service postgresql restart`).assertSuccess();
  };

  // The entrypoint's init server listens on the socket only, so a TCP answer means the final server is up.
  startWithoutDefaultDatabase = async (
    container: string,
    { database, password, username }: { database: string; password: string; username: string },
  ) => {
    const psql = `docker exec -e PGPASSWORD='${password}' ${container} psql -h 127.0.0.1 -U ${username} -d ${database}`;

    this.cliHelper.removeContainer(container);
    this.dockerHelper.startContainer(
      container,
      `-e POSTGRES_PASSWORD='${password}' -e POSTGRES_USER=${username} -e POSTGRES_DB=${database} perconalab/percona-distribution-postgresql:15`,
    );
    await expect
      .poll(() => this.cliHelper.execSilent(`${psql} -tAc 'SELECT 1'`).stdout.trim(), {
        message: `PostgreSQL in ${container} accepts TCP connections`,
        timeout: Timeouts.TWO_MINUTES,
      })
      .toBe('1');
    this.cliHelper
      .execute(`${psql} -v ON_ERROR_STOP=1 -c 'DROP DATABASE postgres WITH (FORCE)'`)
      .assertSuccess();
  };

  waitForLock = async ({ container, pid }: PsqlSession) => {
    await expect
      .poll(() => this.query(container, `SELECT wait_event_type FROM pg_stat_activity WHERE pid = ${pid};`), {
        message: `backend ${pid} in ${container} waits for a lock`,
        timeout: Timeouts.TEN_SECONDS,
      })
      .toBe('Lock');
  };
}

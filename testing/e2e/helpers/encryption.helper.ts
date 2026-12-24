import Api from '@api/api';
import { S3LocationConfig } from '@api/backups.api';
import { readFileSync } from 'node:fs';
import CliHelper from '@helpers/cli.helper';
import DockerHelper from '@helpers/docker.helper';
import PostgresqlHelper from '@helpers/postgresql.helper';
import { Timeouts } from '@helpers/timeouts';
import { APIRequestContext, expect, request as playwrightRequest } from '@playwright/test';

interface ValkeyTlsOptions {
  ssl_ca: string;
  ssl_cert: string;
  ssl_key: string;
}

interface DatabaseUser {
  password: string;
  username: string;
}

export interface LifecycleService {
  agentId: string;
  kind: keyof typeof exporters;
  name: string;
  nodeId: string;
  serviceId: string;
}

interface ServerOptions {
  env?: Record<string, string>;
  mounts?: string[];
  platform?: string;
}

// pmm-managed stores a secret as this prefix and the base64 of a Tink ciphertext, whose bytes 1-4 are the ID of the
// key that encrypted it.
export const encryptedValue = /^pmm1\$[A-Za-z0-9+/]+={0,2}$/;
export const exporters = {
  mongodb: { metric: 'mongodb_up', type: 'mongodb_exporter' },
  mysql: { metric: 'mysql_up', type: 'mysqld_exporter' },
  postgresql: { metric: 'pg_up', type: 'postgres_exporter' },
} as const;
export const lifecycleServer = 'pmm-server-encryption-lifecycle';
export const nameSuffix = () => `${Math.floor(Math.random() * 9_000) + 1_000}`;
export const serverKeyPath = '/srv/pmm-encryption.key';

const secretFields = [
  "('username', username)",
  "('password', password)",
  "('agent_password', agent_password)",
  "('mysql.tls_cert', mysql_options->>'tls_cert')",
  "('mysql.tls_key', mysql_options->>'tls_key')",
  "('postgresql.ssl_cert', postgresql_options->>'ssl_cert')",
  "('postgresql.ssl_key', postgresql_options->>'ssl_key')",
  "('mongo.tls_certificate_key', mongo_options->>'tls_certificate_key')",
  "('valkey.ssl_cert', valkey_options->>'ssl_cert')",
  "('valkey.ssl_key', valkey_options->>'ssl_key')",
  "('aws.aws_secret_key', aws_options->>'aws_secret_key')",
  "('azure.client_secret', azure_options->>'client_secret')",
];
const notEncrypted = "v <> '' AND v NOT LIKE 'pmm1$%'";
const plaintextSecretsQuery =
  `SELECT agent_id AS id, k AS field FROM agents, LATERAL (VALUES ${secretFields.join(', ')}) AS f(k, v) WHERE ${notEncrypted} ` +
  'UNION ALL ' +
  "SELECT id, k FROM backup_locations, LATERAL (VALUES ('s3.access_key', s3_config->>'access_key'), " +
  `('s3.secret_key', s3_config->>'secret_key')) AS f(k, v) WHERE ${notEncrypted}`;
const secretsFingerprintQuery =
  "SELECT coalesce(md5(string_agg(t::text, '' ORDER BY agent_id)), '') FROM (SELECT agent_id, username, password, " +
  'agent_password, mysql_options, postgresql_options, mongo_options, valkey_options FROM agents) t';
// Logged only once the migration succeeds; supervisor keeps restarting a refused pmm-managed, which can look RUNNING.
const migrationCompleted = 'Database migration completed.';
// grep exits 1 silently when nothing matches; docker exec also exits 1, with an error, when the container is gone.
const grepFailed = (code: number, stderr: string) => code > 1 || (code === 1 && stderr.trim() !== '');

export default class EncryptionHelper {
  private request?: APIRequestContext;

  constructor(
    private readonly cliHelper: CliHelper,
    private readonly dockerHelper: DockerHelper,
    private readonly postgresqlHelper: PostgresqlHelper,
  ) {}

  addMongodbTls = (serverApi: Api, address: string, tlsDir: string) =>
    this.addService(serverApi, 'mongodb', `mongo_tls_lifecycle_${nameSuffix()}`, 27_017, {
      address,
      tls: true,
      tls_ca: readFileSync(`${tlsDir}/ca.crt`, 'utf8'),
      tls_certificate_key: readFileSync(`${tlsDir}/client.pem`, 'utf8'),
    });

  addMysql = (serverApi: Api, address: string, { password, username }: DatabaseUser) =>
    this.addService(serverApi, 'mysql', `mysql_lifecycle_${nameSuffix()}`, 3_306, {
      address,
      password,
      username,
    });

  addMysqlTls = (serverApi: Api, address: string, { password, username }: DatabaseUser) => {
    const { ca, cert, key } = this.cliHelper.readMysqlTlsCertificates(address);

    return this.addService(serverApi, 'mysql', `mysql_tls_lifecycle_${nameSuffix()}`, 3_306, {
      address,
      password,
      tls: true,
      tls_ca: ca,
      tls_cert: cert,
      tls_key: key,
      tls_skip_verify: true,
      username,
    });
  };

  addPostgresql = (serverApi: Api, address: string, { password, username }: DatabaseUser) =>
    this.addService(serverApi, 'postgresql', `pg_lifecycle_${nameSuffix()}`, 5_432, {
      address,
      password,
      username,
    });

  connectServer = async () => {
    await this.request?.dispose();
    this.request = await playwrightRequest.newContext({
      baseURL: 'https://127.0.0.1:5443',
      ignoreHTTPSErrors: true,
    });

    const serverApi = new Api(this.request);

    await expect(async () => {
      const { pmm_agent: pmmAgents } = await serverApi.inventoryApi.getAgents();

      expect(pmmAgents?.find(({ agent_id }) => agent_id === 'pmm-server')?.connected).toBe(true);
    }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.FIVE_MINUTES });

    return serverApi;
  };

  keyCheck = (container: string) =>
    this.postgresqlHelper.query(
      container,
      "SELECT coalesce(settings->>'encryption_key_check', '') FROM settings",
      'pmm-managed',
    );

  keyId = (stored: string) => Buffer.from(stored.slice('pmm1$'.length), 'base64').readUInt32BE(1);

  logFilesContaining = (container: string, values: string[]) => {
    const patterns = values.map((value) => `-e ${CliHelper.shellQuote(value)}`).join(' ');
    const { code, stderr, stdout } = this.cliHelper.execSilent(
      `docker exec ${container} grep -rlF ${patterns} /srv/logs`,
    );

    if (grepFailed(code, stderr)) throw new Error(`Searching the logs of ${container} failed: ${stderr}`);

    return stdout.trim().split('\n').filter(Boolean);
  };

  // The log survives restarts and container re-creation, so a check counts the lines a step added.
  managedLogLines = (container: string, text: string) => {
    const { code, stderr, stdout } = this.cliHelper.execSilent(
      `docker exec ${container} grep -F ${CliHelper.shellQuote(text)} /srv/logs/pmm-managed.log`,
    );

    if (grepFailed(code, stderr)) {
      throw new Error(`Searching the pmm-managed log of ${container} failed: ${stderr}`);
    }

    return stdout.split('\n').filter(Boolean);
  };

  migrationBackups = (container: string) =>
    this.cliHelper
      .execSilent(
        `docker exec ${container} sh -c 'ls /srv/pmm-encryption-migration-backup-*.json 2>/dev/null || true'`,
      )
      .assertSuccess()
      .stdout.split('\n')
      .filter(Boolean);

  passwordKeyIds = (container: string) => [
    ...new Set(
      this.postgresqlHelper
        .queryRows<{ password: string }>(
          container,
          "SELECT password FROM agents WHERE password LIKE 'pmm1$%'",
          'pmm-managed',
        )
        .map(({ password }) => this.keyId(password)),
    ),
  ];

  plaintextSecrets = (container: string) =>
    this.postgresqlHelper.queryRows<{ field: string; id: string }>(
      container,
      plaintextSecretsQuery,
      'pmm-managed',
    );

  removeServer = async (volume: string) => {
    await this.request?.dispose();
    this.request = undefined;
    this.cliHelper.removeContainer(lifecycleServer);
    this.cliHelper.execSilent(`docker volume rm -f ${volume}`).assertSuccess();
  };

  // supervisorctl exits non-zero when pmm-managed refuses to start, which is what the caller waits for.
  restartManaged = (container: string) =>
    this.cliHelper.execSilent(`docker exec ${container} supervisorctl restart pmm-managed`);

  rotate = (container: string, flags = '') =>
    this.cliHelper.execSilent(`docker exec ${container} pmm-encryption-rotation ${flags}`);

  secretsFingerprint = (container: string) =>
    this.postgresqlHelper.query(container, secretsFingerprintQuery, 'pmm-managed');

  startServer = (image: string, volume: string, { env = {}, mounts = [], platform }: ServerOptions = {}) => {
    this.cliHelper.removeContainer(lifecycleServer);

    const variables = {
      GF_SECURITY_ADMIN_PASSWORD: process.env.ADMIN_PASSWORD || 'admin',
      PMM_DEBUG: '1',
      PMM_ENABLE_TELEMETRY: '0',
      ...env,
    };

    this.dockerHelper.startContainer(
      lifecycleServer,
      [
        ...(platform ? [`--platform ${platform}`] : []),
        '-p 5443:8443',
        `-v ${volume}:/srv`,
        ...mounts.map((mount) => `-v ${mount}`),
        ...Object.entries(variables).map(([name, value]) => `-e ${name}=${CliHelper.shellQuote(value)}`),
        image,
      ].join(' '),
    );
  };

  storedS3Config = (container: string, locationId: string) =>
    this.storedRow<S3LocationConfig>(
      container,
      `SELECT s3_config->>'access_key' AS access_key, s3_config->>'secret_key' AS secret_key, s3_config->>'endpoint' AS endpoint, s3_config->>'bucket_name' AS bucket_name FROM backup_locations WHERE id = '${locationId}'`,
    );

  storedValkeyTls = (container: string, serviceId: string) =>
    this.storedRow<ValkeyTlsOptions>(
      container,
      `SELECT valkey_options->>'ssl_ca' AS ssl_ca, valkey_options->>'ssl_cert' AS ssl_cert, valkey_options->>'ssl_key' AS ssl_key FROM agents WHERE service_id = '${serviceId}' AND agent_type = 'valkey_exporter'`,
    );

  waitForExporters = async (serverApi: Api, services: LifecycleService[]) => {
    for (const { kind, serviceId } of services) {
      await serverApi.inventoryApi.waitForExporterRunning(serviceId, exporters[kind].type);
    }
  };

  waitForMetrics = async (serverApi: Api, services: Pick<LifecycleService, 'kind' | 'name'>[]) => {
    for (const { kind, name } of services) {
      await serverApi.prometheusApi.waitForNewValue(
        `${exporters[kind].metric}{service_name="${name}"}`,
        1,
        Timeouts.FIVE_MINUTES,
      );
    }
  };

  // Runs the step that starts pmm-managed and returns the refusal it logs.
  waitForRefusal = async (container: string, refusal: string, start: () => void) => {
    const refusals = this.managedLogLines(container, refusal).length;
    const completed = this.managedLogLines(container, migrationCompleted).length;

    start();
    await expect
      .poll(() => this.managedLogLines(container, refusal).length, {
        intervals: [Timeouts.TWO_SECONDS],
        message: `pmm-managed must log "${refusal}"`,
        timeout: Timeouts.FIVE_MINUTES,
      })
      .toBeGreaterThan(refusals);
    expect(this.managedLogLines(container, migrationCompleted), 'pmm-managed must not start').toHaveLength(
      completed,
    );

    return this.managedLogLines(container, refusal).at(-1) ?? '';
  };

  writeTlsFiles = (dir: string, serverName: string) =>
    this.cliHelper
      .execute(
        `rm -rf ${dir} && mkdir -p ${dir} && cd ${dir} && ` +
          'openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=pmm-qa-encryption-ca -keyout ca.key -out ca.crt && ' +
          `openssl req -newkey rsa:2048 -nodes -subj /CN=${serverName} -keyout server.key -out server.csr && ` +
          `echo subjectAltName=DNS:${serverName} > server.ext && ` +
          'openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -CAcreateserial -days 2 -extfile server.ext -out server.crt && ' +
          'openssl req -newkey rsa:2048 -nodes -subj /CN=pmm-encryption-client -keyout client.key -out client.csr && ' +
          'openssl x509 -req -in client.csr -CA ca.crt -CAkey ca.key -CAcreateserial -days 2 -out client.crt && ' +
          'cat server.crt server.key > server.pem && cat client.crt client.key > client.pem && chmod 644 *',
      )
      .assertSuccess();

  private addService = async (
    serverApi: Api,
    kind: LifecycleService['kind'],
    name: string,
    port: number,
    options: Record<string, unknown>,
  ): Promise<LifecycleService> => {
    const { node_id: nodeId, service_id: serviceId } = await serverApi.managementApi.addRemoteDatabase(
      kind,
      name,
      port,
      options,
    );
    const { agent_id: agentId } = await serverApi.inventoryApi.getServiceExporter(
      serviceId,
      exporters[kind].type,
    );

    return { agentId, kind, name, nodeId, serviceId };
  };

  private storedRow = <T>(container: string, query: string) => {
    const [row] = this.postgresqlHelper.queryRows<T>(container, query, 'pmm-managed');

    if (!row) throw new Error(`pmm-managed in ${container} has no row for: ${query}`);

    return row;
  };
}

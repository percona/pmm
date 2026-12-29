import { posix } from 'node:path';
import { expect } from '@playwright/test';
import { ChangeAgentType, inventoryChangeAgent } from '@helpers/pmm-admin';
import ExecReturn from '@support/types/exec-return.class';
import * as cli from '@helpers/cli-helper';
import { listRtaSessions } from '@helpers/pmm-api-helper';

const hbaBackup = '/tmp/pmm-qa-pg_hba.conf.orig';
const hbaBackupPath = '/tmp/pmm-qa-pg_hba.conf.path';
const tlsDir = '/tmp/pmm-qa-pg-tls';

/**
 * Build the change agent commands applying the same flags to a postgres_exporter and a QAN PostgreSQL agent
 *
 * @param   containerName   docker container running pmm-agent
 * @param   qanAgentType    QAN pg_stat_statements or pg_stat_monitor agent
 * @param   exporterId      postgres_exporter agent ID
 * @param   qanAgentId      QAN agent ID
 * @param   flags           flags to change
 */
export function changePgAgents(containerName: string, qanAgentType: ChangeAgentType, exporterId: string, qanAgentId: string, flags: string): string[] {
  return [
    inventoryChangeAgent(containerName, ChangeAgentType.PostgresExporter, exporterId, flags),
    inventoryChangeAgent(containerName, qanAgentType, qanAgentId, flags),
  ];
}

/**
 * Run SQL statements with psql as the postgres user over the local socket, each in its own transaction
 *
 * @param   containerName   docker container running PostgreSQL
 * @param   statements      SQL statements
 */
export async function psql(containerName: string, ...statements: string[]): Promise<ExecReturn> {
  const commands = statements.map((statement) => `-c ${cli.shellQuote(statement)}`).join(' ');

  return cli.exec(`docker exec --user postgres ${containerName} psql -v ON_ERROR_STOP=1 -qAt ${commands}`);
}

/**
 * Users the RTA PostgreSQL agent is connected as.
 * Every RTA query starts with the pmm_agent_rta CTE, so pg_stat_activity shows the agent's backends.
 *
 * @param   containerName   docker container running PostgreSQL
 */
export async function rtaBackendUsers(containerName: string): Promise<string[]> {
  const output = await psql(containerName, 'SELECT DISTINCT usename FROM pg_stat_activity WHERE query LIKE \'WITH pmm_agent_rta AS%\'');
  await output.assertSuccess();

  return output.getStdOutLines().map((line) => line.trim()).filter(Boolean);
}

/**
 * Wait until the RTA PostgreSQL agent is connected as one user only and the service's RTA session runs
 *
 * @param   containerName   docker container running PostgreSQL
 * @param   serviceId       PostgreSQL service ID
 * @param   username        user the agent should be connected as
 */
export async function expectRtaConnectedAs(containerName: string, serviceId: string, username: string) {
  await expect(async () => {
    expect(await rtaBackendUsers(containerName), 'Users the RTA agent is connected as').toEqual([username]);
    const session = (await listRtaSessions()).find((rtaSession) => rtaSession.service_id === serviceId);
    expect(session?.status, `RTA session of service ${serviceId}`).toEqual('SESSION_STATUS_RUNNING');
  }).toPass({ intervals: [2_000], timeout: 60_000 });
}

/**
 * Path of the pg_hba.conf the running server reads
 *
 * @param   containerName   docker container running PostgreSQL
 */
async function hbaFile(containerName: string): Promise<string> {
  const output = await psql(containerName, 'SHOW hba_file');
  await output.assertSuccess();

  return output.stdout.trim();
}

/**
 * Restart PostgreSQL through the image's postgresql unit and wait until it accepts connections
 *
 * @param   containerName   docker container running PostgreSQL
 */
export async function restartPostgres(containerName: string) {
  await (await cli.exec(`docker exec ${containerName} systemctl restart postgresql`)).assertSuccess();
  await expect(async () => {
    await (await cli.exec(`docker exec --user postgres ${containerName} pg_isready -q`)).assertSuccess();
  }).toPass({ intervals: [2_000], timeout: 60_000 });
}

/**
 * Set the authentication method of the TCP loopback lines of pg_hba.conf and reload it
 *
 * @param   containerName   docker container running PostgreSQL
 * @param   from            method to replace, e.g. trust
 * @param   to              new method, e.g. md5
 */
export async function setLoopbackAuth(containerName: string, from: string, to: string) {
  const hba = await hbaFile(containerName);

  await (await cli.exec(
    `docker exec --user postgres ${containerName} sed -i -E 's#^(host[[:space:]]+all[[:space:]]+all[[:space:]]+(127\\.0\\.0\\.1/32|::1/128)[[:space:]]+)${from}$#\\1${to}#' ${hba}`,
  )).assertSuccess();
  await (await psql(containerName, 'SELECT pg_reload_conf()')).assertSuccess();
}

/**
 * Turn on SSL with a fresh CA, server and client certificate, and accept TCP connections over SSL only.
 * The local socket is left as it is. {@link restoreHba} accepts plain TCP connections again; SSL stays on.
 *
 * @param   containerName   docker container running PostgreSQL
 * @return  paths of the CA, client certificate and client key for the agents' TLS flags
 */
export async function enableServerTls(containerName: string) {
  const hba = await hbaFile(containerName);

  // cli.exec drops newlines, so the steps are chained on one line.
  await (await cli.exec(`docker exec ${containerName} sh -ceu '${[
    `rm -rf ${tlsDir}`,
    `mkdir -p ${tlsDir}`,
    `cd ${tlsDir}`,
    'openssl req -x509 -nodes -newkey rsa:2048 -days 3650 -subj /CN=pmm-qa-ca -keyout ca.key -out ca.crt',
    'openssl req -nodes -newkey rsa:2048 -subj /CN=localhost -keyout server.key -out server.csr',
    'openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -set_serial 01 -days 3650 -out server.crt',
    'openssl req -nodes -newkey rsa:2048 -subj /CN=pmm -keyout client.key -out client.csr',
    'openssl x509 -req -in client.csr -CA ca.crt -CAkey ca.key -set_serial 02 -days 3650 -out client.crt',
    `chown -R postgres:postgres ${tlsDir}`,
    `chmod 700 ${tlsDir}`,
    `chmod 600 ${tlsDir}/ca.key ${tlsDir}/server.key ${tlsDir}/client.key`,
  ].join(' && ')}'`)).assertSuccess();

  // The server's own pair goes to the data directory, so a later run replacing the /tmp files cannot break a restart.
  const data = posix.dirname(hba);
  await (await cli.exec(`docker exec --user postgres ${containerName} cp -p ${tlsDir}/server.crt ${tlsDir}/server.key ${data}/`)).assertSuccess();
  await (await psql(
    containerName,
    'ALTER SYSTEM SET ssl = on',
    `ALTER SYSTEM SET ssl_cert_file = '${data}/server.crt'`,
    `ALTER SYSTEM SET ssl_key_file = '${data}/server.key'`,
  )).assertSuccess();
  await (await cli.exec(
    // A backup left by an interrupted run is the original: never overwrite it with an SSL-only file.
    `docker exec --user postgres ${containerName} sh -ceu 'test -f ${hbaBackup} || cp -p ${hba} ${hbaBackup}; echo ${hba} > ${hbaBackupPath}; sed -i -E "s/^host([[:space:]])/hostssl\\1/" ${hba}'`,
  )).assertSuccess();
  await restartPostgres(containerName);

  return {
    ca: `${tlsDir}/ca.crt`, cert: `${tlsDir}/client.crt`, key: `${tlsDir}/client.key`,
  };
}

/**
 * Serve the server certificate {@link enableServerTls} made, or one from a CA the agents were not given,
 * and restart PostgreSQL to load it
 *
 * @param   containerName   docker container running PostgreSQL
 * @param   trusted         false for a certificate the CA from enableServerTls does not verify
 */
export async function serveServerCertificate(containerName: string, trusted: boolean) {
  const source = trusted ? tlsDir : `${tlsDir}/untrusted`;

  if (!trusted) {
    await (await cli.exec(`docker exec ${containerName} sh -ceu '${[
      `rm -rf ${source}`,
      `mkdir -p ${source}`,
      `cd ${source}`,
      'openssl req -x509 -nodes -newkey rsa:2048 -days 3650 -subj /CN=pmm-qa-untrusted-ca -keyout ca.key -out ca.crt',
      'openssl req -nodes -newkey rsa:2048 -subj /CN=localhost -keyout server.key -out server.csr',
      'openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -set_serial 01 -days 3650 -out server.crt',
      `chown -R postgres:postgres ${source}`,
      `chmod 600 ${source}/ca.key ${source}/server.key`,
    ].join(' && ')}'`)).assertSuccess();
  }

  const output = await psql(containerName, 'SHOW ssl_cert_file', 'SHOW ssl_key_file');
  await output.assertSuccess();
  const [certFile, keyFile] = output.getStdOutLines().map((line) => line.trim()).filter(Boolean);
  await (await cli.exec(`docker exec --user postgres ${containerName} sh -ceu 'cp -p ${source}/server.crt ${certFile} && cp -p ${source}/server.key ${keyFile}'`)).assertSuccess();
  await restartPostgres(containerName);
}

/**
 * Put back the pg_hba.conf {@link enableServerTls} replaced, when there is one, and restart PostgreSQL to apply it
 *
 * @param   containerName   docker container running PostgreSQL
 */
export async function restoreHba(containerName: string) {
  const noBackup = 3;
  // The path is read from the file enableServerTls saved, not from psql: the server may be down.
  const output = await cli.exec(`docker exec --user postgres ${containerName} sh -c 'test -f ${hbaBackup} || exit ${noBackup}; mv ${hbaBackup} "$(cat ${hbaBackupPath})"'`);
  if (output.code === noBackup) return;

  await output.assertSuccess();
  await restartPostgres(containerName);
}

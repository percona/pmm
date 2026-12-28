import { expect } from '@playwright/test';
import ExecReturn from '@support/types/exec-return.class';
import * as cli from '@helpers/cli-helper';
import { psConnection } from '@helpers/constants';
import { searchRtaQueries } from '@helpers/pmm-api-helper';

const rootCredentials = `-u ${psConnection.username} -p${psConnection.password}`;
// The grants the RTA MySQL documentation asks for, so the tests also prove they are enough.
const rtaGrants = 'SELECT, PROCESS, REPLICATION CLIENT, RELOAD';

/**
 * Run SQL statements with the mysql client as root
 *
 * @param   containerName   docker container running MySQL
 * @param   sql             SQL statements; must not contain double quotes
 */
export async function query(containerName: string, sql: string): Promise<ExecReturn> {
  return cli.exec(`docker exec ${containerName} mysql ${rootCredentials} -e "${sql}"`);
}

/**
 * Create a user with the grants the RTA MySQL agent needs, dropping an existing one first
 *
 * @param   containerName   docker container running MySQL
 * @param   username        user name
 * @param   password        password
 * @param   requirement     optional account requirement, e.g. REQUIRE X509
 */
export async function createRtaUser(containerName: string, username: string, password: string, requirement = '') {
  await (await query(
    containerName,
    `DROP USER IF EXISTS '${username}'@'%'; CREATE USER '${username}'@'%' IDENTIFIED BY '${password}' ${requirement};`
      + ` GRANT ${rtaGrants} ON *.* TO '${username}'@'%';`,
  )).assertSuccess();
}

/**
 * Run a 20-second query and wait until RTA reports it for the service.
 * The marker is a string literal because the MySQL 8.0 client strips comments.
 *
 * @param   containerName   docker container running MySQL
 * @param   serviceId       MySQL service ID
 * @param   marker          text the query selects
 */
export async function expectRtaCollects(containerName: string, serviceId: string, marker: string) {
  await (await cli.exec(`docker exec -d ${containerName} mysql ${rootCredentials} -e "SELECT '${marker}', SLEEP(20)"`)).assertSuccess();
  await expect(async () => {
    expect((await searchRtaQueries(serviceId)).map((rtaQuery) => rtaQuery.query_text).join('\n'), `RTA did not report ${marker}`).toContain(marker);
  }).toPass({ intervals: [2_000], timeout: 30_000 });
}

/**
 * Wait until the RTA MySQL agent's own connection uses the user and connection type, whatever PMM Server stored.
 * The agent keeps one connection open and tags its statements, which is how the connection is found.
 *
 * @param   containerName   docker container running MySQL
 * @param   username        user the agent should be connected as
 * @param   connectionType  TCP/IP, or SSL/TLS for an encrypted connection
 */
export async function expectRtaConnectedAs(containerName: string, username: string, connectionType: 'TCP/IP' | 'SSL/TLS') {
  await expect(async () => {
    const output = await cli.exec(`docker exec ${containerName} mysql ${rootCredentials} -N -B -e "${[
      'SELECT DISTINCT CONCAT(t.PROCESSLIST_USER, \' \', t.CONNECTION_TYPE) FROM performance_schema.threads t',
      'JOIN performance_schema.events_statements_history h USING (THREAD_ID)',
      'WHERE h.SQL_TEXT LIKE \'%pmm-agent:rta%\' AND t.PROCESSLIST_ID <> CONNECTION_ID()',
    ].join(' ')}"`);
    await output.assertSuccess();
    expect(output.getStdOutLines().map((line) => line.trim()).filter(Boolean), 'User and connection type of the RTA agent').toEqual([`${username} ${connectionType}`]);
  }).toPass({ intervals: [3_000], timeout: 60_000 });
}

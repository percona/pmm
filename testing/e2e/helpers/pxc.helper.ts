import CliHelper from '@helpers/cli.helper';

// The PXC nodes and ProxySQL of pmm-framework's pxc_proxysql_pmm_<version> container.
export default class PxcHelper {
  constructor(private readonly cliHelper: CliHelper) {}

  getProxySqlWriterPort = (container: string) =>
    this.cliHelper
      .execSilent(
        `docker exec ${container} mysql -uadmin -padmin -h127.0.0.1 -P6032 -N -e "SELECT port FROM runtime_mysql_servers WHERE status = 'ONLINE' AND hostgroup_id = (SELECT writer_hostgroup FROM runtime_mysql_galera_hostgroups)"`,
      )
      .stdout.trim();

  // pmm-framework's load ends when ProxySQL moves the writer, which a stopped and restarted node can do.
  restartWorkload = (container: string) => {
    const sysbench =
      'sysbench --mysql-db=sbtest --mysql-user=proxysql_user --mysql-password=passw0rd --mysql-host=127.0.0.1 --mysql-port=6033 --db-driver=mysql --threads=1 --tables=10 --table-size=1000 /usr/share/sysbench';

    this.cliHelper.execute(`docker exec ${container} pkill -f "[o]ltp_read_"`);

    for (const [lua, log] of [
      ['oltp_read_only.lua --time=12000', 'read-only'],
      ['oltp_read_write.lua --time=0', 'read-write'],
    ]) {
      this.cliHelper
        .execute(
          `docker exec --detach ${container} sh -c "${sysbench}/${lua} run > /tmp/workload-${log}.log 2>&1"`,
        )
        .assertSuccess();
    }
  };

  // A second mysqld on the same datadir crashes the running one, so start it only when none runs.
  // The path goes through $f so that pgrep does not match this shell's own command line.
  startNode = (container: string, node: number) =>
    this.cliHelper
      .execute(
        `docker exec --detach ${container} sh -c 'f=/var/lib/pxc/node${node}.cnf; pgrep -f "defaults-file=[/]var/lib/pxc/node${node}[.]cnf" || exec mysqld --defaults-file=$f'`,
      )
      .assertSuccess();

  stopNode = (container: string, node: number) =>
    this.cliHelper
      .execute(`docker exec ${container} mysqladmin -uroot -S /var/lib/pxc/node${node}/mysql.sock shutdown`)
      .assertSuccess();
}

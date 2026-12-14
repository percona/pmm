# PMM Client service user and permissions

The `pmm-agent` service that the RPM and DEB packages install runs as the `pmm-agent` system user, not as `root`. Most monitoring needs nothing else. This page lists the features that need more access on the host and shows how to grant it.

Earlier versions of PMM Client ran the service as `root`. When you upgrade from one of them, the package switches the service to the `pmm-agent` user. In `/usr/local/percona/pmm`, that user owns the `config`, `collectors`, `tmp` and `data` directories, and the PMM Client binaries belong to `root`. Features that depended on `root` stop until you complete the steps on this page.

PMM Client that you install from a [binary package](binary_package.md) has no service: `pmm-agent` runs as the user who starts it. The PMM Client [Docker image](docker.md) runs `pmm-agent` as the `pmm-agent` user.

## Features that need more access

Most monitoring only connects to the database and needs no extra steps. This includes metrics for the operating system, MySQL, MongoDB and PostgreSQL, and Query Analytics that reads from the database, such as PostgreSQL `pg_stat_statements` or the MongoDB profiler.

The following table lists the features that need more. They read files that belong to the database or to `root`, manage database services, or connect to MySQL as the operating system user:

| Feature | What to do |
|---------|------------|
| MySQL Query Analytics from the slow query log, and rotation of the log by PMM Client | [Give the service access to the MySQL slow query log](#give-access-to-the-mysql-slow-query-log). |
| MySQL monitoring with an account that uses socket authentication | [Connect with a MySQL account that has a password](#connect-with-a-mysql-account-that-has-a-password). |
| MongoDB monitoring over a Unix socket | [Give the service access to the MongoDB socket](#give-access-to-the-mongodb-socket-and-log-file). |
| MongoDB Query Analytics from the log file (`mongolog`) | [Give the service access to the MongoDB log file](#give-access-to-the-mongodb-socket-and-log-file). |
| MongoDB monitoring with Kerberos (GSSAPI) authentication | [Give the `pmm-agent` user a keytab that it can read](../../use/commands/pmm-admin/inventory.md#set-the-variable-in-the-pmm-agent-environment). |
| Valkey monitoring over a Unix socket | [Give the service access to the Valkey socket](#give-access-to-the-valkey-socket). |
| MySQL backup and restore in Backup Management | [Run the service as root](#run-the-service-as-root) on the host. |
| MongoDB physical restore in Backup Management | [Run the service as root](#run-the-service-as-root) on the host. |
| [MongoDB Operations](../../use/mongodb-operations.md) | [Run the service as root](#run-the-service-as-root) on the host. |

PMM Client also runs `pt-summary` and `pt-mysql-summary` as the `pmm-agent` user, so two reports show less than before:

- The **System Summary** panel on the [Node Summary](../../reference/dashboards/dashboard-node-summary.md) dashboard leaves out what only `root` can read, such as the system and memory module details from `dmidecode`, LVM volumes and hardware RAID controllers.
- The **Service Summary** panel on the [MySQL Instance Summary](../../reference/dashboards/dashboard-mysql-instance-summary.md) dashboard shows `(does not exist)` for MySQL log files in directories that the `pmm-agent` user can't access.

To get the full reports on a host, [run the service as root](#run-the-service-as-root).

All the steps on this page use systemd drop-in files in `/etc/systemd/system/pmm-agent.service.d/`. A drop-in file stays in place when you upgrade PMM Client.

## Give access to the MySQL slow query log

Query Analytics from the slow query log needs two kinds of access. PMM Client reads the log file, which MySQL creates so that only the `mysql` user and the `mysql` group can read it. PMM Client also [rotates the slow query log](connect-database/mysql/mysql.md#slow-query-log-rotation) when the file grows past its size limit, which is 1 GB by default. To rotate the file, PMM Client renames it, so the service needs write access to the directory that holds the log.

MySQL keeps the slow query log in its data directory by default. The `mysql` group can't create files there, and where the mode of the data directory is `700`, the group can't read the log either.

To give the `pmm-agent` service access, move the slow query log to a directory that the `mysql` group can write to, then add the `mysql` group to the service:
{.power-number}

1. Create the directory. If AppArmor confines MySQL in enforce mode, as with the MySQL packages from the Ubuntu repositories, [allow the directory in AppArmor](#allow-the-directory-in-apparmor) before you continue:

    ```sh
    sudo install -d -m 2770 -o mysql -g mysql /var/log/mysql-slow
    ```

2. Point MySQL to the new location:

    ```sql
    SET GLOBAL slow_query_log_file = '/var/log/mysql-slow/slow.log';
    ```

3. To keep the location after MySQL restarts, set `slow_query_log_file` in the MySQL configuration file as well.

4. Check that the slow query log is still enabled and uses the new location:

    ```sql
    SELECT @@slow_query_log, @@slow_query_log_file;
    ```

    The query returns `1` and the new location. If MySQL can't write to the new location, MySQL turns the slow query log off, and the query returns `0`. In that case, fix the cause, repeat step 2, and turn the slow query log on again with `SET GLOBAL slow_query_log = ON;`.

5. Create the file `/etc/systemd/system/pmm-agent.service.d/20-db-groups.conf` with the following content. If the directory doesn't exist, create it first with `sudo mkdir -p /etc/systemd/system/pmm-agent.service.d`. If the file already lists another group, put both groups on the same line, for example `SupplementaryGroups=mysql mongod`.

    ```ini
    [Service]
    SupplementaryGroups=mysql
    ```

6. Reload systemd and restart the service:

    ```sh
    sudo systemctl daemon-reload
    sudo systemctl restart pmm-agent
    ```

7. [Check that the service has access](#check-that-the-service-has-access).

### Keep the slow query log in the data directory

If you prefer to keep the slow query log where it is, skip the first four steps. This works only where the `mysql` group can enter the data directory. To check, run `sudo stat -c %A /var/lib/mysql`: the group needs `x`, as in `drwxr-x--x`.

PMM Client can't rotate the log in the data directory: rotation fails with a `permission denied` error in the `pmm-agent` log, and the slow query log keeps growing. Turn off rotation by PMM Client and [rotate the log yourself](connect-database/mysql/mysql.md#slow-query-log-rotation). To turn off rotation for a service that you already added, set a negative size limit with [`pmm-admin update`](../../use/commands/pmm-admin/update.md):

```sh
pmm-admin update mysql <service-name> --size-slow-logs=-1B
```

??? info "Limit the access to the slow query log only"
    Membership in the `mysql` group also enables the service to read other files that the group can read, such as the files in the MySQL data directory. To limit the service to the slow query log, use an access control list (ACL) on a dedicated directory instead of the group. This method needs the `setfacl` command from the `acl` package, and it also enables PMM Client to rotate the log.

    To set up the ACL:
    {.power-number}

    1. If you added the `mysql` group to the service earlier, remove it from `/etc/systemd/system/pmm-agent.service.d/20-db-groups.conf`.

    2. Create the directory, then give the `pmm-agent` user access to the directory and to the files that MySQL creates in it:

        ```sh
        sudo install -d -m 0750 -o mysql -g mysql /var/log/mysql-slow
        sudo setfacl -m u:pmm-agent:rwx /var/log/mysql-slow
        sudo setfacl -d -m u:pmm-agent:r /var/log/mysql-slow
        ```

        If the directory already holds the slow query log, give the user access to that file as well with `sudo setfacl -m u:pmm-agent:r /var/log/mysql-slow/slow.log`. If AppArmor confines MySQL in enforce mode, [allow the directory in AppArmor](#allow-the-directory-in-apparmor) as well.

    3. Point MySQL to the new location and reopen the log:

        ```sql
        SET GLOBAL slow_query_log_file = '/var/log/mysql-slow/slow.log';
        FLUSH NO_WRITE_TO_BINLOG SLOW LOGS;
        ```

    4. To keep the location after MySQL restarts, set `slow_query_log_file` in the MySQL configuration file as well.

    5. Reload systemd and restart the service:

        ```sh
        sudo systemctl daemon-reload
        sudo systemctl restart pmm-agent
        ```

### Allow the directory in AppArmor

With AppArmor in enforce mode, MySQL can write only to the locations that its profile allows. The profile of the MySQL packages from the Ubuntu repositories doesn't include the new directory, so MySQL can't create the slow query log there.

To allow the directory:
{.power-number}

1. Check whether AppArmor confines MySQL in enforce mode. If the command prints `/usr/sbin/mysqld (enforce)`, continue with the next step:

    ```sh
    sudo cat /proc/$(pidof mysqld)/attr/current
    ```

2. Add the following lines to the file `/etc/apparmor.d/local/usr.sbin.mysqld`:

    ```txt
    /var/log/mysql-slow/ r,
    /var/log/mysql-slow/** rw,
    ```

3. Reload the profile:

    ```sh
    sudo apparmor_parser -r /etc/apparmor.d/usr.sbin.mysqld
    ```

## Connect with a MySQL account that has a password

With socket authentication, MySQL accepts a connection over the Unix socket only from the operating system user whose name matches the MySQL account. The plugin is `auth_socket` in MySQL and Percona Server for MySQL, and `unix_socket` in MariaDB. On Debian and Ubuntu, the `root` account that the Percona Server for MySQL packages create uses it by default, and so does the `root` account in MariaDB.

A MySQL service that connects with such an account, for example one that you added with `--socket` and no `--username`, worked because the `pmm-agent` service ran as `root`. When the service runs as the `pmm-agent` user, MySQL rejects the connection with `Access denied for user 'root'@'localhost'`. The MySQL service stops reporting metrics, while `mysqld_exporter` can still show `Running`.

To restore monitoring, switch the MySQL service to an account that has a password:
{.power-number}

1. [Create a database account for PMM](connect-database/mysql/mysql.md#create-a-database-account-for-pmm).

2. List the agents, and note the agent ID of `mysqld_exporter` and of the Query Analytics agent of the MySQL service, which is `mysql_perfschema_agent` or `mysql_slowlog_agent`:

    ```sh
    pmm-admin list
    ```

3. Set the account on both agents. If the Query Analytics agent is `mysql_slowlog_agent`, use `qan-mysql-slowlog-agent` in the second command:

    ```sh
    pmm-admin inventory change agent mysqld-exporter <exporter-agent-id> --username=pmm --password=<password>
    pmm-admin inventory change agent qan-mysql-perfschema-agent <qan-agent-id> --username=pmm --password=<password>
    ```

4. [Check that the service has access](#check-that-the-service-has-access). The MySQL metrics return within a minute.

For all the options of the command, see [pmm-admin inventory change agent](../../use/commands/pmm-admin/inventory.md#pmm-admin-inventory-change-agent).

## Give access to the MongoDB socket and log file

PMM Client needs access to MongoDB files in two cases: when you add the MongoDB service with a Unix socket, and when you use the `mongolog` query source. MongoDB creates the socket and the log file so that only the user that runs MongoDB can use them, so membership in the MongoDB group is not enough on its own.

To give the `pmm-agent` service access:
{.power-number}

1. Find the group of the MongoDB log file. Use the path from `systemLog.path` in the MongoDB configuration file. With the Percona Server for MongoDB packages, the path is `/var/log/mongo/mongod.log` on RHEL-based systems and `/var/log/mongodb/mongod.log` on Debian-based systems:

    ```sh
    sudo stat -c %G /var/log/mongo/mongod.log
    ```

    The command prints `mongod` for Percona Server for MongoDB and the MongoDB Community RPM packages, and `mongodb` for the MongoDB Community DEB packages. If MongoDB doesn't write a log file, run the command on the socket instead, which is `/tmp/mongodb-27017.sock` by default.

2. Create the file `/etc/systemd/system/pmm-agent.service.d/20-db-groups.conf` with the following content, and replace `mongod` with the group from the previous step. If the group doesn't exist, the service doesn't start at all (`status=216/GROUP`), and PMM Client stops monitoring the host. If the directory doesn't exist, create it first with `sudo mkdir -p /etc/systemd/system/pmm-agent.service.d`. If the file already lists another group, put both groups on the same line, for example `SupplementaryGroups=mysql mongod`.

    ```ini
    [Service]
    SupplementaryGroups=mongod
    ```

3. To open the socket to the group, add the following setting to the `net` section of the MongoDB configuration file:

    ```yaml
    net:
      unixDomainSocket:
        filePermissions: 0770
    ```

4. To open the log file to the group, change its mode:

    ```sh
    sudo chmod 640 /var/log/mongo/mongod.log
    ```

5. Restart MongoDB, then reload systemd and restart the service:

    ```sh
    sudo systemctl restart mongod
    sudo systemctl daemon-reload
    sudo systemctl restart pmm-agent
    ```

6. [Check that the service has access](#check-that-the-service-has-access).

When MongoDB rotates its log with the default `rename` behavior, it creates a new log file that only the user that runs MongoDB can read, and `mongolog` stops. To keep the file and its mode, rotate the log with `logrotate` and the `copytruncate` option instead. This example uses the schedule from the global `logrotate` configuration. Replace the path with the path of your log file:

```txt
/var/log/mongo/mongod.log {
    rotate 3
    missingok
    copytruncate
    notifempty
}
```

With `copytruncate`, the lines that MongoDB writes between the copy and the truncation are lost.

## Give access to the Valkey socket

PMM Client needs access to the Valkey socket when you add the Valkey service with `--socket`. Valkey sets the mode of the socket from `unixsocketperm` in the Valkey configuration file, or from its umask when the setting is missing. With `700`, the example value in that file, only the user that runs Valkey can connect.

To give the `pmm-agent` service access:
{.power-number}

1. Find the group of the socket. Use the path from `unixsocket` in the Valkey configuration file:

    ```sh
    sudo stat -c %G /run/valkey.sock
    ```

2. Create the file `/etc/systemd/system/pmm-agent.service.d/20-db-groups.conf` with the following content, and replace `valkey` with the group from the previous step. If the group doesn't exist, the service doesn't start at all (`status=216/GROUP`), and PMM Client stops monitoring the host. If the directory doesn't exist, create it first with `sudo mkdir -p /etc/systemd/system/pmm-agent.service.d`. If the file already lists another group, put both groups on the same line, for example `SupplementaryGroups=mysql valkey`.

    ```ini
    [Service]
    SupplementaryGroups=valkey
    ```

3. To open the socket to the group, set the following in the Valkey configuration file:

    ```txt
    unixsocketperm 770
    ```

4. Restart Valkey to apply the setting. Then reload systemd and restart the service:

    ```sh
    sudo systemctl daemon-reload
    sudo systemctl restart pmm-agent
    ```

5. [Check that the service has access](#check-that-the-service-has-access).

## Run the service as root

Restoring a MySQL backup or a MongoDB physical backup stops and starts the database service and replaces its files, and MongoDB Operations requires `root`. On the hosts where you use MySQL backup and restore, MongoDB physical restore, or MongoDB Operations, run the `pmm-agent` service as `root`:
{.power-number}

1. Create the file `/etc/systemd/system/pmm-agent.service.d/99-root.conf` with the following content. If the directory doesn't exist, create it first with `sudo mkdir -p /etc/systemd/system/pmm-agent.service.d`.

    ```ini
    [Service]
    User=root
    Group=root
    ```

2. Reload systemd and restart the service:

    ```sh
    sudo systemctl daemon-reload
    sudo systemctl restart pmm-agent
    ```

3. Check which user runs the service:

    ```sh
    systemctl show pmm-agent -p User
    ```

    The command prints `User=root`.

### Return to the pmm-agent user

While the service runs as `root`, the files and directories that PMM Client creates belong to `root`, and the `pmm-agent` user can't replace them. If you only delete the drop-in file, the exporters and `vmagent` don't start.

To return to the `pmm-agent` user:
{.power-number}

1. Stop the service:

    ```sh
    sudo systemctl stop pmm-agent
    ```

2. Delete the file `/etc/systemd/system/pmm-agent.service.d/99-root.conf`.

3. Make the `pmm-agent` user the owner of the directories that the service writes to. If `paths.tempdir` in `pmm-agent.yaml` sets a temporary directory other than the default `tmp`, add that directory to the command:

    ```sh
    sudo chown -R pmm-agent:pmm-agent /usr/local/percona/pmm/config /usr/local/percona/pmm/collectors /usr/local/percona/pmm/tmp /usr/local/percona/pmm/data
    ```

4. Reload systemd and start the service:

    ```sh
    sudo systemctl daemon-reload
    sudo systemctl start pmm-agent
    ```

5. [Check that the service has access](#check-that-the-service-has-access). The first check prints `User=pmm-agent`.

## Check that the service has access

Run these checks after you upgrade PMM Client from a version that ran the service as `root`, and after each change that you make on this page:
{.power-number}

1. Check which user runs the service. The command prints `User=pmm-agent`, or `User=root` if you [run the service as root](#run-the-service-as-root). An empty `User=` means that the unit file sets no user, and the service runs as `root`:

    ```sh
    systemctl show pmm-agent -p User
    ```

2. Wait a minute, then look for access errors in the `pmm-agent` log. Each line starts with its time, and only the lines from after the upgrade or after your last change count. This check is the reliable one, because an agent can show `Running` while the database or the operating system refuses it:

    ```sh
    sudo journalctl -u pmm-agent --since "10 minutes ago" | grep -i -E "permission denied|access denied"
    ```

3. Check the status of the agents. In the **Agents** list, the agents show `Running`:

    ```sh
    pmm-admin status
    ```

    If `mysql_slowlog_agent` shows `Waiting` and the log has no access errors, check that the slow query log is on in MySQL: `SELECT @@slow_query_log;` returns `1` when it is on.

## Keep access after an upgrade

Make your changes in drop-in files, as the steps on this page do. The upgrade replaces a modified `/usr/lib/systemd/system/pmm-agent.service`. On RPM-based systems, it saves your version as `pmm-agent.service.rpmsave`. On Debian-based systems, it keeps no copy. A unit file that you created as `/etc/systemd/system/pmm-agent.service` takes precedence over the packaged one, so the service keeps the user that your file sets.

The service must be able to read and write `/usr/local/percona/pmm/config/pmm-agent.yaml`. If you replace this file, keep `pmm-agent` as its owner.

If you [encrypt the configuration file](../../admin/security/client_config_encryption.md), the service must also be able to read the key file, and the upgrade doesn't change its owner. Before you upgrade, make the `pmm-agent` user the owner of the key file. Otherwise, the service exits with `unable to get RSA key from KeyFile` and restarts in a loop, and PMM Client stops monitoring the host. Replace the path with the path of your key file:

```sh
sudo chown pmm-agent:pmm-agent /etc/pmm-agent-key.pem
```

The upgrade changes the owner of the default temporary directory, `/usr/local/percona/pmm/tmp`, and of no other temporary directory. If `paths.tempdir` in `pmm-agent.yaml` sets another directory, the exporters don't start after the upgrade. The `pmm-agent` log shows `Failed to start Agent` with `permission denied`. Make the `pmm-agent` user the owner of that directory, then restart the service. Replace `<tempdir>` with the path of the directory:

```sh
sudo chown -R pmm-agent:pmm-agent <tempdir>
sudo systemctl restart pmm-agent
```

## Next steps

- [Connect MySQL databases to PMM](connect-database/mysql/mysql.md)
- [Connect MongoDB databases to PMM](connect-database/mongodb.md)
- [Upgrade PMM Client](../../pmm-upgrade/upgrade_client.md)

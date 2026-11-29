# PMM Client service user and permissions

Starting with PMM 3.12.0, the `pmm-agent` service that the RPM and DEB packages install runs as the `pmm-agent` system user, not as `root`. Most monitoring needs nothing else. This page lists the features that need more access on the host and shows how to grant it.

Earlier versions of PMM Client ran the service as `root`. When you upgrade from one of them, the package switches the service to the `pmm-agent` user and makes that user the owner of `/usr/local/percona/pmm`. Features that depended on `root` stop until you complete the steps on this page.

PMM Client that you install from a [binary package](binary_package.md) has no service: `pmm-agent` runs as the user who starts it. The PMM Client [Docker image](docker.md) runs `pmm-agent` as the `pmm-agent` user.

## Features that need more access

Monitoring that only connects to the database needs no extra steps. This includes metrics for the operating system, MySQL, MongoDB and PostgreSQL, and Query Analytics that reads from the database, such as PostgreSQL `pg_stat_statements` or the MongoDB profiler.

The following table lists the features that read files that belong to the database, or that manage database services:

| Feature | What to do |
|---------|------------|
| MySQL Query Analytics from the slow query log | [Give the service access to the MySQL slow query log](#give-access-to-the-mysql-slow-query-log). |
| Slow query log rotation by PMM Client | [Move the slow query log to a directory that the service can write to](#enable-pmm-client-to-rotate-the-slow-query-log). |
| MongoDB monitoring over a Unix socket | [Give the service access to the MongoDB socket](#give-access-to-the-mongodb-socket-and-log-file). |
| MongoDB Query Analytics from the log file (`mongolog`) | [Give the service access to the MongoDB log file](#give-access-to-the-mongodb-socket-and-log-file). |
| MySQL backup and restore in Backup Management | [Run the service as root](#run-the-service-as-root) on the host. |
| MongoDB physical restore in Backup Management | [Run the service as root](#run-the-service-as-root) on the host. |
| [MongoDB Operations](../../use/mongodb-operations.md) | [Run the service as root](#run-the-service-as-root) on the host. |

All the steps on this page use systemd drop-in files in `/etc/systemd/system/pmm-agent.service.d/`. A drop-in file stays in place when you upgrade PMM Client.

## Give access to the MySQL slow query log

MySQL creates the slow query log so that only the `mysql` user and the `mysql` group can read it. To give the `pmm-agent` service access, add the `mysql` group to the service:
{.power-number}

1. Create the file `/etc/systemd/system/pmm-agent.service.d/20-db-groups.conf` with the following content:

    ```ini
    [Service]
    SupplementaryGroups=mysql
    ```

2. Reload systemd and restart the service:

    ```sh
    sudo systemctl daemon-reload
    sudo systemctl restart pmm-agent
    ```

3. Check the status of the agents:

    ```sh
    pmm-admin status
    ```

    In the **Agents** list, the status of `mysql_slowlog_agent` changes from `Waiting` to `Running`.

### Enable PMM Client to rotate the slow query log

PMM Client [rotates the slow query log](connect-database/mysql/mysql.md#slow-query-log-rotation) when the file grows past the `--size-slow-logs` limit, which is 1 GB by default. To rotate the file, PMM Client renames it, so the service needs write access to the directory that holds the log.

MySQL keeps the slow query log in its data directory by default, where the `mysql` group can't create files. Rotation then fails with a `permission denied` error in the `pmm-agent` log, and the slow query log keeps growing. Query Analytics keeps working.

To enable rotation, move the slow query log to a directory that the `mysql` group can write to:
{.power-number}

1. Create the directory:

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

!!! caution "AppArmor and SELinux"
    If AppArmor or SELinux confines MySQL on the host, MySQL can write only to the locations that its policy allows. If MySQL can't write to the new location, MySQL turns the slow query log off. Choose a directory that the policy allows, or add the directory to the policy.

If you prefer to keep the slow query log where it is, turn off rotation by PMM Client and [rotate the log yourself](connect-database/mysql/mysql.md#slow-query-log-rotation).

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

    3. Point MySQL to the new location and reopen the log:

        ```sql
        SET GLOBAL slow_query_log_file = '/var/log/mysql-slow/slow.log';
        FLUSH NO_WRITE_TO_BINLOG SLOW LOGS;
        ```

    4. Reload systemd and restart the service:

        ```sh
        sudo systemctl daemon-reload
        sudo systemctl restart pmm-agent
        ```

## Give access to the MongoDB socket and log file

PMM Client needs access to MongoDB files in two cases: when you add the MongoDB service with a Unix socket, and when you use the `mongolog` query source. With the Percona Server for MongoDB packages, only the `mongod` user can use the socket and read the log file, so membership in the `mongod` group is not enough on its own.

To give the `pmm-agent` service access:
{.power-number}

1. Create the file `/etc/systemd/system/pmm-agent.service.d/20-db-groups.conf` with the following content. If the file already lists the `mysql` group, put both groups on the same line: `SupplementaryGroups=mysql mongod`.

    ```ini
    [Service]
    SupplementaryGroups=mongod
    ```

2. To open the socket to the `mongod` group, add the following setting to the `net` section of the MongoDB configuration file:

    ```yaml
    net:
      unixDomainSocket:
        filePermissions: 0770
    ```

3. To open the log file to the `mongod` group, change its mode. Use the path from `systemLog.path` in the MongoDB configuration file:

    ```sh
    sudo chmod 640 /var/log/mongo/mongod.log
    ```

4. Restart MongoDB, then reload systemd and restart the service:

    ```sh
    sudo systemctl restart mongod
    sudo systemctl daemon-reload
    sudo systemctl restart pmm-agent
    ```

5. Check the status of the agents:

    ```sh
    pmm-admin status
    ```

    In the **Agents** list, `mongodb_exporter` shows `Running`. If you use the `mongolog` query source, `mongodb_mongolog_agent` shows `Running` too.

When MongoDB rotates its log with the default `rename` behavior, it creates a new log file that only the `mongod` user can read, and `mongolog` stops. To keep the file and its mode, rotate the log with `logrotate` and the `copytruncate` option instead. This example uses the schedule from the global `logrotate` configuration:

```txt
/var/log/mongo/mongod.log {
    rotate 3
    missingok
    copytruncate
    notifempty
}
```

## Run the service as root

Restoring a MySQL backup or a MongoDB physical backup stops and starts the database service and replaces its files, and MongoDB Operations requires `root`. On the hosts where you use MySQL backup and restore, MongoDB physical restore, or MongoDB Operations, run the `pmm-agent` service as `root`:
{.power-number}

1. Create the file `/etc/systemd/system/pmm-agent.service.d/99-root.conf` with the following content:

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

To return to the `pmm-agent` user, delete the file, then reload systemd and restart the service.

## Check the service after an upgrade

After you upgrade PMM Client from a version that ran the service as `root`, check the service on each host:
{.power-number}

1. Check which user runs the service. The command prints `User=pmm-agent`, or `User=root` if you created the drop-in file from the previous section:

    ```sh
    systemctl show pmm-agent -p User
    ```

2. Check the status of the agents. An agent that can't read a file that it needs, such as `mysql_slowlog_agent` without access to the slow query log, shows a status other than `Running`:

    ```sh
    pmm-admin status
    ```

3. Look for permission errors in the `pmm-agent` log:

    ```sh
    sudo journalctl -u pmm-agent --since "10 minutes ago" | grep "permission denied"
    ```

!!! hint "Keep your changes in drop-in files"
    On RPM-based systems, the upgrade replaces a modified `/usr/lib/systemd/system/pmm-agent.service` and saves your version as `pmm-agent.service.rpmsave`. A unit file that you created as `/etc/systemd/system/pmm-agent.service` takes precedence over the packaged one, so the service keeps the user that your file sets.

The service must be able to read and write `/usr/local/percona/pmm/config/pmm-agent.yaml`. If you replace this file, keep `pmm-agent` as its owner.

## Next steps

- [Connect MySQL databases to PMM](connect-database/mysql/mysql.md)
- [Connect MongoDB databases to PMM](connect-database/mongodb.md)
- [Upgrade PMM Client](../../pmm-upgrade/upgrade_client.md)

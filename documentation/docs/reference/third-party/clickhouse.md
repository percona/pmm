# Use external ClickHouse with PMM

Use an external ClickHouse instance when you want PMM to store Query Analytics (QAN) data and logs outside the `pmm-server` container, on a host or cluster you manage yourself.

This applies to standalone PMM deployments. If you're running PMM HA Cluster, PMM's Helm chart deploys and manages ClickHouse for you automatically, using the [PMM HA environment variables](../../install-pmm/install-HA-clustered.md#pre-configured-ha-variables) instead of the ones on this page.

## Environment variables for external ClickHouse

PMM predefines certain flags that enable you to use ClickHouse parameters as environment variables.

To use ClickHouse as an external database instance, provide the following environment variables:

| Variable | Value | Description |
|----------|-------|--------------|
| `PMM_CLICKHOUSE_ADDR` | `hostname:port` | Host and port of the external ClickHouse database instance. |
| `PMM_CLICKHOUSE_HOST` | `hostname` | Hostname of the external ClickHouse database. |
| `PMM_CLICKHOUSE_PORT` | `port` | Port of the external ClickHouse database. |
| `PMM_CLICKHOUSE_USER` | `username` | Username to connect to the external ClickHouse database. |
| `PMM_CLICKHOUSE_PASSWORD` | `password` | User password to connect to the external ClickHouse database. |
| `PMM_CLICKHOUSE_DATASOURCE_USER` | `username` | Username for the [read-only Grafana data source user](#restrict-the-clickhouse-data-source-to-a-read-only-user), required in PMM 3.9.1 and later. |
| `PMM_CLICKHOUSE_DATASOURCE_PASSWORD` | `password` | Password for the [read-only Grafana data source user](#restrict-the-clickhouse-data-source-to-a-read-only-user), required in PMM 3.9.1 and later. |
| `PMM_DISABLE_BUILTIN_CLICKHOUSE` | `1` | Disables the built-in ClickHouse database instance. |

### Optional environment variables

| Variable | Value | Description |
|----------|-------|--------------|
| `PMM_CLICKHOUSE_DATABASE` | `database name` | Database name of the external ClickHouse database instance. |
| `PMM_CLICKHOUSE_OTEL_DATABASE` | `database name` | Name of the [database for logs](#prepare-the-otel-database-and-its-users). The default is `otel`. It must differ from the QAN database. |
| `PMM_CLICKHOUSE_OTEL_WRITER_PASSWORD` | `password` | Password of the `otel_writer` user, which writes logs. |
| `PMM_CLICKHOUSE_OTEL_READER_PASSWORD` | `password` | Password of the `otel_reader` user, which reads logs. |

To keep the passwords out of the container settings, [provide them in files](../../admin/security/credentials_as_files.md).
 
#### Example

To use ClickHouse as an external database instance, run PMM in docker or podman with the specified variables for external ClickHouse:

```sh
-e PMM_CLICKHOUSE_ADDR=<hostname>:<port>
-e PMM_CLICKHOUSE_DATABASE=<database-name>
-e PMM_CLICKHOUSE_USER=<username>
-e PMM_CLICKHOUSE_PASSWORD=<password>
-e PMM_CLICKHOUSE_DATASOURCE_USER=<datasource-username>
-e PMM_CLICKHOUSE_DATASOURCE_PASSWORD=<datasource-password>
-e PMM_DISABLE_BUILTIN_CLICKHOUSE=1
```

Alternatively, you can use the `PMM_CLICKHOUSE_HOST` and `PMM_CLICKHOUSE_PORT` variables instead of `PMM_CLICKHOUSE_ADDR`.

```sh
-e PMM_CLICKHOUSE_HOST=<hostname>
-e PMM_CLICKHOUSE_PORT=<port>
-e PMM_CLICKHOUSE_DATABASE=<database-name>
-e PMM_CLICKHOUSE_USER=<username>
-e PMM_CLICKHOUSE_PASSWORD=<password>
-e PMM_CLICKHOUSE_DATASOURCE_USER=<datasource-username>
-e PMM_CLICKHOUSE_DATASOURCE_PASSWORD=<datasource-password>
-e PMM_DISABLE_BUILTIN_CLICKHOUSE=1
```

## Restrict the ClickHouse data source to a read-only user

As of PMM 3.9.1, the Grafana ClickHouse data source connects as a dedicated, read-only user instead of the privileged account PMM's Query Analytics service uses to write data into ClickHouse. 

This limits what a signed-in Grafana user can do through the data source, even one with the lowest-privilege [Viewer role](../../admin/roles/index.md).

Before upgrading to PMM 3.9.1, check whether you need to create this user yourself:

=== "Built-in ClickHouse"

    PMM creates and provisions this user for you automatically. No action is required.

=== "External ClickHouse"
 
    Before upgrading to PMM 3.9.1, complete the steps to keep the data source working:
    {.power-number}

    1. In your ClickHouse server configuration (`config.xml` or a drop-in file under `config.d/`), confirm that both settings are enabled:

        ```xml
        <access_control_improvements>
            <settings_constraints_replace_previous>true</settings_constraints_replace_previous>
            <select_from_system_db_requires_grant>true</select_from_system_db_requires_grant>
        </access_control_improvements>
        ```

        Both are enabled by default from ClickHouse 25.3. You only need to make changes if you are running an older version or have overridden these defaults.

        | Setting | Purpose |
        |---|---|
        | `settings_constraints_replace_previous` | Required for `CHANGEABLE_IN_READONLY` to work in step 2. Without it, `CREATE USER` fails with `NOT_IMPLEMENTED`. |
        | `select_from_system_db_requires_grant` | Prevents the read-only user from reading `system.query_log`, which contains the SQL text of every query run on the instance. |

        Restart ClickHouse after changing these settings. `SYSTEM RELOAD CONFIG` and `SYSTEM RELOAD USERS` do not reload `access_control_improvements`.

    2. Run the following on your external ClickHouse instance to create a dedicated read-only user for PMM. Make sure to replace `your-password` with a [strong, randomly generated password](#enhance-clickhouse-security-for-pmm) and its SHA256 hash:

        ```sql
        CREATE USER grafana IDENTIFIED WITH sha256_password BY 'your-password'
        SETTINGS readonly = 1, max_execution_time CHANGEABLE_IN_READONLY;
 
        GRANT SELECT ON pmm.* TO grafana;
        ```

        If you set `PMM_CLICKHOUSE_DATABASE` to something other than `pmm`, grant `SELECT` on that database instead. Grant nothing beyond `SELECT`. If you restrict the user by network, allow the PMM Server host, since Grafana connects from there.
 
        If you manage ClickHouse users through configuration files instead, use the XML equivalent:
 
        ```xml
        <clickhouse>
            <users>
                <grafana>
                    <password_sha256_hex>your-password-hash</password_sha256_hex>
                    <networks>
                        <ip>::/0</ip>
                    </networks>
                    <profile>readonly</profile>
                    <grants>
                        <query>GRANT SELECT ON pmm.*</query>
                    </grants>
                </grafana>
            </users>
            <profiles>
                <readonly>
                    <readonly>1</readonly>
                    <constraints>
                        <max_execution_time>
                            <changeable_in_readonly>1</changeable_in_readonly>
                        </max_execution_time>
                    </constraints>
                </readonly>
            </profiles>
        </clickhouse>
        ```

        Keep the `<grants>` list. Without it, ClickHouse gives the user every privilege, so the user can read all databases, including the one for logs. If you created this user from an earlier version of this example, add the list.

        `readonly = 1` prevents writes, DDL, and all setting changes. The only exception is `max_execution_time`: the Grafana ClickHouse plugin sets it on every query to enforce its query timeout. 
        
        Without `CHANGEABLE_IN_READONLY`, every query fails with *Cannot modify 'max_execution_time' setting in readonly mode`*. 
        
        Do not use `readonly = 2`. The [Grafana plugin documentation](https://grafana.com/docs/plugins/grafana-clickhouse-datasource/latest/configure/#clickhouse-user-and-permissions) advises against it.

    3. Set `PMM_CLICKHOUSE_DATASOURCE_USER` and `PMM_CLICKHOUSE_DATASOURCE_PASSWORD` to this user's credentials, as shown in the [previous example](#example). 
    
    This step is required. If you do not configure the new credentials, PMM cannot authenticate to ClickHouse after the upgrade.

    PMM will not fall back to the privileged `PMM_CLICKHOUSE_USER` account. This prevents the fallback from reopening the vulnerability that this fix addresses.
    
## Prepare the otel database and its users

PMM Server stores [logs from OpenTelemetry (OTEL)](../../use/opentelemetry-logs.md) in a separate ClickHouse database, `otel`. It creates the database when it starts, even while log storage is off. PMM doesn't collect logs yet, so the database stays empty until a later release. QAN doesn't depend on this database.

The built-in ClickHouse needs no preparation. On an external ClickHouse, prepare the database and its two users:
{.power-number}

1. Allow the user that you set in `PMM_CLICKHOUSE_USER` to create the `otel` database and its tables, and to read how much space the logs take. If this user already has all privileges, skip this step:

    ```sql
    GRANT CREATE DATABASE, CREATE TABLE, ALTER TABLE, SHOW, SELECT, INSERT ON otel.* TO <username>;
    GRANT SELECT ON system.parts TO <username>;
    GRANT SELECT ON system.disks TO <username>;
    GRANT SELECT ON system.storage_policies TO <username>;
    GRANT SELECT ON system.query_log TO <username>;
    ```

    PMM needs the first three `system` tables to [limit the stored logs](../../use/opentelemetry-logs.md#limit-the-stored-logs). It uses `system.query_log` to report inserts that ClickHouse refused.

    If this user must not create databases, leave out `CREATE DATABASE`, and create the database yourself:

    - On a single ClickHouse server, run `CREATE DATABASE otel;`.
    - For a [PMM HA Cluster](../../install-pmm/install-HA-clustered.md) with your own ClickHouse, all replicas must share one database. Generate a UUID with `SELECT generateUUIDv4();`, then run this statement on every replica with the same UUID:

        ```sql
        CREATE DATABASE otel UUID '<uuid>' ENGINE = Replicated('/clickhouse/databases/{uuid}', '{shard}', '{replica}');
        ```

    If you already use a database named `otel` for something else, set `PMM_CLICKHOUSE_OTEL_DATABASE` to a different name, and use that name in all statements on this page. PMM Server never deletes data from a table `logs` that it didn't create, and stops the collector while such a table is there. In a PMM HA Cluster, it also adds no tables to a database that isn't its own, and logs an error in `qan-api2.log`.

    If the database is missing or a privilege isn't granted, PMM Server logs the error in `qan-api2.log` and tries again every minute. QAN keeps working.

2. Create the user that writes logs and the user that reads them. Replace the passwords with [strong, randomly generated ones](#enhance-clickhouse-security-for-pmm):

    ```sql
    CREATE USER otel_writer IDENTIFIED WITH sha256_password BY 'your-writer-password'
    SETTINGS max_memory_usage = 1073741824, max_execution_time = 60, max_partitions_per_insert_block = 400;

    GRANT INSERT ON otel.logs TO otel_writer;

    CREATE USER otel_reader IDENTIFIED WITH sha256_password BY 'your-reader-password'
    SETTINGS readonly = 1, max_memory_usage = 1073741824, max_memory_usage_for_user = 1073741824,
        max_execution_time = 60 CHANGEABLE_IN_READONLY, max_threads = 2, max_concurrent_queries_for_user = 8;

    GRANT SELECT ON otel.logs TO otel_reader;
    ```

    Grant nothing else to these users. The limits keep log writes and searches from slowing down QAN. If you restrict the users by network, allow the PMM Server host.

3. Set `PMM_CLICKHOUSE_OTEL_WRITER_PASSWORD` and `PMM_CLICKHOUSE_OTEL_READER_PASSWORD` to the passwords of these users. If you set `PMM_ENABLE_OTEL=true` without both passwords, or with a password that equals its user name, PMM Server doesn't start.

4. If log storage is off, [turn it on](../../use/opentelemetry-logs.md#turn-log-storage-on-or-off). Without both passwords, PMM refuses the request with `OTEL can't be turned on`. If log storage was already on before you moved to the external ClickHouse, the collector stays off until both passwords are set.

5. [Check the status](../../use/opentelemetry-logs.md#check-the-status). If `last_error` isn't empty, use this table to find the cause:

    | Error | What to do |
    |-------|------------|
    | `the database otel or its table logs is missing` | Look for the cause in `qan-api2.log`, then repeat step 1. |
    | `an external ClickHouse needs both OTEL passwords` | Repeat steps 2 and 3. |
    | `the table otel.logs in ClickHouse is not PMM's` | Set `PMM_CLICKHOUSE_OTEL_DATABASE` to the name of another database, then repeat steps 1 and 2 with that name. |
    | `otel_writer can't insert into otel.logs` | Repeat step 2, and check the password in step 3. |
    | `PMM can't read system.parts`, or another `system` table | Grant `SELECT` on this table, as in step 1. |

The user of the Grafana data source, `PMM_CLICKHOUSE_DATASOURCE_USER`, must not read the `otel` database. Otherwise every user who can query this data source in Grafana can read the logs. PMM checks this every two minutes, and stops the collector while this user can read the logs. To fix it, [limit the user to the QAN database](#restrict-the-clickhouse-data-source-to-a-read-only-user).

If several PMM Servers share one ClickHouse, give each server its own database for logs. Otherwise the servers mix their logs, and each one can delete the logs of the others. Set `PMM_CLICKHOUSE_OTEL_DATABASE` to a different name on each server, and repeat the `GRANT` statements for each database with that name instead of `otel`. All servers use the same `otel_writer` and `otel_reader` users, so create the users once and set the same two passwords on every server. The `otel_reader` user can then read the logs of all servers.

## Enhance ClickHouse security for PMM

When configuring PMM to use an external ClickHouse instance, make sure to enforce robust security practices to protect sensitive data and prevent unauthorized access:

- enable SSL/TLS encryption for all connections
- ensure that your ClickHouse instance is properly secured and monitored
- disable empty passwords and plain text passwords
- define all ClickHouse users explicitly, including permissions, to prevent automatic creation of unsecured users without passwords.
- generate strong, random passwords for the dedicated PMM ClickHouse user. Use the following commands to generate a password and its SHA256 hash (useful for advanced ClickHouse configurations):

    ```sh
    PASSWORD=$(base64 < /dev/urandom | head -c12)
    echo "$PASSWORD" # note it down
    echo -n "$PASSWORD" | sha256sum | tr -d '-'
    ```

For more details, see the [ClickHouse user and roles settings](https://clickhouse.com/docs/operations/settings/settings-users).

## Troubleshooting

To troubleshoot issues, see the ClickHouse [troubleshooting documentation](https://clickhouse.com/docs/guides/troubleshooting).
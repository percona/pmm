> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Add databases with pmm-admin

Use `pmm-admin add` to add database services to PMM monitoring from the command line. This command supports MySQL, PostgreSQL, MongoDB, Valkey, ProxySQL, and HAProxy.

To add services through the web interface instead, see [Connect databases in the PMM UI](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/index.md). For programmatic access, see the [PMM API](https://docs.percona.com/percona-monitoring-and-management/3/api/index.md)

## Syntax

Run the `add` command in the format below. Keep in mind that `SERVICE_TYPE` is one of: `mysql`, `postgresql`, `mongodb`, `valkey`, `proxysql`, `haproxy`, `external`, `external-serverless`:

```bash
pmm-admin add <SERVICE_TYPE> [NAME] [ADDRESS] [FLAGS]
```

## Flag reference

Control connection settings, TLS, query collection, metric collectors, and service organization using the flags available for each database type:

### Connection flags

| Flag                                                         | MySQL | PG  | Mongo | Valkey | Proxy | HAProxy |
| ------------------------------------------------------------ | ----- | --- | ----- | ------ | ----- | ------- |
| `--username` (database username)                             | ✓     | ✓   | ✓     | ✓      | ✓     | ✓       |
| `--password` (database password)                             | ✓     | ✓   | ✓     | ✓      | ✓     | ✓       |
| `--host` (hostname or IP)                                    | ✓     | ✓   | ✓     | ✓      | ✓     | ✓       |
| `--port` (port number)                                       | ✓     | ✓   | ✓     | ✓      | ✓     | ✓       |
| `--socket` (Unix socket path)                                | ✓     |     |       |        |       |         |
| `--database` (database name)                                 |       | ✓   |       |        |       |         |
| `--extra-dsn` (additional DSN parameters)                    | ✓     |     |       |        |       |         |
| `--connection-timeout` (connection timeout, e.g. `2s`, `5s`) | ✓     | ✓   | ✓     | ✓      | ✓     |         |
| `--listen-port` (metrics listen port)                        |       |     |       |        |       | ✓       |
| `--scheme` (http/https)                                      |       |     |       |        |       | ✓       |
| `--metrics-path` (metrics endpoint path)                     |       |     |       |        |       | ✓       |

### TLS flags

| Flag                                                | MySQL | PG  | Mongo | Valkey | Proxy | HAProxy |
| --------------------------------------------------- | ----- | --- | ----- | ------ | ----- | ------- |
| `--tls` (enable TLS for connection)                 | ✓     | ✓   | ✓     | ✓      | ✓     | ✓       |
| `--tls-skip-verify` (skip certificate verification) | ✓     | ✓   | ✓     | ✓      | ✓     | ✓       |
| `--tls-ca` (CA certificate path)                    | ✓     |     |       | ✓      |       |         |
| `--tls-cert` (client certificate path)              | ✓     |     |       | ✓      |       |         |
| `--tls-key` (client key path)                       | ✓     |     |       | ✓      |       |         |
| `--tls-ca-file` (CA certificate file path)          |       | ✓   | ✓     |        |       | ✓       |
| `--tls-cert-file` (client certificate file path)    |       | ✓   | ✓     |        |       | ✓       |
| `--tls-key-file` (client key file path)             |       | ✓   | ✓     |        |       | ✓       |

### Query Analytics (QAN) flags

| Flag                                             | MySQL | PostgreSQL | MongoDB | Valkey | ProxySQL | HAProxy |
| ------------------------------------------------ | ----- | ---------- | ------- | ------ | -------- | ------- |
| `--query-source` Query source                    | ✓     | ✓          | ✓       |        |          |         |
| `--disable-queryexamples` Disable query examples | ✓     | ✓          |         |        |          |         |
| `--max-query-length` Max query length            | ✓     | ✓          | ✓       |        |          |         |
| `--comments-parsing` Parse query comments        | ✓     | ✓          |         |        |          |         |
| `--size-slow-logs` Slow log rotation size        | ✓     |            |         |        |          |         |

### Collector flags

| Flag                                                             | MySQL | PostgreSQL | MongoDB | Valkey | ProxySQL | HAProxy |
| ---------------------------------------------------------------- | ----- | ---------- | ------- | ------ | -------- | ------- |
| `--disable-collectors` Exclude collectors                        | ✓     | ✓          | ✓       |        | ✓        |         |
| `--enable-collectors` Include collectors that are off by default |       | ✓          |         |        |          |         |
| `--enable-all-collectors` Enable all collectors                  |       |            | ✓       |        |          |         |
| `--max-collections-limit` Max collections to monitor             |       |            | ✓       |        |          |         |
| `--stats-collections` Collections for stats                      |       |            | ✓       |        |          |         |
| `--disable-tablestats` Disable table statistics                  | ✓     |            |         |        |          |         |
| `--disable-tablestats-limit` Table count limit                   | ✓     |            |         |        |          |         |

### Service organization flags

For a complete list of standard and custom labels, see [Labels reference](https://docs.percona.com/percona-monitoring-and-management/3/reference/labels-reference.md).

| Flag                                     | MySQL | PostgreSQL | MongoDB | Valkey | ProxySQL | HAProxy |
| ---------------------------------------- | ----- | ---------- | ------- | ------ | -------- | ------- |
| `--environment` Environment name         | ✓     | ✓          | ✓       | ✓      | ✓        | ✓       |
| `--cluster` Cluster name                 | ✓     | ✓          | ✓       | ✓      | ✓        | ✓       |
| `--replication-set` Replication set name | ✓     | ✓          | ✓       |        | ✓        | ✓       |
| `--custom-labels` Custom labels          | ✓     | ✓          | ✓       | ✓      | ✓        | ✓       |

### Agent flags

| Flag                                                  | MySQL | PostgreSQL | MongoDB | Valkey | ProxySQL | HAProxy |
| ----------------------------------------------------- | ----- | ---------- | ------- | ------ | -------- | ------- |
| `--agent-password` Override metrics endpoint password | ✓     | ✓          | ✓       | ✓      | ✓        |         |
| `--agent-env-vars` Environment variables for exporter |       |            | ✓       |        |          |         |
| `--metrics-mode` Metrics flow mode (auto/push/pull)   | ✓     | ✓          | ✓       | ✓      | ✓        | ✓       |
| `--node-id` Node ID                                   | ✓     | ✓          | ✓       | ✓      | ✓        |         |
| `--pmm-agent-id` PMM Agent ID                         | ✓     | ✓          | ✓       | ✓      | ✓        |         |
| `--service-node-id` Service node ID                   |       |            |         |        |          | ✓       |
| `--skip-connection-check` Skip connection check       | ✓     | ✓          | ✓       | ✓      | ✓        | ✓       |

## Add MySQL

Add a MySQL instance to monitoring:

```bash
pmm-admin add mysql [NAME] [ADDRESS] [FLAGS]
```

### Connection options

Connect to MySQL using TCP or socket:

| Flag                   | Description                                                                                                                 | Default     |
| ---------------------- | --------------------------------------------------------------------------------------------------------------------------- | ----------- |
| `--host`               | MySQL hostname or IP                                                                                                        | `127.0.0.1` |
| `--port`               | MySQL port                                                                                                                  | `3306`      |
| `--socket`             | Path to MySQL socket                                                                                                        |             |
| `--username`           | MySQL username                                                                                                              |             |
| `--password`           | MySQL password                                                                                                              |             |
| `--extra-dsn`          | Additional DSN parameters                                                                                                   |             |
| `--connection-timeout` | How long PMM waits before giving up on a connection attempt (e.g. `2s`, `5s`). Useful for remote or high-latency databases. | `2s`        |

Find the socket path:

```bash
mysql -u root -p -e "select @@socket"
```

Enable cleartext authentication for PAM or external auth:

```bash
pmm-admin add mysql --extra-dsn="allowCleartextPasswords=1" ...
```

Security warning

Cleartext authentication transmits passwords without encryption. Use only with TLS or on trusted networks.

### TLS options

Secure the connection with TLS:

- `--tls`: Use TLS to connect.
- `--tls-skip-verify`: Skip certificate validation.
- `--tls-ca`: Path to CA certificate.
- `--tls-cert`: Path to client certificate.
- `--tls-key`: Path to client key.

### Query Analytics options

Control how PMM collects query data for Query Analytics (QAN):

- `--query-source`: Source for collecting queries: `slowlog` (default), `perfschema`, or `none`. For `slowlog`, PMM needs permissions to read the slow query log file.
- `--disable-queryexamples`: Disable collection of query examples. Prevents PMM from storing actual query values in Query Analytics while maintaining all performance metrics. Recommended for databases handling sensitive data.
- `--max-query-length`: Maximum query length in QAN. Set to `-1` for unlimited, `0` for the default (2048 characters), or a specific number to truncate after that many characters. Do not set to 1, 2, or 3 as these values will cause the PMM agent to terminate.
- `--size-slow-logs`: Rotate slow log file at this size. Use a unit suffix: `KiB`, `MiB`, `GiB`, or `TiB`. If `0`, uses server-defined default. Negative values disable log rotation.
- `--comments-parsing`: Enable or disable parsing comments from queries into QAN filter groups: `on` or `off` (default).

### Table statistics options

Control table statistics collection:

- `--disable-tablestats`: Disable table statistics collection.
- `--disable-tablestats-limit`: Disable table statistics collection if there are more than the specified number of tables. Set to `0` for no limit. Negative values disable collection entirely.

### Examples

- Add MySQL with slow query log:

  ```bash
  pmm-admin add mysql \
    mysql-prod 192.168.1.10:3306 \
    --username=pmm \
    --password=pass \
    --query-source=slowlog
  ```

- Add MySQL with Performance Schema:

  ```bash
  pmm-admin add mysql \
    mysql-prod 192.168.1.10:3306 \
    --username=pmm \
    --password=pass \
    --query-source=perfschema
  ```

- Add MySQL with TLS:

  ```bash
  pmm-admin add mysql \
    mysql-prod 192.168.1.10:3306 \
    --username=pmm \
    --password=pass \
    --tls \
    --tls-ca=/path/to/ca.pem \
    --tls-cert=/path/to/client-cert.pem \
    --tls-key=/path/to/client-key.pem
  ```

- Add MySQL without query examples (for sensitive data):

  ```bash
  pmm-admin add mysql \
    mysql-prod 192.168.1.10:3306 \
    --username=pmm \
    --password=pass \
    --disable-queryexamples
  ```

- Add MySQL via socket:

  ```bash
  pmm-admin add mysql \
    mysql-local \
    --username=pmm \
    --password=pass \
    --socket=/var/run/mysqld/mysqld.sock
  ```

### Disable collectors

Exclude specific collectors from monitoring:

```bash
pmm-admin add mysql \
  mysql-prod 192.168.1.10:3306 \
  --disable-collectors='heartbeat,global_status,info_schema.innodb_cmp' \
  --username=pmm \
  --password=pass
```

For available collectors, see the [mysqld_exporter repository](https://github.com/percona/mysqld_exporter).

## Add PostgreSQL

Add a PostgreSQL instance to monitoring:

```bash
pmm-admin add postgresql [NAME] [ADDRESS] [FLAGS]
```

### Connection options

Connect using `--host`, `--port`, `--username`, and `--password`. The `--database` flag specifies which database to connect to (defaults to `postgres`).

Use `--connection-timeout` to set how long PMM waits before giving up on a connection attempt (e.g. `2s`, `5s`). The default is `2s`. Increase this for remote or high-latency databases.

### TLS options

Secure the connection between PMM and your PostgreSQL instance with TLS:

- `--tls`: Use TLS to connect.
- `--tls-skip-verify`: Skip certificate validation.
- `--tls-ca-file`: Path to the CA certificate file.
- `--tls-cert-file`: Path to the client certificate file.
- `--tls-key-file`: Path to the client key file.

### Query Analytics options

Control how PMM collects query data for Query Analytics (QAN):

- `--query-source`: Source for collecting queries: `pgstatements` (default), `pgstatmonitor`, or `none`.
- `--disable-queryexamples`: Disable collection of query examples. Only applies when `--query-source` is set to `pgstatmonitor`. With `pgstatements`, query examples are never collected.
- `--max-query-length`: Maximum query length in QAN. Set to `-1` for unlimited, `0` for the default (2048 characters), or a specific number to truncate after that many characters. Do not set to 1, 2, or 3 as these values will cause the PMM agent to terminate.
- `--comments-parsing`: Enable or disable parsing comments from queries into QAN filter groups: `on` or `off` (default).

### Turn collectors on or off

PMM runs the collectors that postgres_exporter runs by default. To change them, use these options:

- `--enable-collectors`: Comma-separated list of collectors to turn on, from the table below.
- `--disable-collectors`: Comma-separated list of collectors to turn off, such as `locks`. A collector can’t be in both lists.

PMM refuses a name that isn’t a postgres_exporter collector, and a collector that the PMM Client’s exporter doesn’t have yet.

You can turn on these collectors:

| Collector                   | Adds metrics for                                                                                                                            |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `long_running_transactions` | The number of sessions that aren’t idle                                                                                                     |
| `postmaster`                | The start time of the PostgreSQL server                                                                                                     |
| `process_idle`              | How long connections stay idle                                                                                                              |
| `stat_activity_autovacuum`  | When each running autovacuum started                                                                                                        |
| `stat_io`                   | I/O statistics from `pg_stat_io`. Needs PMM Client 3.6.0 or later and PostgreSQL 16 or later                                                |
| `stat_statements`           | The 100 queries in `pg_stat_statements` with the highest total time. [Adds many time series](#turn-on-collectors-that-add-many-time-series) |
| `stat_wal_receiver`         | The WAL receiver of a replica                                                                                                               |
| `statio_user_indexes`       | The I/O of each index. [Adds many time series](#turn-on-collectors-that-add-many-time-series)                                               |
| `wal`                       | The number and size of the WAL files. [Check the `wal` requirements](#turn-on-the-wal-collector)                                            |

#### Turn on collectors that add many time series

`stat_statements` adds time series for every query that it reports, up to 100, and `statio_user_indexes` for every index. The collectors run together at high resolution, so turn these two on only for a server with few distinct queries and indexes.

#### Turn on the `wal` collector

The `wal` collector needs a superuser or a member of `pg_monitor`, which the [PMM database user](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/postgresql.md#create-a-database-account-for-pmm) is. On an Amazon Aurora version that doesn’t support `pg_ls_waldir()`, the collector fails on every scrape.

### Examples

- Add PostgreSQL with `pg_stat_statements`:

  ```bash
  pmm-admin add postgresql \
    postgres-prod 192.168.1.30:5432 \
    --username=pmm \
    --password=pass \
    --query-source=pgstatements
  ```

- Add PostgreSQL with `pg_stat_monitor`:

  ```bash
  pmm-admin add postgresql \
    postgres-prod 192.168.1.30:5432 \
    --username=pmm \
    --password=pass \
    --query-source=pgstatmonitor
  ```

- Add PostgreSQL without query examples:

  ```bash
  pmm-admin add postgresql \
    postgres-prod 192.168.1.30:5432 \
    --username=pmm \
    --password=pass \
    --query-source=pgstatmonitor \
    --disable-queryexamples
  ```

- Add PostgreSQL with TLS:

  ```bash
  pmm-admin add postgresql \
    postgres-prod 192.168.1.30:5432 \
    --username=pmm \
    --password=pass \
    --tls \
    --tls-ca-file=/path/to/ca.pem
  ```

- Add PostgreSQL with collectors that postgres_exporter doesn’t run by default:

  ```bash
  pmm-admin add postgresql \
    postgres-prod 192.168.1.30:5432 \
    --username=pmm \
    --password=pass \
    --enable-collectors=wal,stat_io
  ```

## Add MongoDB

Add a MongoDB instance to monitoring:

```bash
pmm-admin add mongodb [NAME] [ADDRESS] [FLAGS]
```

### Connection options

Connect using `--host`, `--port`, `--username`, and `--password`.

Use `--connection-timeout` to set how long PMM waits before giving up on a connection attempt (e.g. `2s`, `5s`). The default is `2s`. Increase this for remote or high-latency databases.

### TLS options

Secure the connection between PMM and your MongoDB instance with TLS:

- `--tls`: Use TLS to connect.
- `--tls-skip-verify`: Skip certificate validation.
- `--tls-ca-file`: Path to the CA certificate file.
- `--tls-certificate-key-file`: Path to the combined certificate/key file.
- `--tls-certificate-key-file-password`: Password for the certificate/key file.

### Query Analytics options

Control how PMM collects query data for Query Analytics (QAN):

- `--query-source`: Source for collecting queries: `profiler` (default), `mongolog`, or `none`.
- `--max-query-length`: Maximum query length in QAN. Set to `-1` for unlimited, `0` for the default (4096 characters), or a specific number to truncate after that many characters. Do not set to 1, 2, or 3 as these values will cause the PMM agent to terminate.

### Collector options

Control which metrics PMM collects:

- `--enable-all-collectors`: Enable all collectors. By default, PMM enables only `diagnosticdata` and `replicasetstatus`. This flag also enables `collstats`, `dbstats`, `indexstats`, and `topmetrics`.

- `--enable-diagnostic-data-histograms`: Collect histogram metrics from the MongoDB `getDiagnosticData` command. Off by default. `--enable-all-collectors` doesn’t include this option, so pass it explicitly, even when you use `--enable-all-collectors`. This option sets the `mongodb_exporter` flag `--collector.diagnosticdata-histograms`.

  Higher memory usage

  This option can significantly increase `mongodb_exporter` memory usage, depending on how many histogram buckets MongoDB returns.

- `--disable-collectors`: Comma-separated list of collectors to exclude.

- `--max-collections-limit`: Maximum number of collections to monitor. Set to `-1` to let PMM decide (default), or `0` for unlimited. A very high value can impact CPU and memory usage.

- `--stats-collections`: Limit stats collection to specific databases or collections, in the format `db1,db2.collection1`. Use this to reduce the scope of monitored collections.

### Collector resolution

PMM collects metrics at different intervals based on collector performance:

**High resolution** (fast collectors):

- `diagnosticdata`
- `replicasetstatus`
- `topmetrics`

**Low resolution** (slower collectors):

- `dbstats`
- `indexstats`
- `collstats`

### Environment variables

Use `--agent-env-vars` to pass environment variable names to the MongoDB exporter. PMM stores only the names, so your values stay on the PMM Client host. To learn about naming rules or update the list later without re-adding the service, see [Pass environment variables to the exporter](https://docs.percona.com/percona-monitoring-and-management/3/use/commands/pmm-admin/inventory.md#pass-environment-variables-to-the-exporter). For example:

```bash
pmm-admin add mongodb \
  mongodb-prod 192.168.1.20:27017 \
  --username=pmm \
  --password=pass \
  --agent-env-vars="KRB5_KTNAME,KRB5_CONFIG"
```

### Examples

- Add MongoDB with default collectors:

  ```bash
  pmm-admin add mongodb \
    mongodb-prod 192.168.1.20:27017 \
    --username=pmm \
    --password=pass
  ```

- Add MongoDB with all collectors:

  ```bash
  pmm-admin add mongodb \
    mongodb-prod 192.168.1.20:27017 \
    --username=pmm \
    --password=pass \
    --enable-all-collectors
  ```

- Add MongoDB with all collectors except topmetrics:

  ```bash
  pmm-admin add mongodb \
    mongodb-prod 192.168.1.20:27017 \
    --username=pmm \
    --password=pass \
    --enable-all-collectors \
    --disable-collectors=topmetrics
  ```

- Add MongoDB with collection limit:

  ```bash
  pmm-admin add mongodb \
    mongodb-prod 192.168.1.20:27017 \
    --username=pmm \
    --password=pass \
    --enable-all-collectors \
    --max-collections-limit=500
  ```

- Add MongoDB with stats for specific databases:

  ```bash
  pmm-admin add mongodb \
    mongodb-prod 192.168.1.20:27017 \
    --username=pmm \
    --password=pass \
    --enable-all-collectors \
    --stats-collections=db1,db2.collection1
  ```

  This collects stats for all collections in `db1` and only `collection1` in `db2`.

- Add MongoDB with cluster name:

  ```bash
  pmm-admin add mongodb \
    mongodb-prod 192.168.1.20:27017 \
    --username=pmm \
    --password=pass \
    --cluster=my-replica-set
  ```

- Add MongoDB with unlimited collections:

  ```bash
  pmm-admin add mongodb \
    mongodb-prod 192.168.1.20:27017 \
    --username=pmm \
    --password=pass \
    --enable-all-collectors \
    --max-collections-limit=0
  ```

## Add Valkey/Redis

Add a Valkey or Redis instance to monitoring:

```bash
pmm-admin add valkey [NAME] [ADDRESS] [FLAGS]
```

### Connection options

Connect using `--host`, `--port`, `--username`, and `--password`. Use `--tls` and `--tls-skip-verify` to secure the connection with TLS.

Use `--connection-timeout` to set how long PMM waits before giving up on a connection attempt (e.g. `2s`, `5s`). The default is `3s`. Increase this for remote or high-latency instances.

### Examples

- Add Valkey:

  ```bash
  pmm-admin add valkey \
    valkey-prod 192.168.1.40:6379 \
    --username=pmm \
    --password=pass
  ```

- Add Valkey with TLS:

  ```bash
  pmm-admin add valkey \
    valkey-prod 192.168.1.40:6379 \
    --username=pmm \
    --password=pass \
    --tls \
    --tls-skip-verify
  ```

- Add Valkey with environment labels:

  ```bash
  pmm-admin add valkey \
    valkey-prod 192.168.1.40:6379 \
    --username=pmm \
    --password=pass \
    --environment=production \
    --cluster=cache-cluster
  ```

## Add ProxySQL

Add a ProxySQL instance to monitoring:

```bash
pmm-admin add proxysql [NAME] [ADDRESS] [FLAGS]
```

### Connection options

Connect using `--host`, `--port`, `--username`, and `--password` for the ProxySQL admin interface. Use `--tls` and `--tls-skip-verify` to secure the connection.

Use `--connection-timeout` to set how long PMM waits before giving up on a connection attempt (e.g. `2s`, `5s`). The default is `2s`. Increase this for remote or high-latency instances.

Use `--disable-collectors` with a comma-separated list to exclude specific collectors from monitoring.

### Examples

- Add ProxySQL:

  ```bash
  pmm-admin add proxysql \
    proxysql-prod 192.168.1.50:6032 \
    --username=admin \
    --password=admin
  ```

- Add ProxySQL with TLS:

  ```bash
  pmm-admin add proxysql \
    proxysql-prod 192.168.1.50:6032 \
    --username=admin \
    --password=admin \
    --tls
  ```

## Add HAProxy

Add an HAProxy instance to monitoring. Unlike other services, HAProxy requires `--listen-port` to specify where metrics are exposed:

```bash
pmm-admin add haproxy [NAME] [FLAGS]
```

### Connection options

- `--listen-port` *(required)*: Port where HAProxy exposes metrics.
- `--scheme`: URI scheme, `http` or `https`.
- `--metrics-path`: Path to the metrics endpoint. Defaults to `/metrics`.

Optionally use `--username` and `--password` if your HAProxy metrics endpoint requires authentication.

### Examples

- Add HAProxy:

  ```bash
  pmm-admin add haproxy \
    haproxy-prod \
    --listen-port=8404
  ```

- Add HAProxy with HTTPS:

  ```bash
  pmm-admin add haproxy \
    haproxy-prod \
    --listen-port=8404 \
    --scheme=https \
    --tls-skip-verify
  ```

- Add HAProxy with authentication:

  ```bash
  pmm-admin add haproxy \
    haproxy-prod \
    --listen-port=8404 \
    --username=admin \
    --password=pass
  ```

## Add external services

Add custom Prometheus exporters to PMM.

### External service

Add an external Prometheus exporter running on a known port:

```bash
pmm-admin add external [NAME] [ADDRESS] [FLAGS]
```

For example:

```bash
pmm-admin add external \
  custom-exporter \
  --listen-port=9104 \
  --scheme=https \
  --tls-skip-verify
```

### External serverless

Add an external serverless service with a full URL:

```bash
pmm-admin add external-serverless [NAME] [ADDRESS] [FLAGS]
```

For example:

```bash
pmm-admin add external-serverless \
  serverless-exporter \
  --url=https://host.docker.internal:9218 \
  --tls-skip-verify
```

## Common patterns

Use these flags with any database type to organize services, control authentication, and configure agent behavior.

### Organize services with labels

Group services by environment, cluster, and team:

```bash
pmm-admin add mysql \
  mysql-prod 192.168.1.10:3306 \
  --username=pmm \
  --password=pass \
  --environment=production \
  --cluster=mysql-main \
  --replication-set=replica-set-1 \
  --custom-labels="team=backend,app=orders"
```

### Override the agent password

Set a custom password for the metrics endpoint:

```bash
pmm-admin add mysql \
  mysql-prod 192.168.1.10:3306 \
  --username=pmm \
  --password=pass \
  --agent-password=custom-metrics-pass
```

Note

Avoid special characters like `\`, `;`, and `$` in the agent password.

### Control metrics flow

Choose how metrics travel between agent and server:

```bash
pmm-admin add mysql \
  mysql-prod 192.168.1.10:3306 \
  --username=pmm \
  --password=pass \
  --metrics-mode=push
```

#### Available modes

- `auto`: Server chooses (default)
- `push`: Agent pushes metrics to server
- `pull`: Server scrapes metrics from agent

## See also

- [Manage inventory to modify agent configurations](https://docs.percona.com/percona-monitoring-and-management/3/use/commands/pmm-admin/inventory.md)
- [Remove services from monitoring](https://docs.percona.com/percona-monitoring-and-management/3/use/remove-services.md)
- [Connect databases to PMM](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/index.md)

> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Connect PostgreSQL databases to PMM

Connect your self-hosted or cloud PostgreSQL databases to Percona Monitoring and Management (PMM) for comprehensive performance monitoring and analysis.

PMM Client supports collecting metrics from PostgreSQL-based database systems:

- [PostgreSQL](https://www.postgresql.org/)
- [Percona Distribution for PostgreSQL](https://www.percona.com/postgresql/software/)

For monitoring Amazon RDS PostgreSQL instances, see [Connect Amazon RDS instance](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/aws.md).

Setup process at a glance

These are the high-level steps for configuring PostgreSQL monitoring in PMM:

1. [Prerequisites](#before-you-start): Ensure PMM Server is running and PMM Client is installed
1. [Create PMM user](#create-a-database-account-for-pmm): `CREATE USER pmm WITH SUPERUSER ENCRYPTED PASSWORD 'StrongPassword'`
1. [Configure extension](#choose-a-monitoring-extension): Set up `pg_stat_statements` or `pg_stat_monitor`
1. [Add service](#add-service-to-pmm): Use PMM UI or command line to add the PostgreSQL instance
1. [Verify connection](#check-the-service): Check PMM Inventory and dashboards for data.

## Before you start

Check that:

- [PMM Server is installed](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/index.md) and running with a known IP address accessible from the client node.
- [PMM Client is installed](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/index.md) and the nodes are registered with PMM Server.
- You have superuser (root) access on the client host.
- You have superuser access to any database servers that you want to monitor.

PMM follows [PostgreSQL’s end-of-life policy](https://www.postgresql.org/support/versioning/). For specific details on supported platforms and versions, see [Percona’s Software Platform Lifecycle page](https://www.percona.com/services/policies/percona-services-lifecycle-policy/).

## Create a database account for PMM

PMM requires a dedicated database account with appropriate permissions to collect metrics effectively. We recommend creating a PMM database account that can connect to the postgres database with the SUPERUSER role.

**Standard PostgreSQL**

To create a user with the SUPERUSER role:

1. Create a user with SUPERUSER role:

   ```sql
   CREATE USER pmm WITH SUPERUSER ENCRYPTED PASSWORD 'strong_password';
   ```

1. Edit the `pg_hba.conf` file to enable local login:

   ```text
   local   all             pmm                                md5
   # TYPE  DATABASE        USER        ADDRESS                METHOD
   ```

**Amazon RDS/Aurora PostgreSQL**

For RDS instances where SUPERUSER cannot be assigned directly:

1. Create the user:

   ```sql
   CREATE USER pmm WITH ENCRYPTED PASSWORD 'strong_password';
   ```

1. Grant the `rds_superuser` role:

   ```sql
   GRANT rds_superuser TO pmm;
   ```

1. Optionally, set a connection limit (only if the user is not a SUPERUSER):

   ```sql
   ALTER USER pmm CONNECTION LIMIT 10;
   ```

### Configure authentication

After creating the database user, complete the configuration:

1. Reload the PostgreSQL configuration:

   ```sh
   su - postgres
   psql -c "select pg_reload_conf()"
   ```

1. Verify the PMM user can connect locally:

   ```sh
   psql postgres pmm -c "\conninfo"
   ```

1. Enter the password for the pmm user when prompted:

## Choose a monitoring extension

Decide which PostgreSQL monitoring extensions to use, and configure your database server for it.

Choose:

- `pg_stat_monitor` when you need comprehensive monitoring capabilities with more detailed insights into query performance
- `pg_stat_statements` when you need a lightweight, built-in solution with minimal overhead

| Aspect                      | **pg_stat_statements**                                                                               | **pg_stat_monitor**                                                                                                                               |
| --------------------------- | ---------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Origin & packaging**      | • Official PostgreSQL extension • Part of `postgresql-contrib` package on Linux                      | • Developed by Percona • Requires separate installation                                                                                           |
| **Key features**            | ✔ Basic query statistics ✔ Simple aggregation ✔ Minimal overhead ✔ Query timing and execution counts | ✔ Enhanced metrics collection ✔ Bucket-based aggregation ✔ Query examples ✔ Histogram data ✔ Includes all pg_stat_statements features             |
| **Best for**                | ✔ Development environments ✔ Simple monitoring needs ✔ Resource-constrained servers                  | ✔ Production environments ✔ Detailed query analysis ✔ Performance tuning                                                                          |
| **Installation complexity** | ⚠ Low                                                                                                | ⚠ Medium                                                                                                                                          |
| **Benefits**                | • Part of official PostgreSQL • Minimal overhead • Simple to set up and use                          | • Builds on pg_stat_statements features • Bucket-based time-series analysis • Query examples for troubleshooting • More accurate performance data |
| **Drawbacks**               | • No aggregated statistics or histograms • No Query Examples • Limited metrics collection            | • Slightly higher resource overhead • Requires separate installation • More complex configuration                                                 |
| **Known Issues**            | None                                                                                                 | **⚠️ PMM v2.x/v3.x**: Query plan metrics cause incorrect time measurements (off by 1000x+)                                                        |

For a more detailed comparison of extensions, see the [pg_stat_monitor documentation](https://docs.percona.com/pg-stat-monitor/user_guide.html).

### Configure monitoring extension

**pg_stat_monitor**

`pg_stat_monitor` is Percona’s advanced PostgreSQL monitoring extension that enhances observability with detailed query metrics and improved aggregation. It is compatible with PostgreSQL versions 13 through 18 and Percona Distribution for PostgreSQL versions 13 through 18.

Query plan metrics known issue

Before configuring `pg_stat_monitor`, make sure that `pg_stat_monitor.pgsm_enable_query_plan` stays disabled. This is because query plans causes `pg_stat_monitor` to create multiple records for each query, leading to incorrect timing calculations.

To keep query plan disabled during configuration:

```sql
ALTER SYSTEM SET pg_stat_monitor.pgsm_enable_query_plan = off;
SELECT pg_reload_conf();
```

To check current setting:

```sql
SHOW pg_stat_monitor.pgsm_enable_query_plan;
```

To configure `pg_stat_monitor`:

1. Install the extension:

   - For [Percona Distribution for PostgreSQL](https://www.percona.com/doc/postgresql/LATEST/installing.html): Install via your Linux package manager after setting up the Percona repository, making sure to use the command with your actual PostgreSQL version: `apt install -y pg-stat-monitor-15`
   - For [Standard PostgreSQL](https://github.com/percona/pg_stat_monitor#installation): Download and compile from source code.

1. Configure PostgreSQL settings in `postgresql.conf`:

   ```ini
   # Add to shared libraries
   shared_preload_libraries = 'pg_stat_monitor'

   # Required for PMM
   pg_stat_monitor.pgsm_query_max_len = 2048

   # Recommended settings
   pg_stat_monitor.pgsm_normalized_query = 1
   ```

   Using both extensions?

   If using with pg_stat_statements, list it first:

   ```ini
   shared_preload_libraries = 'pg_stat_statements, pg_stat_monitor'
   ```

1. Restart your PostgreSQL instance:

   ```sh
   systemctl restart postgresql
   ```

1. Create the extension:

   ```sql
   psql -d postgres -c "CREATE EXTENSION pg_stat_monitor;"
   ```

1. Verify the installation:

   ```sql
   SELECT pg_stat_monitor_version();
   ```

#### About bucket-based aggregation

`pg_stat_monitor` uses buckets to collect and aggregate statistics:

- Each bucket collects data for a configurable time period
- When a bucket expires, data moves to the next bucket in the chain
- When all buckets are full, the oldest bucket is reused
- If a bucket fills before expiring, excess data is discarded

**pg_stat_statements**

pg_stat_statements is the built-in PostgreSQL extension for tracking query performance, available as part of the postgresql-contrib package.

1. Install the required package:

   - Debian/Ubuntu: `apt install -y postgresql-contrib`
   - Red Hat/CentOS: `yum install -y postgresql-contrib`

1. Add these lines to your `postgresql.conf` file:

   ```text
   shared_preload_libraries = 'pg_stat_statements'
   track_activity_query_size = 2048 # Increase tracked query string size
   pg_stat_statements.track = all   # Track all statements including nested
   track_io_timing = on             # Capture read/write stats
   ```

1. Restart the PostgreSQL server:

   ```sh
   systemctl restart postgresql
   ```

1. Create the extension:

   ```sh
   psql postgres postgres -c "CREATE EXTENSION pg_stat_statements SCHEMA public"
   ```

   Best practice

   Create the extension in the `postgres` database to access statistics from all databases without configuring each one individually.

## Query examples and data privacy

PostgreSQL query example collection depends on your chosen query source.

### Disabling query examples with pgstatmonitor

When using `pgstatmonitor`, query examples are collected by default but can be disabled for privacy.

For `pg_stat_statements`, query examples are never collected by design, providing inherent privacy without requiring any configuration.

**Via UI**

When adding a PostgreSQL service through the PMM UI, expand **Advanced Settings** and check **Disable query examples**. This prevents PMM from storing actual query values while maintaining all other Query Analytics functionality.

**Via command line**

Use the `--disable-queryexamples` flag:

```sh
    pmm-admin add postgresql \
    --username=pmm \
    --password=password \
    --query-source=pgstatmonitor \
    --disable-queryexamples \
    PostgreSQL-Private
```

## Add service to PMM

After configuring your database server with the appropriate extension, you need to add it as a service to PMM. You can do this using the command line or the UI.

The **command line** (`pmm-admin`) deploys an exporter directly on the database host and automatically collects node-level metrics (CPU, memory, disk I/O) alongside PostgreSQL metrics. Use the UI only if you cannot install PMM Client on the database host.

**Via command line (recommended)**

**Basic setup**

Add an instance with default node name:

```sh
pmm-admin add postgresql \
--username=pmm \
--password=password \
--server-url=https://admin:admin@X.X.X.X:443 \
--server-insecure-tls
```

The service name will be automatically generated based on the node name.

**Custom service name**

Add an instance with a specified service name:

```sh
pmm-admin add postgresql \
--username=pmm \
--password=password \
--server-url=https://admin:admin@X.X.X.X:443 \
--server-insecure-tls \
--service-name=SERVICE-NAME
```

**UNIX socket connection**

Add an instance using a UNIX socket:

```sh
pmm-admin add postgresql --socket=/var/run/postgresql
```

where:

- `/var/run/postgresql`: Directory containing the socket

**TLS connection**

Add an instance with TLS security:

```sh
pmm-admin add postgresql --tls \
--tls-cert-file=PATHTOCERT \
--tls-ca-file=PATHTOCACERT \
--tls-key-file=PATHTOKEY \
--host=HOST \
--port=PORT \
--username=USER \
--service-name=SERVICE-NAME
```

where:

- `PATHTOCERT`: Path to client certificate file
- `PATHTOCACERT`: Path to certificate authority file
- `PATHTOKEY`: Path to client key file
- `HOST`: Instance hostname or IP
- `PORT`: PostgreSQL service port number
- `USER`: Database user allowed to connect via TLS (should match the CN in the client certificate)
- `SERVICE-NAME`: Name to give to the service within PMM

**Via UI**

To add the service from the user interface:

1. Go to **Inventory > Add service > PostgreSQL**.
1. Enter or select values for the fields.
1. (Optional) Under **Additional options**, if using `pgstatmonitor`, check **Disable query examples** to prevent collection of actual query values. This protects sensitive data while preserving all query metrics and performance statistics in QAN.
1. Click **Add service**. *Image: !*
1. If using TLS, check **Use TLS for database connections** and fill in your TLS certificates and key.\
   For TLS connection, make sure SSL is configured in your PostgreSQL instance.

Make sure SSL is enabled in the server configuration file `postgresql.conf`, and that hosts are allowed to connect in the client authentication configuration file `pg_hba.conf`. See PostgreSQL documentation on [Secure TCP/IP Connections with SSL](https://www.postgresql.org/docs/current/ssl-tcp.html).

### Configure auto-discovery

Auto-discovery dynamically identifies all databases in your PostgreSQL instance. This feature helps balance comprehensive monitoring with resource efficiency.

Performance impact

Limiting auto-discovery may result in fewer metrics being captured from the non-primary databases. Ensure that you set the limit appropriately:

- **High limits** may impact performance by creating too many connections
- **Low limits** may result in missing metrics from non-primary databases

**Via command line**

The `pmm-admin` flag controls Auto-discovery behavior:

```sh
--auto-discovery-limit=XXX
```

How the limit works:

- if number of databases > Auto-discovery limit: Auto-discovery is **OFF**
- if number of databases \<= Auto-discovery limit: Auto-discovery is **ON**
- if Auto-discovery limit is not defined: Default value is 0 (server-defined with limit 10)
- if Auto-discovery limit < 0: Auto-discovery is **OFF**

**Example**:

```sh
pmm-admin add postgresql \
--username="pmm" \
--password="password" \
--auto-discovery-limit=10
```

If your PostgreSQL instance has 11 databases, automatic discovery will be disabled.

**Via UI**

By default, **Auto-discovery** is enabled with a server-defined limit of 10 databases.

*Image: Auto-discovery Enabled*

When you select **Disabled**, the **Auto-discovery limit** will be set to `-1`.

*Image: Auto-discovery Disabled*

For a custom value, select **Custom** and enter your preferred limit.

## Check the service

After adding a PostgreSQL service, verify that it’s properly connected and sending data to PMM.

**Via command line**

Run this command to view all services:

```sh
pmm-admin inventory list services
```

Docker environments

If using Docker, use:

```sh
docker exec pmm-client pmm-admin inventory list services
```

Look for your PostgreSQL service in the output and verify that its status is “RUNNING”.

**Via UI**

Use the UI to confirm that your service was added and is actively monitored:

1. Select **Inventory > Services** and verify that **Service Name** matches what you configured, **Address** points to your PostgreSQL instance and **Status** shows **Up**.
1. Check that the **Monitoring** column shows **OK**.
1. To check the Query Analytics agent, click **OK**. The agent for your data source, **QAN PostgreSQL pg_stat_statements agent** or **QAN PostgreSQL pg_stat_monitor agent**, shows **Running**.

**Check the dashboard data**

Ensure PostgreSQL metrics are flowing and visualized correctly:

1. Open the **PostgreSQL Instance Summary** dashboard.
1. Select your service name from the dropdown.
1. Verify that metrics are being displayed.
1. Check that the graphs are updating with current data.

### Running custom queries

The PostgreSQL exporter can execute custom queries to collect additional metrics beyond what PMM provides by default.

**Configuration basics**

Custom queries must be defined in this directory on the host where the exporter is running:

```text
/usr/local/percona/pmm/collectors/custom-queries/postgresql
```

Three resolution directories are available:

| Directory            | Execution Frequency |
| -------------------- | ------------------- |
| `high-resolution/`   | Every 5 seconds     |
| `medium-resolution/` | Every 10 seconds    |
| `low-resolution/`    | Every 60 seconds    |

Choose the appropriate directory based on how frequently you need the data.

**Query definition format**

Create YAML files in the appropriate resolution directory with this structure:

```yaml
query_name:
  query: "SELECT statement goes here"
  master: true|false  # Whether to run only on the master
  metrics:
    - metric_name:
        usage: "GAUGE|COUNTER|LABEL|MAPPEDMETRIC|DURATION"
        description: "Human-readable description of the metric"
```

**Example**:

```yaml
pg_postmaster_uptime:
  query: "select extract(epoch from current_timestamp - pg_postmaster_start_time()) as seconds"
  master: true
  metrics:
    - seconds:
        usage: "GAUGE"
        description: "PostgreSQL service uptime in seconds"
```

**Metric types**

| Metric Type    | Description                            | Use Case                                 |
| -------------- | -------------------------------------- | ---------------------------------------- |
| `GAUGE`        | A value that can go up or down         | Memory usage, connection count           |
| `COUNTER`      | A cumulative value that only increases | Total queries, bytes transferred         |
| `LABEL`        | A string value used for labeling       | Database name, table name                |
| `MAPPEDMETRIC` | Maps a query result to a numeric value | State conversion (e.g., “on”=1, “off”=0) |
| `DURATION`     | A time duration                        | Query execution time, lock wait time     |

## Related topics

- [`pmm-admin` man page for `pmm-admin add postgresql`](https://docs.percona.com/percona-monitoring-and-management/3/use/commands/pmm-admin/add.md)
- [Configuring Percona repositories with percona-release](https://www.percona.com/doc/percona-repo-config/percona-release.html)
- [Running custom MySQL queries in PMM](https://www.percona.com/blog/running-custom-queries-in-percona-monitoring-and-management/)

# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

### Real-time Query Analytics (RTA) for MySQL and PostgreSQL

When your database slows down, you want to know which queries are stuck right now, and what's holding them up. In addition to MongoDB, RTA now answers that for MySQL, Percona Server for MySQL, MariaDB and PostgreSQL services. PostgreSQL support is a Technical Preview.

RTA marks each query waiting for a lock and shows the transaction at the head of the chain, so you can end it. For MySQL, it also flags queries that examine many rows or scan full tables.

RTA needs PMM Client 3.12.0 or later on the host that monitors the service.

<video class="wn-shot" autoplay loop muted playsinline controls aria-label="Real-time Query Analytics: the sessions list with MongoDB, PostgreSQL and MySQL; a blocked PostgreSQL query and the transaction that holds its lock; then a MySQL query flagged for a full table scan">
  <source src="../images/RTA_MySQL_PostgreSQL_demo.mp4" type="video/mp4">
</video>

[Read more about MySQL :material-arrow-right:](../use/qan/QAN-realtime-analytics-mysql.md#start-an-rta-session) · [Read more about PostgreSQL :material-arrow-right:](../use/qan/QAN-realtime-analytics-postgresql.md#start-an-rta-session)

### Spot the hot shard in your MongoDB cluster

If you run a sharded MongoDB cluster, you can now see how the load is spread across your shards, and spot a shard that takes most of the traffic or is missing an index. Until now, the **MongoDB Sharded Cluster Summary** dashboard showed only the total operations on each shard, so you couldn't tell whether reads or writes caused the load, or whether a shard scanned far more documents than it returned.

Four new panels on the dashboard show the load on each shard: **Reads Per Shard** and **Writes Per Shard** show where the traffic goes, and **Documents Scanned Per Shard** and **Query Targeting Per Shard** help you tell a busy shard from one that's missing an index:

![The four per-shard panels: balanced reads, all writes on shard sh1, and shard sh2 scanning millions of documents per second with a query targeting value of about 370](../images/MongoDB_Cluster_Summary_per_shard.png)

PMM can also tell you when your sharded cluster can't be reached at all: the new **MongoDB sharded cluster has no active mongos** alert template raises a critical alert when none of the mongos routers is responding. To use it, [add every mongos with the same cluster name](../install-pmm/install-pmm-client/connect-database/mongodb.md#add-replica-sets-and-sharded-clusters).

To get started, [find your hot shards](../reference/dashboards/dashboard-mongodb-cluster-summary.md#operations-per-shard).

## 🔒 Security updates

- [PMM-15194](https://perconadev.atlassian.net/browse/PMM-15194): PMM now encrypts every credential it stores in a new format, including Valkey TLS certificates and keys and the S3 credentials of backup locations, which earlier versions stored unencrypted. Each credential is bound to the field it is stored in, so a value copied into another field doesn't decrypt. The first start after the upgrade re-encrypts the stored credentials with your existing key, and keeps the values it rewrites in a backup file. It also repairs credentials that key rotation corrupted before PMM 3.9.1, which the [PMM 3.9.1 release notes](3.9.1.md) asked you to re-add, using the previous key that the rotation left next to the key file. PMM Server no longer generates a new key when its key file is missing or doesn't match the stored credentials: it refuses to start instead. Back up the key file with your PMM data before you upgrade, because you can't downgrade afterward. In high availability mode, stop every PMM Server node before the upgrade, also with the PMM HA Helm chart. For details, see [Upgrade from PMM 3.11.0 or earlier](../admin/security/data_encryption.md#upgrade-from-pmm-3110-or-earlier).
- [PMM-15898](https://perconadev.atlassian.net/browse/PMM-15898): Fixed an issue where anyone who could reach the Valkey exporter could read its metrics, because it didn't require credentials like the other exporters. If you read its metrics yourself, use the [exporter credentials](../reference/faq.md#what-are-my-login-credentials-when-i-try-to-connect-to-a-prometheus-exporter).
- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Rebuilt `pmm-managed`, `pmm-agent`, `pmm-admin`, `qan-api2` and `vmproxy` on Go 1.27.5. This fixes the Go standard library vulnerabilities [CVE-2026-97044](https://nvd.nist.gov/vuln/detail/CVE-2026-97044), [CVE-2026-97047](https://nvd.nist.gov/vuln/detail/CVE-2026-97047), [CVE-2026-97048](https://nvd.nist.gov/vuln/detail/CVE-2026-97048), [CVE-2026-97049](https://nvd.nist.gov/vuln/detail/CVE-2026-97049), [CVE-2026-97050](https://nvd.nist.gov/vuln/detail/CVE-2026-97050) and [CVE-2026-97053](https://nvd.nist.gov/vuln/detail/CVE-2026-97053) in HTTP, multipart form and JSON handling.

## 📈 Improvements

- [PMM-13270](https://perconadev.atlassian.net/browse/PMM-13270): Added the **MongoDB sharded cluster has no active mongos** alert template, which raises a critical alert when no mongos router of a sharded cluster responds. To use it, [add every mongos with the same cluster name](../install-pmm/install-pmm-client/connect-database/mongodb.md#add-replica-sets-and-sharded-clusters).
- [PMM-15036](https://perconadev.atlassian.net/browse/PMM-15036): Added **Reads Per Shard**, **Writes Per Shard**, **Documents Scanned Per Shard** and **Query Targeting Per Shard** to the [MongoDB Sharded Cluster Summary](../reference/dashboards/dashboard-mongodb-cluster-summary.md) dashboard. **Operations Per Shard** now counts only `find`, `insert`, `update` and `delete` commands, so its values differ from earlier releases. The **Replica Set** filter is now named **Shard / Replica Set**.
- [PMM-15167](https://perconadev.atlassian.net/browse/PMM-15167): [Real-time Query Analytics](../use/qan/QAN-realtime-analytics-postgresql.md) now works with PostgreSQL services, as a Technical Preview, so you can see the sessions running right now and find the session holding a lock they're waiting for. It needs PMM Client 3.12.0 or later on the host that monitors the service. RTA now also follows [access control](../admin/roles/access-control/intro.md) for every database type, MongoDB included: a user sees only the services that match their roles. RTA and Query Analytics for PostgreSQL hide the passwords in statements such as `ALTER ROLE ... PASSWORD`, and a session of any database type that stops collecting shows **Error** with the reason. See the [highlight](#real-time-query-analytics-rta-for-mysql-and-postgresql).
- [PMM-15261](https://perconadev.atlassian.net/browse/PMM-15261): The [replica skipping errors or idempotent mode](../advisors/checks/replica_running_skipping_errors_or_idempotent_mode.md) Advisor check now works on MySQL 9.x, MySQL 26.x and MariaDB. It no longer raises the false error `_skip_error is configured as .` on these services, and it now flags `IDEMPOTENT` mode and skipped replication errors on them. On MySQL 8.0.26 and later, its insights name the `replica_skip_errors` and `replica_exec_mode` variables instead of the deprecated `slave_*` names.
- [PMM-15283](https://perconadev.atlassian.net/browse/PMM-15283): [Real-time Query Analytics](../use/qan/QAN-realtime-analytics-mysql.md) now works with MySQL, Percona Server for MySQL and MariaDB services, so you can see the statements running right now and find the transaction that's holding a lock they're waiting for. For MongoDB services, RTA now shows elapsed times under 10 seconds with millisecond precision, for example `1.500 s`, and the sessions list has a new **Technology** column. See the [highlight](#real-time-query-analytics-rta-for-mysql-and-postgresql).
- [PMM-15948](https://perconadev.atlassian.net/browse/PMM-15948): The **Apps** menu now lists the apps that are enabled in PMM Extensions, so a new app can appear in PMM without a PMM upgrade, and an app you disable in PMM Extensions leaves the menu. Opening a disabled app's page tells you that it's disabled. For details, see [Database management apps](../apps/index.md).
- [PMM-15899](https://perconadev.atlassian.net/browse/PMM-15899): PMM Server now also keeps the VictoriaMetrics password private. It copies the password from `PMM_VM_URL` to a file that only it can read, so the password is no longer in its service environments, configuration files or command lines. To also hide it from the container settings, for example in `docker inspect`, you can now [provide it in a file](../admin/security/credentials_as_files.md) instead, as with the other credentials since PMM 3.11.0.

    To make sure that PMM Server starts after the upgrade, [check `PMM_VM_URL` before you upgrade](../admin/security/credentials_as_files.md#check-your-environment-variables-before-you-upgrade).
- [PMM-15971](https://perconadev.atlassian.net/browse/PMM-15971): Updated Grafana to 12.4.16, which fixes 11 security vulnerabilities, including the high-severity [CVE-2026-102589](https://nvd.nist.gov/vuln/detail/CVE-2026-102589), [CVE-2026-106475](https://nvd.nist.gov/vuln/detail/CVE-2026-106475) and [CVE-2026-111000](https://nvd.nist.gov/vuln/detail/CVE-2026-111000). For the full list, see the [Grafana 12.4.15](https://github.com/grafana/grafana/releases/tag/v12.4.15) and [12.4.16](https://github.com/grafana/grafana/releases/tag/v12.4.16) release notes.
- [PMM-16036](https://perconadev.atlassian.net/browse/PMM-16036): You can now monitor MongoDB and Percona Server for MongoDB 8.3. Each 8.3 service sends about 20–25% more metrics than on 8.0, so [plan more storage](../install-pmm/plan-pmm-installation/hardware_and_system.md#storage-planning) on PMM Server.
- [PMM-15912](https://perconadev.atlassian.net/browse/PMM-15912): PMM Server running as a Podman systemd service now gets 60 seconds instead of 10 to shut down when you stop the service or the container. Before, a busy server or one on small hardware could be killed before its databases shut down cleanly. New AMI deployments include the change. For an existing deployment, [update the service file](../install-pmm/install-pmm-server/deployment-options/podman/index.md#update-an-existing-service-file).
- [PMM-12868](https://perconadev.atlassian.net/browse/PMM-12868): You can now turn on the PostgreSQL collectors that postgres_exporter doesn't run by default, such as `long_running_transactions`, `stat_statements` or `stat_wal_receiver`. Use `--enable-collectors` with `pmm-admin add postgresql` or `pmm-admin update postgresql`, or `enable_collectors` in the Add Service and Update Service API. Until now, PMM could only turn collectors off. For the list of collectors, see [Collector options](../use/commands/pmm-admin/add.md#collector-options).

## ✅ Fixed issues

- [PMM-15849](https://perconadev.atlassian.net/browse/PMM-15849): Fixed disk I/O panels that showed wrong values on hosts with more than one disk. In [Disk Details](../reference/dashboards/dashboard-disk-details.md), **Disk Latency**, **Disk IO Size** and **Avg Disks Operations Merge Ratio** now average across disks instead of adding them up. **Disk IO Utilization** shows the busiest disk. In [Nodes Overview](../reference/dashboards/dashboard-nodes-overview.md), the **Disk Bandwidth** and **Top Disk Operations** panels include writes and every disk. The **Disk Latency** panels show the average latency per operation. In [MongoDB Router Summary](../reference/dashboards/dashboard-mongodb-router-summary.md) and [MongoDB ReplSet Summary](../reference/dashboards/dashboard-mongodb-replset-summary.md), **Disk IO Utilization** and **Disk IOPS** show one value per node. Node-level disk panels no longer count LVM and software RAID devices twice. The latency panels on the [Home Dashboard](../reference/dashboards/dashboard-home.md) show which disk each line belongs to. For Amazon RDS and Aurora nodes, disk latency panels no longer show values 1000 times too low. Aurora nodes with both CloudWatch and Enhanced Monitoring metrics no longer show the two sources added up or averaged.

- [PMM-15773](https://perconadev.atlassian.net/browse/PMM-15773): Fixed an issue where a node could stop sending metrics when another `vmagent` process held the metrics queue of PMM Client. PMM Client now stops a `vmagent` that was left running from before it started. If another process takes the queue later, PMM Client logs which process holds it. PMM Server load no longer rises while a `vmagent` keeps failing to start.
- [PMM-15902](https://perconadev.atlassian.net/browse/PMM-15902): Fixed an issue where Query Analytics (QAN) showed no queries from a MongoDB database until you restarted the QAN MongoDB profiler agent, for example on a secondary that became primary after a failover. QAN now shows these queries after the [MongoDB profiler](../install-pmm/install-pmm-client/connect-database/mongodb.md#step-2-configure-query-source-for-mongodb-query-analytics) records them.

- [PMM-15364](https://perconadev.atlassian.net/browse/PMM-15364): Fixed an issue where, on a PMM Server without internet access, the Home dashboard took up to a minute to load and PMM showed **Internal server error.** The Home dashboard now loads right away. The update check stops after 10 seconds, and PMM shows **Failed to check for PMM Server updates.** To skip the check in an air-gapped environment, turn off [Check for updates](../configure-pmm/advanced_settings.md#check-for-updates).
- [PMM-15919](https://perconadev.atlassian.net/browse/PMM-15919): Fixed the PMM UI becoming unavailable after upgrading from PMM 3.9.1 or earlier with your own Grafana database password in `GF_DATABASE_PASSWORD`, which the upgrade reset to the default. PMM now also creates its built-in alert rules when Grafana uses an external PostgreSQL database without TLS through `GF_DATABASE_URL`. PMM Server no longer records its database passwords in `pg_stat_statements` either, where Query Analytics for PMM Server's own PostgreSQL database could show them.
- [PMM-15972](https://perconadev.atlassian.net/browse/PMM-15972): Fixed an issue where users with the Viewer role could run Percona Toolkit summaries, which show details of the monitored hosts and database servers. These summaries now need the [Editor or Admin role](../admin/roles/index.md).
- [PMM-15850](https://perconadev.atlassian.net/browse/PMM-15850): Disk space panels now match `df`. Space that the filesystem reserves for the root user counts as used. An ext4 filesystem that is full for applications now shows 100% used instead of about 95%. This applies to **Mountpoint Usage** in [Disk Details](../reference/dashboards/dashboard-disk-details.md) and [Nodes Compare](../reference/dashboards/dashboard-nodes-compare.md), **Min Free Space Available** in [Nodes Overview](../reference/dashboards/dashboard-nodes-overview.md), and **Min Space Available** in the **Node Summary** rows of the database dashboards. **Time before run out of space** in [Node Summary](../reference/dashboards/dashboard-node-summary.md) now shows the time until the first filesystem fills up, and 0 for a filesystem that is already full. It previously added free space across all filesystems. A filesystem that was filling up could be hidden by the others.
- [PMM-15965](https://perconadev.atlassian.net/browse/PMM-15965): Fixed an issue where the replica set filter on the [MongoDB Collections Overview](../reference/dashboards/dashboard-mongodb-collection_overview.md), [MongoDB Unused Indexes](../reference/dashboards/dashboard-mongodb-unused-indexes.md) and [MongoDB Oplog Details](../reference/dashboards/dashboard-mongodb-oplog-details.md) dashboards could list replica sets from other environments. The **Replication Set** and **Replica Set** filters now list only the replica sets in the selected **Environment**, so choosing one no longer leaves the dashboard empty.

- [PMM-15905](https://perconadev.atlassian.net/browse/PMM-15905): Fixed an issue where clearing the search in an **Inventory** table added `q=undefined` to the page address, so after a reload or from a shared link the table searched for "undefined" and showed no rows.

- [PMM-15964](https://perconadev.atlassian.net/browse/PMM-15964): Fixed an issue where, on slow storage, PMM Server could stop with `pg_ctl: server does not shut down` on first start or during the PostgreSQL 14 to 18 upgrade. PMM Server now waits up to 10 minutes for its built-in PostgreSQL to start or stop.

- [PMM-15901](https://perconadev.atlassian.net/browse/PMM-15901): Fixed an issue where the [Node Summary](../reference/dashboards/dashboard-node-summary.md) dashboard could show information about the wrong node, or miss some of its services. The dashboard now correctly shows the system details of the node you select instead of PMM Server, and lists all its monitored services, including arbiters, ProxySQL and Valkey, with whether each one is up or down. It also has new **Disk Operations** and **Disk IO Utilization** panels, so you can spot when the node's disks are overloaded.
- [PMM-15899](https://perconadev.atlassian.net/browse/PMM-15899): Fixed an issue where PMM Server never became ready when the VictoriaMetrics username or password in `PMM_VM_URL` contained `%` or a character that PMM Server percent-encodes, such as `:`, `@`, `!` or `'`.

- [PMM-16036](https://perconadev.atlassian.net/browse/PMM-16036): Fixed the **Queued Operations** and **Reads & Writes** panels on the [MongoDB Router Summary](../reference/dashboards/dashboard-mongodb-router-summary.md) dashboard showing no data for mongos routers on MongoDB 8.1 and later. On these versions, the panels now show the operations queued and running at the router's normal-priority ingress admission queue.
- [PMM-16036](https://perconadev.atlassian.net/browse/PMM-16036): Fixed MongoDB Advisors that failed or skipped their checks on 8.3, on 8.0 sharded clusters and on nodes with several MongoDB services. [**MongoDB Configuration Write ticket Check**](../advisors/checks/mongodb-non-default-runtime-write-tickets.md) no longer warns on default 8.3 settings, and **MongoDB Replication Lag** now shows the lag in seconds.
- [PMM-15641](https://perconadev.atlassian.net/browse/PMM-15641): Fixed an issue where PMM never collected the WAL file metrics of PostgreSQL, `pg_wal_segments` and `pg_wal_size_bytes`, although it treated the `wal` collector as on by default. The collector stays off by default. To collect these metrics, add `wal` to [`--enable-collectors`](../use/commands/pmm-admin/add.md#collector-options).

## 🔶 Known issues

### No WAL receiver metrics on replicas without a repmgr slot ([PMM-16143](https://perconadev.atlassian.net/browse/PMM-16143))

If you turn on the `stat_wal_receiver` collector with [`--enable-collectors`](../use/commands/pmm-admin/add.md#collector-options), a replica sends no `pg_stat_wal_receiver_*` metrics unless its replication slot is a repmgr slot named `repmgr_slot_<node>`. This affects replicas without a replication slot and replicas set up by other tools, such as Patroni. On a replica with a repmgr slot, `pg_stat_wal_receiver_flushed_lsn` and `pg_stat_wal_receiver_receive_start_tli` show each other's values.

## ⚠️ Breaking changes {% raw %}{#breaking-changes}{% endraw %}

Check these changes before you upgrade. Some need you to do something first, and others change how PMM works afterwards.

### 🗓️ Plan ahead

PMM 3.13.0 (expected January 2027) removes features that [PMM 3.11.0 deprecated](3.11.0.md). Check whether they affect you, so you can prepare before you upgrade to it:

| What's removed | What to do |
|----------------|------------|
| VictoriaMetrics downsampling and reading Prometheus data files | [Prepare if you use downsampling](../reference/third-party/victoria.md#prepare-for-the-end-of-downsampling) |
| PostgreSQL 14 in PMM Server. External PostgreSQL needs version 15 or later. | [Upgrade from PMM 3.9.1 or earlier before 3.13.0](../pmm-upgrade/prepare_postgresql_14_removal.md) |

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)

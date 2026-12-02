# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

### Real-time Query Analytics (RTA) for MySQL

In addition to MongoDB, RTA now works with MySQL, Percona Server for MySQL and MariaDB services. You get the same live view of running queries, with pause, filters and CSV export, so you can see what's happening on your database while a problem is still going on.

For MySQL, RTA also shows:

- statements waiting for locks, the transactions holding those locks and how long they've been waiting, so you can end the transaction at the head of the chain
- inefficient queries, based on row counts and full table scans, while they're still running

RTA for MySQL needs PMM Client 3.12.0 or later on the database host, and you can also control it through the [Real-time Analytics API](https://percona-pmm.readme.io/reference/real-time-analytics). To get started, go to **Query Analytics > Real-time** and [start a session for a MySQL service](../use/qan/QAN-realtime-analytics-mysql.md#start-an-rta-session).

### Spot the hot shard in your MongoDB cluster

If you run a sharded MongoDB cluster, you can now see how the load is spread across your shards, and spot a shard that takes most of the traffic or is missing an index. Until now, the **MongoDB Sharded Cluster Summary** dashboard showed only the total operations on each shard, so you couldn't tell whether reads or writes caused the load, or whether a shard scanned far more documents than it returned.

Four new panels on the dashboard show the load on each shard: **Reads Per Shard** and **Writes Per Shard** show where the traffic goes, and **Documents Scanned Per Shard** and **Query Targeting Per Shard** help you tell a busy shard from one that's missing an index:

![The four per-shard panels: balanced reads, all writes on shard sh1, and shard sh2 scanning millions of documents per second with a query targeting value of about 370](../images/MongoDB_Cluster_Summary_per_shard.png)

To get started, [find your hot shards](../reference/dashboards/dashboard-mongodb-cluster-summary.md#operations-per-shard).

## 🔒 Security updates

- [PMM-15194](https://perconadev.atlassian.net/browse/PMM-15194): PMM now encrypts every credential it stores in a new format, including Valkey TLS certificates and keys and the S3 credentials of backup locations, which earlier versions stored unencrypted. Each credential is bound to the field it is stored in, so a value copied into another field doesn't decrypt. The first start after the upgrade re-encrypts the stored credentials with your existing key, and keeps the values it rewrites in a backup file. It also repairs credentials that key rotation corrupted before PMM 3.9.1, which the [PMM 3.9.1 release notes](3.9.1.md) asked you to re-add, using the previous key that the rotation left next to the key file. PMM Server no longer generates a new key when its key file is missing or doesn't match the stored credentials: it refuses to start instead. Back up the key file with your PMM data before you upgrade, because you can't downgrade afterward. In high availability mode, stop every PMM Server node before the upgrade, also with the PMM HA Helm chart. For details, see [Upgrade from PMM 3.11.0 or earlier](../admin/security/data_encryption.md#upgrade-from-pmm-3110-or-earlier).

## 📈 Improvements

- [PMM-15036](https://perconadev.atlassian.net/browse/PMM-15036): Added **Reads Per Shard**, **Writes Per Shard**, **Documents Scanned Per Shard** and **Query Targeting Per Shard** to the [MongoDB Sharded Cluster Summary](../reference/dashboards/dashboard-mongodb-cluster-summary.md) dashboard. **Operations Per Shard** now counts only `find`, `insert`, `update` and `delete` commands, so its values differ from earlier releases. The **Replica Set** filter is now named **Shard / Replica Set**.
- [PMM-15283](https://perconadev.atlassian.net/browse/PMM-15283): [Real-time Query Analytics](../use/qan/QAN-realtime-analytics-mysql.md) now works with MySQL, Percona Server for MySQL and MariaDB services, so you can see the statements running right now and find the transaction that's holding a lock they're waiting for. For MongoDB services, RTA now shows elapsed times under 10 seconds with millisecond precision, for example `1.500 s`, and the sessions list has a new **Technology** column.
- [PMM-15868](https://perconadev.atlassian.net/browse/PMM-15868): The new [Amazon RDS overview](../use/amazon-rds-overview.md) page, under **Amazon RDS > Overview**, lists the Amazon RDS and Aurora databases that PMM monitors, grouped by Aurora cluster, Multi-AZ DB cluster or replication group. For each group and instance, it shows the role, status, firing alerts, throughput and storage, and links to the instance dashboards. If you attached RDS instances to a PMM Client on another host, upgrade that PMM Client so that PMM gets their AWS details.
- [PMM-15868](https://perconadev.atlassian.net/browse/PMM-15868): [MySQL Amazon Aurora Details](../reference/dashboards/dashboard-mysql-amazon-aurora-details.md) now works on Aurora MySQL 3 without URL variables, and has new rows for cache and local storage (including the cluster volume used), CloudWatch instance resources, replication, write forwarding and parallel query.
- [PMM-15868](https://perconadev.atlassian.net/browse/PMM-15868): The new [PostgreSQL Amazon Aurora Details](../reference/dashboards/dashboard-postgresql-amazon-aurora-details.md) dashboard shows one Aurora PostgreSQL instance: commits, statement throughput and latency, deadlocks, transaction ID age, cache, CloudWatch instance resources and the lag of each reader. The **Amazon RDS** page now opens it for Aurora PostgreSQL instances. For PostgreSQL instances, PMM also stops requesting the CloudWatch metrics that AWS publishes only for MySQL engines, which lowers CloudWatch requests by 19 per collection for each PostgreSQL instance. If a PMM Client on another host monitors your Aurora PostgreSQL instances, upgrade it to get the statement and reader lag graphs.
- [PMM-15868](https://perconadev.atlassian.net/browse/PMM-15868): [CPU Saturation and Max Core Usage](../reference/dashboards/dashboard-node-summary.md#cpu-saturation-and-max-core-usage) panels now show data for Amazon RDS and Aurora nodes that have Enhanced Monitoring turned on.
- [PMM-15868](https://perconadev.atlassian.net/browse/PMM-15868): PMM now stores the CloudWatch `FreeableMemory` metric of Amazon RDS and Aurora instances as `aws_rds_freeable_memory_average`. It was stored as `node_memory_Cached_bytes`, which Enhanced Monitoring also uses for the OS cache. If your custom dashboards or alert rules read `node_memory_Cached_bytes` of RDS nodes as freeable memory, change them to `aws_rds_freeable_memory_average` after you upgrade every PMM Client that monitors those instances: until then, those PMM Clients still store the old name. Data collected before the upgrade keeps the old name.
- [PMM-15868](https://perconadev.atlassian.net/browse/PMM-15868): Metrics of Amazon RDS and Aurora nodes now carry the `environment`, `cluster` and `replication_set` labels of the service on the node, when the node's services agree on them. Users whose [access role](../admin/roles/access-control/labels.md) filters on these labels now see these metrics, so the Amazon RDS page and the OS dashboards of RDS nodes show data for them. If you set one of these labels on the `rds_exporter` agent itself, that value takes precedence over the service's. Because the labels change, graphs of an RDS node can show its metrics twice for a few minutes after the upgrade, or after you change these labels of its service. Changing these labels also restarts the `rds_exporter` that monitors the node, so RDS nodes that share its AWS credentials can miss a data point.
- [PMM-15868](https://perconadev.atlassian.net/browse/PMM-15868): Filesystem metrics of Amazon RDS and Aurora nodes (`node_filesystem_*`) now have an empty `fstype` label, so **Disk Space** panels show their storage. If you filter RDS filesystems by `fstype` in custom dashboards or alert rules, update the filter.

## ✅ Fixed issues

- [PMM-15773](https://perconadev.atlassian.net/browse/PMM-15773): Fixed an issue where a node could stop sending metrics when another `vmagent` process held the metrics queue of PMM Client. PMM Client now stops a `vmagent` that was left running from before it started. If another process takes the queue later, PMM Client logs which process holds it. PMM Server load no longer rises while a `vmagent` keeps failing to start.

- [PMM-15364](https://perconadev.atlassian.net/browse/PMM-15364): Fixed an issue where, on a PMM Server without internet access, the Home dashboard took up to a minute to load and PMM showed **Internal server error.** The Home dashboard now loads right away. The update check stops after 10 seconds, and PMM shows **Failed to check for PMM Server updates.** To skip the check in an air-gapped environment, turn off [Check for updates](../configure-pmm/advanced_settings.md#check-for-updates).
- [PMM-15919](https://perconadev.atlassian.net/browse/PMM-15919): Fixed the PMM UI becoming unavailable after upgrading from PMM 3.9.1 or earlier with your own Grafana database password in `GF_DATABASE_PASSWORD`, which the upgrade reset to the default. PMM now also creates its built-in alert rules when Grafana uses an external PostgreSQL database without TLS through `GF_DATABASE_URL`. PMM Server no longer records its database passwords in `pg_stat_statements` either, where Query Analytics for PMM Server's own PostgreSQL database could show them.
- [PMM-6655](https://perconadev.atlassian.net/browse/PMM-6655): Fixed gaps in the **Amazon Aurora Statement Latency** graph on [MySQL Amazon Aurora Details](../reference/dashboards/dashboard-mysql-amazon-aurora-details.md). A statement type that the instance didn't run during an interval now shows a latency of 0.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)

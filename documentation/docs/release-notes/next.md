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

- [PMM-15683](https://perconadev.atlassian.net/browse/PMM-15683): **MongoDB > Operations > Settings** now shows the range each number field accepts, for example **A whole number from 1 to 8**, and refuses a value outside it before you save. When PMM Extensions refuses a save or reset, the page lists each reason on a readable line that names the fields it applies to by their labels, instead of raw JSON. **Period** no longer offers `seconds`, which the scan schedule never accepted. For details, see [Operations for MongoDB](../use/mongodb-operations.md#change-the-scan-schedule).

- [PMM-15796](https://perconadev.atlassian.net/browse/PMM-15796): **MongoDB > Operations** now checks every precondition it can before an install starts, and reports every problem at once instead of one at a time. The **Nodes** page and the install form block a node whose scans are failing, whose last scan couldn't reach Percona's repository, or that has no package manager. The install form refuses a replica set name already used in the same environment and cluster, and nodes that run different Linux distributions. With the default data path, it blocks a node whose last scan found less than 5 GiB free. Before the install changes anything on the nodes, its pre-check also makes sure that every node resolves the name of every member and, on Ubuntu, that `curl` is installed. **Install MongoDB** on the **Automations** page now opens the **Nodes** page filtered to **Ready to install**. For details, see [Operations for MongoDB](../use/mongodb-operations.md#check-your-nodes).

- [PMM-15974](https://perconadev.atlassian.net/browse/PMM-15974): Scans in [Operations for MongoDB](../use/mongodb-operations.md#how-scans-connect-to-mongodb) no longer need MongoDB credentials, and they no longer read the `/root/.mongodb_uri` file. If you created that file only for scans, you no longer need it. With authentication enabled, MongoDB 8.1 and later answers the version command only after authentication, so scans of those servers don't report the running version.

- [PMM-15878](https://perconadev.atlassian.net/browse/PMM-15878): The **Clusters** tab on **MongoDB > Operations > Fleet** is redesigned. A **Fleet health** card shows how many clusters are healthy, and **Show unhealthy clusters** filters the list to the rest. Search and the **Health**, **Type**, **Environment** and new **Version** filters sit in one bar, and each filter option shows how many clusters it matches. You can group clusters by health status, environment, type or version. Each cluster's health now says why, for example which member is down, the member count turns red while a member is down, and a clock marks a cluster with a member not observed for more than 5 minutes. For details, see [Operations for MongoDB](../use/mongodb-operations.md#view-fleet-health).

## ✅ Fixed issues

- [PMM-15773](https://perconadev.atlassian.net/browse/PMM-15773): Fixed an issue where a node could stop sending metrics when another `vmagent` process held the metrics queue of PMM Client. PMM Client now stops a `vmagent` that was left running from before it started. If another process takes the queue later, PMM Client logs which process holds it. PMM Server load no longer rises while a `vmagent` keeps failing to start.

- [PMM-15364](https://perconadev.atlassian.net/browse/PMM-15364): Fixed an issue where, on a PMM Server without internet access, the Home dashboard took up to a minute to load and PMM showed **Internal server error.** The Home dashboard now loads right away. The update check stops after 10 seconds, and PMM shows **Failed to check for PMM Server updates.** To skip the check in an air-gapped environment, turn off [Check for updates](../configure-pmm/advanced_settings.md#check-for-updates).

- [PMM-15921](https://perconadev.atlassian.net/browse/PMM-15921): Fixed an issue where installing a MongoDB replica set from **MongoDB > Operations** could show as running forever, with nodes stuck on **Installing**. Installs that are already stuck recover after you upgrade. If something goes wrong, the install now shows which node failed and why, so you know [what to fix](../use/mongodb-operations.md#an-install-fails-or-has-to-stop).

- [PMM-15922](https://perconadev.atlassian.net/browse/PMM-15922): Fixed an issue where [Operations for MongoDB](../use/mongodb-operations.md) showed incorrect replication lag, free connections, and CPU usage for replica set members, especially after a primary and a secondary switched roles.

- [PMM-15923](https://perconadev.atlassian.net/browse/PMM-15923): Fixed several issues in **MongoDB > Operations**. Search on **Nodes** and on the **Services** tab of **Fleet** now matches only the names, addresses and endpoints shown, so a search no longer returns unrelated rows. Scanning one node no longer disables **Scan** on every other node. A failed install now says why, under the install summary and when you hover over its status. A new scan no longer collapses a scan group that you have expanded on the **Scans** tab. An install on an Ubuntu node no longer leaves the downloaded packages on the node. For details, see [Operations for MongoDB](../use/mongodb-operations.md).

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)

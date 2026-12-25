# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

### Create PMM Dump datasets in native PMM UI

[**PMM Dump**](../troubleshoot/pmm_dump.md) now runs in native PMM UI, like [**Inventory**](3.11.0.md#inventory-in-native-pmm-ui) and [**Settings**](3.8.0.md#settings-page-now-in-native-pmm-ui), so preparing a dataset for Percona Support looks and works like the rest of PMM. Your PMM Dump bookmarks keep working.

The datasets list shows each dataset's status, services and time window, and says why an action isn't available yet. The create form groups its options into sections, with the time range in your PMM time zone.

![PMM Dump datasets list with Creating, Ready, encrypted and Failed datasets, and two rows selected for Download, Send to Support or Delete](../images/PMM_Dump_datasets.png){ .wn-shot }

[Read more :material-arrow-right:](../troubleshoot/pmm_dump.md)

## 🔒 Security updates

- [PMM-15927](https://perconadev.atlassian.net/browse/PMM-15927): Fixed an issue where [PMM Dump](../troubleshoot/pmm_dump.md) datasets included the passwords of PMM's ClickHouse and VictoriaMetrics databases and the login token of the user who created them, so anyone with the dataset could use them. If you shared a dataset from PMM 3.11.0 or earlier, [revoke these credentials](../troubleshoot/pmm_dump.md#revoke-credentials-from-datasets-created-in-pmm-3110-or-earlier).
- [PMM-16198](https://perconadev.atlassian.net/browse/PMM-16198): Updated the Grafana ClickHouse data source plugin to 4.26.0, which updates its `golang.org/x/net` dependency to v0.64.0 and fixes [CVE-2026-97044](https://nvd.nist.gov/vuln/detail/CVE-2026-97044) and [CVE-2026-97047](https://nvd.nist.gov/vuln/detail/CVE-2026-97047) there. Scanners still report these and other findings in the plugin's Go standard library until Grafana publishes a release built with Go 1.27.5.

## 📈 Improvements

- [PMM-13674](https://perconadev.atlassian.net/browse/PMM-13674): New Kubernetes dashboards replace the **Kubernetes (experimental)** folder. They show your Kubernetes clusters, the database clusters that run in them from any operator, Helm chart or StatefulSet (MySQL, MongoDB, PostgreSQL and Valkey), and every object that needs attention, under a new **Kubernetes** menu. PMM HA reports its own cluster automatically. To monitor a cluster from PMM Server in Docker or Podman, install the collector described in [Monitor Kubernetes](../reference/dashboards/kubernetes_monitor_operators.md). The **Kubernetes Cluster Overview** dashboard is replaced by **Kubernetes Cluster Summary**, and **Databases on Kubernetes - Summary** by **Database Clusters on Kubernetes**: update bookmarks to the old dashboards.
- [PMM-14961](https://perconadev.atlassian.net/browse/PMM-14961): **PMM Dump** now runs in native PMM UI. The **Ignore load** option is now called **Export even when PMM Server is busy**, and it's still on by default. See the [highlight](#create-pmm-dump-datasets-in-native-pmm-ui).
- [PMM-15003](https://perconadev.atlassian.net/browse/PMM-15003): The **Inventory > Add service** pages now run in native PMM UI, like [**Inventory**](3.11.0.md#inventory-page-now-in-native-pmm-ui) since PMM 3.11.0, so adding a service looks and works like the rest of PMM. Your existing links to these pages keep working.
- [PMM-15036](https://perconadev.atlassian.net/browse/PMM-15036): Added **Reads Per Shard**, **Writes Per Shard**, **Documents Scanned Per Shard** and **Query Targeting Per Shard** to the [MongoDB Sharded Cluster Summary](../reference/dashboards/dashboard-mongodb-cluster-summary.md) dashboard. **Operations Per Shard** now counts only `find`, `insert`, `update` and `delete` commands, so its values differ from earlier releases. The **Replica Set** filter is now named **Shard / Replica Set**.
- [PMM-15283](https://perconadev.atlassian.net/browse/PMM-15283): [Real-time Query Analytics](../use/qan/QAN-realtime-analytics-mysql.md) now works with MySQL, Percona Server for MySQL and MariaDB services, so you can see the statements running right now and find the transaction that's holding a lock they're waiting for. For MongoDB services, RTA now shows elapsed times under 10 seconds with millisecond precision, for example `1.500 s`, and the sessions list has a new **Technology** column.
- [PMM-15948](https://perconadev.atlassian.net/browse/PMM-15948): The **Apps** menu now lists the apps that are enabled in PMM Extensions, so a new app can appear in PMM without a PMM upgrade, and an app you disable in PMM Extensions leaves the menu. Opening a disabled app's page tells you that it's disabled. For details, see [Database management apps](../apps/index.md).

## ✅ Fixed issues

- [PMM-14961](https://perconadev.atlassian.net/browse/PMM-14961): Fixed an issue where **Alerts > Status** showed alert times in UTC when your profile had no time zone set. PMM now uses your browser's time zone unless you [set one in your profile](../reference/ui/timezone.md).
- [PMM-15808](https://perconadev.atlassian.net/browse/PMM-15808): Fixed an issue where the **Backup history** panel on the [MongoDB Backup Details](../reference/dashboards/dashboard-mongodb-backup-details.md#backup-history) dashboard showed **Error transforming data** instead of **No data** when the selected cluster had no PBM backups. The panel now lists only finished backups, so a cluster whose first backup is still running also shows **No data**.
- [PMM-15929](https://perconadev.atlassian.net/browse/PMM-15929): Fixed an issue where [**Query Analytics > Real-Time**](../use/qan/QAN-realtime-analytics.md) stayed paused after you closed a query's details, if you had moved to another query with the arrow keys while they were open. Closing the details now resumes auto-refresh if it was running when you opened them. Pressing Escape with no details open no longer resumes a stream you paused.

- [PMM-15003](https://perconadev.atlassian.net/browse/PMM-15003): Fixed two issues when you add a service on **Inventory > Add service**. If you chose HTTPS for an external service, PMM still collected its metrics over HTTP. If you added a MongoDB service with TLS, PMM ignored the **TLS certificate password** that you entered. Both services now connect the way you set them up.

- [PMM-15773](https://perconadev.atlassian.net/browse/PMM-15773): Fixed an issue where a node could stop sending metrics when another `vmagent` process held the metrics queue of PMM Client. PMM Client now stops a `vmagent` that was left running from before it started. If another process takes the queue later, PMM Client logs which process holds it. PMM Server load no longer rises while a `vmagent` keeps failing to start.

- [PMM-15364](https://perconadev.atlassian.net/browse/PMM-15364): Fixed an issue where, on a PMM Server without internet access, the Home dashboard took up to a minute to load and PMM showed **Internal server error.** The Home dashboard now loads right away. The update check stops after 10 seconds, and PMM shows **Failed to check for PMM Server updates.** To skip the check in an air-gapped environment, turn off [Check for updates](../configure-pmm/advanced_settings.md#check-for-updates).
- [PMM-15919](https://perconadev.atlassian.net/browse/PMM-15919): Fixed the PMM UI becoming unavailable after upgrading from PMM 3.9.1 or earlier with your own Grafana database password in `GF_DATABASE_PASSWORD`, which the upgrade reset to the default. PMM now also creates its built-in alert rules when Grafana uses an external PostgreSQL database without TLS through `GF_DATABASE_URL`. PMM Server no longer records its database passwords in `pg_stat_statements` either, where Query Analytics for PMM Server's own PostgreSQL database could show them.
- [PMM-15965](https://perconadev.atlassian.net/browse/PMM-15965): Fixed an issue where the replica set filter on the [MongoDB Collections Overview](../reference/dashboards/dashboard-mongodb-collection_overview.md), [MongoDB Unused Indexes](../reference/dashboards/dashboard-mongodb-unused-indexes.md) and [MongoDB Oplog Details](../reference/dashboards/dashboard-mongodb-oplog-details.md) dashboards could list replica sets from other environments. The **Replication Set** and **Replica Set** filters now list only the replica sets in the selected **Environment**, so choosing one no longer leaves the dashboard empty.

- [PMM-15905](https://perconadev.atlassian.net/browse/PMM-15905): Fixed an issue where clearing the search in an **Inventory** table added `q=undefined` to the page address, so after a reload or from a shared link the table searched for "undefined" and showed no rows.

- [PMM-15901](https://perconadev.atlassian.net/browse/PMM-15901): Fixed an issue where the [Node Summary](../reference/dashboards/dashboard-node-summary.md) dashboard could show information about the wrong node, or miss some of its services. The dashboard now correctly shows the system details of the node you select instead of PMM Server, and lists all its monitored services, including arbiters, ProxySQL and Valkey, with whether each one is up or down. It also has new **Disk Operations** and **Disk IO Utilization** panels, so you can spot when the node's disks are overloaded.
- [PMM-16036](https://perconadev.atlassian.net/browse/PMM-16036): Fixed the **Queued Operations** and **Reads & Writes** panels on the [MongoDB Router Summary](../reference/dashboards/dashboard-mongodb-router-summary.md) dashboard showing no data for mongos routers on MongoDB 8.1 and later. On these versions, the panels now show the operations queued and running at the router's normal-priority ingress admission queue.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)

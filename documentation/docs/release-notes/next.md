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

- [PMM-15878](https://perconadev.atlassian.net/browse/PMM-15878): The **Clusters** tab on **MongoDB > Operations > Fleet** is redesigned. A **Fleet health** card shows how many clusters are healthy, and **Show unhealthy clusters** filters the list to the rest. An **Alerts** card shows the alerts firing on cluster members, or how many MongoDB alert rules watch the clusters. An **Events** card counts what happened to the clusters in the last 7 days, such as MongoDB installs, failed scans and mongod restarts, and shows how many members are failing scans now or waiting for a restart after an upgrade. Search and the **Health**, **Type**, **Environment** and new **Version** filters sit in one bar, and each filter option shows how many clusters it matches. You can group clusters by health status, environment, type or version. Each cluster's health now says why, for example which member is down, the member count turns red while a member is down, and a clock marks a cluster with a member not observed for more than 5 minutes. For details, see [Operations for MongoDB](../use/mongodb-operations.md#view-fleet-health).
- [PMM-15879](https://perconadev.atlassian.net/browse/PMM-15879): Each cluster on **MongoDB > Operations > Fleet** now opens a cluster details page. It shows the cluster's health and members with their database and infrastructure metrics, the key replica set readings at a glance, firing alerts, failed advisor checks and recent events, the last 7 days of oplog window and replication lag, and the last hour's workload and read routing. For details, see [Operations for MongoDB](../use/mongodb-operations.md#view-cluster-details).
- [PMM-16062](https://perconadev.atlassian.net/browse/PMM-16062): The cluster details page on **MongoDB > Operations** now covers sharded clusters. Their members are grouped by router, config server and shard, with each shard's size and members that are down. The page shows the lowest oplog headroom and free disk with the shard that has them, the highest read and write latency, the majority commit lag, and the busiest router's connections. A **Shard balance** section compares each shard's share of the data with its share of writes and reads, and flags a hot shard. A **Workload** section charts reads, writes and write latency through the routers, and names the query with the most load. Each shard and the config servers also open on a page of their own. For details, see [Operations for MongoDB](../use/mongodb-operations.md#view-cluster-details).
- [PMM-14961](https://perconadev.atlassian.net/browse/PMM-14961): **PMM Dump** now runs in native PMM UI. The **Ignore load** option is now called **Export even when PMM Server is busy**, and it's still on by default. See the [highlight](#create-pmm-dump-datasets-in-native-pmm-ui).

## ✅ Fixed issues

- [PMM-14961](https://perconadev.atlassian.net/browse/PMM-14961): Fixed an issue where **Alerts > Status** showed alert times in UTC when your profile had no time zone set. PMM now uses your browser's time zone unless you [set one in your profile](../reference/ui/timezone.md).
- [PMM-15808](https://perconadev.atlassian.net/browse/PMM-15808): Fixed an issue where the **Backup history** panel on the [MongoDB Backup Details](../reference/dashboards/dashboard-mongodb-backup-details.md#backup-history) dashboard showed **Error transforming data** instead of **No data** when the selected cluster had no PBM backups. The panel now lists only finished backups, so a cluster whose first backup is still running also shows **No data**.
- [PMM-15929](https://perconadev.atlassian.net/browse/PMM-15929): Fixed an issue where [**Query Analytics > Real-Time**](../use/qan/QAN-realtime-analytics.md) stayed paused after you closed a query's details, if you had moved to another query with the arrow keys while they were open. Closing the details now resumes auto-refresh if it was running when you opened them. Pressing Escape with no details open no longer resumes a stream you paused.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)

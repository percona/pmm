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
- [PMM-15884](https://perconadev.atlassian.net/browse/PMM-15884): Info tooltips on Grafana dashboards and the **Query ID** tooltip in Query Analytics now use inverted colours, matching the rest of the PMM interface: light tooltips in the dark theme and dark tooltips in the light theme. This makes them easier to read against the page. For the Query Analytics tooltips, see [Overview panel](../use/qan/panels/overview.md#tooltips).

## ✅ Fixed issues

- [PMM-14961](https://perconadev.atlassian.net/browse/PMM-14961): Fixed an issue where **Alerts > Status** showed alert times in UTC when your profile had no time zone set. PMM now uses your browser's time zone unless you [set one in your profile](../reference/ui/timezone.md).
- [PMM-15808](https://perconadev.atlassian.net/browse/PMM-15808): Fixed an issue where the **Backup history** panel on the [MongoDB Backup Details](../reference/dashboards/dashboard-mongodb-backup-details.md#backup-history) dashboard showed **Error transforming data** instead of **No data** when the selected cluster had no PBM backups. The panel now lists only finished backups, so a cluster whose first backup is still running also shows **No data**.
- [PMM-15833](https://perconadev.atlassian.net/browse/PMM-15833): Fixed an issue where PMM HA Cluster stopped collecting the Kubernetes API server's metrics once their response grew past 16 MiB, as it does on OpenShift and on clusters with many CRDs or operators. The `pmm-ha` chart now accepts up to 64 MiB per scrape, the same as PMM's own vmagents. To raise the limit further, see [Sizing PMM HA](https://github.com/percona/percona-helm-charts/blob/main/charts/pmm-ha/docs/SIZING.md#reducing-the-baseline). The vmagent that collects these Kubernetes and cluster component metrics also runs one replica instead of two, so it no longer stores many of their samples twice. If your values file sets `victoriaMetrics.vmagent.replicaCount`, remove it to get this default. If its node fails, it starts on another node within about two minutes. While it's gone, the alerts that read its metrics can't fire, so the new built-in alert [PMM HA vmagent is not reporting](../alert/templates_list.md#pmm_ha_alerts) fires when it has been gone for about 10 minutes.
- [PMM-15929](https://perconadev.atlassian.net/browse/PMM-15929): Fixed an issue where [**Query Analytics > Real-Time**](../use/qan/QAN-realtime-analytics.md) stayed paused after you closed a query's details, if you had moved to another query with the arrow keys while they were open. Closing the details now resumes auto-refresh if it was running when you opened them. Pressing Escape with no details open no longer resumes a stream you paused.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)

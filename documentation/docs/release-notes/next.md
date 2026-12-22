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

- [PMM-14961](https://perconadev.atlassian.net/browse/PMM-14961): **PMM Dump** now runs in native PMM UI. The **Ignore load** option is now called **Export even when PMM Server is busy**, and it's still on by default. See the [highlight](#create-pmm-dump-datasets-in-native-pmm-ui).
- [PMM-15530](https://perconadev.atlassian.net/browse/PMM-15530): Every tool on the [MCP endpoint](../api/mcp.md) now returns structured JSON next to its text. Most results link to the same data in PMM, and a result read over a time range names that window. Errors carry a code and say whether a retry can help. Long lists of services, variables and queries are paged with `limit` and `offset`. The new `pmm_catalog` tool lists the Query Analytics columns that `pmm_top_queries` accepts.
- [PMM-15529](https://perconadev.atlassian.net/browse/PMM-15529): On the [MCP endpoint](../api/mcp.md), `pmm_get_explain` and `pmm_get_schema` now work from a `query_ref` or from a `queryid` alone, and stay within your services. `pmm_query_detail` takes a `query_ref` too. A `query_ref` keeps the time window, so you can explain a query that you saw earlier. `pmm_get_schema` finds the tables of a MySQL query in a live plan. `pmm_query_detail` now reads only your services. `pmm_get_explain` no longer takes the `query` argument: for MongoDB, it explains the example that Query Analytics stored for the query. A `pmm_get_explain` call with `service_id` and `queryid` now searches only the last hour, unless it passes `period_from` and `period_to` or a `query_ref`. Before, such a call found MySQL and PostgreSQL queries of any age, and MongoDB queries of the last 24 hours. To explain an older query, pass `period_from` and `period_to` covering when it ran, or its `query_ref`. Live-inspection calls on one service (`pmm_get_schema`, and `pmm_get_explain` for MySQL and MongoDB) run one at a time per PMM Server replica, and a second call waits up to 10 seconds for the first.
- [PMM-15790](https://perconadev.atlassian.net/browse/PMM-15790): The [MCP endpoint](../api/mcp.md) now answers questions about your metrics. The new `pmm_query_metrics` tool runs a MetricsQL query, instant or over a range, and returns the largest series as points or summaries that fit in 16 KiB. The new `pmm_list_metrics` tool lists metric names, label names, label values and series. The new `pmm_service_health` tool reads the triage signals of one service and its node, taken from the PMM dashboards, and judges nothing. `pmm_catalog` with `kind=metrics` lists the metrics of MySQL, PostgreSQL, MongoDB and the node, each with its meaning, unit and a ready query. Queries are checked before they run: an expression reads at most 7 days and a selector matches at most 2,000 series, or the call fails with the reason. Metric calls are limited per caller and per PMM Server replica, and a call that is refused for its rate says in `retry_after` how long to wait. Label-based access control applies to every metrics tool. `pmm_top_queries` and `pmm_query_detail` now read a window of at most 30 days. For the limits, see [Metrics tools](../api/mcp.md#metrics-tools).

## ✅ Fixed issues

- [PMM-14961](https://perconadev.atlassian.net/browse/PMM-14961): Fixed an issue where **Alerts > Status** showed alert times in UTC when your profile had no time zone set. PMM now uses your browser's time zone unless you [set one in your profile](../reference/ui/timezone.md).
- [PMM-15808](https://perconadev.atlassian.net/browse/PMM-15808): Fixed an issue where the **Backup history** panel on the [MongoDB Backup Details](../reference/dashboards/dashboard-mongodb-backup-details.md#backup-history) dashboard showed **Error transforming data** instead of **No data** when the selected cluster had no PBM backups. The panel now lists only finished backups, so a cluster whose first backup is still running also shows **No data**.
- [PMM-15929](https://perconadev.atlassian.net/browse/PMM-15929): Fixed an issue where [**Query Analytics > Real-Time**](../use/qan/QAN-realtime-analytics.md) stayed paused after you closed a query's details, if you had moved to another query with the arrow keys while they were open. Closing the details now resumes auto-refresh if it was running when you opened them. Pressing Escape with no details open no longer resumes a stream you paused.
- [PMM-14247](https://perconadev.atlassian.net/browse/PMM-14247): Fixed an issue where the MySQL `EXPLAIN` actions API ignored `database`, and ran the `EXPLAIN` in a schema that Query Analytics had recorded for the query. It now runs in the `database` that you pass.
- [PMM-14247](https://perconadev.atlassian.net/browse/PMM-14247): Fixed an issue where [Query Analytics](../use/qan/index.md) matched any one of several custom label filters in a query's details, examples and sparklines, while the query list matched all of them.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)

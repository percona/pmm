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
- [PMM-14247](https://perconadev.atlassian.net/browse/PMM-14247): PMM Server now has an [MCP endpoint](../api/mcp.md), as a Technical Preview. An AI client, such as Claude Code or Cursor, can use it to triage your databases: list services and alerts, find slow queries, read execution plans and table definitions, and query metrics. Its tools are read-only and run with your credentials, so your role applies, and [Access Roles](../admin/roles/access-control/intro.md) filter the Query Analytics and metrics data. The endpoint is off by default: [enable it](../api/mcp.md#enable-the-endpoint) with `PMM_ENABLE_MCP=true`. With access control on, connect with the credentials of a PMM user, because PMM refuses service-account tokens on the Query Analytics and metrics APIs.
- [PMM-14247](https://perconadev.atlassian.net/browse/PMM-14247): PMM now has [PMM Assistant](../use/pmm-assistant.md), a chat panel that answers questions about your databases, as a Technical Preview. It reads PMM through the same read-only tools as the MCP endpoint, with the permissions of the signed-in user. PMM saves each user's chats for 90 days after the last message, and only that user can [open them](../use/pmm-assistant.md#go-back-to-a-chat). Users can turn an answer into a [page](../use/pmm-assistant.md#make-a-page-from-an-answer) to edit and [share by link](../use/pmm-assistant.md#share-a-page), and save what a chat found as an [investigation](../use/pmm-assistant.md#save-an-investigation), to keep or to share. They can [print both, copy them as Markdown, or open a ticket](../use/pmm-assistant.md#print-copy-or-create-a-ticket) with them. Administrators see the [tokens and cost](../use/pmm-assistant.md#see-the-tokens-and-cost-of-all-users) by day, user and model, and can [limit the tokens](../use/pmm-assistant.md#limit-the-cost) that each user takes per day. The assistant is off by default: an administrator connects a model with an OpenAI-compatible API in **Configuration > Settings > AI clients**. The [MCP endpoint](../api/mcp.md#enable-the-endpoint) must be on, and users must open PMM over HTTPS. Questions, and [the PMM data needed to answer them](../use/pmm-assistant.md#data-sent-to-the-model-provider), are sent to that model's provider.
- [PMM-14247](https://perconadev.atlassian.net/browse/PMM-14247): Notifications of [built-in alerts](../alert/built_in_alerts.md), and of alert rules that you create from a template, now have a link, `investigate_url`, that opens the alert in PMM, where [PMM Assistant can investigate it](../use/pmm-assistant.md#investigate-an-alert). You can [add the link](../use/pmm-assistant.md#add-the-link-to-alert-rules) to your existing rules. Because this changes the built-in rules, a built-in alert that is firing during the upgrade notifies you once more. On the page **PMM Assistant**, you can also [investigate several firing alerts together](../use/pmm-assistant.md#investigate-several-alerts-together), and see which ones you investigated before.
- [PMM-14247](https://perconadev.atlassian.net/browse/PMM-14247): While the MCP endpoint is on, PMM opens on a new [Home](../use/pmm-assistant.md#home) page, with the problems that PMM found, a box to ask the assistant, and the charts and pages that you pinned. The earlier **Home** dashboard is still available, and a home dashboard that you, your team or your organization set stays your home.
- [PMM-14247](https://perconadev.atlassian.net/browse/PMM-14247): PMM Assistant and the MCP endpoint can name who holds the connections of a MySQL or PostgreSQL service: the user, the client host and the program. This needs the Editor role. The new tool is `pmm_client_connections`.

## ✅ Fixed issues

- [PMM-14961](https://perconadev.atlassian.net/browse/PMM-14961): Fixed an issue where **Alerts > Status** showed alert times in UTC when your profile had no time zone set. PMM now uses your browser's time zone unless you [set one in your profile](../reference/ui/timezone.md).
- [PMM-15808](https://perconadev.atlassian.net/browse/PMM-15808): Fixed an issue where the **Backup history** panel on the [MongoDB Backup Details](../reference/dashboards/dashboard-mongodb-backup-details.md#backup-history) dashboard showed **Error transforming data** instead of **No data** when the selected cluster had no PBM backups. The panel now lists only finished backups, so a cluster whose first backup is still running also shows **No data**.
- [PMM-15929](https://perconadev.atlassian.net/browse/PMM-15929): Fixed an issue where [**Query Analytics > Real-Time**](../use/qan/QAN-realtime-analytics.md) stayed paused after you closed a query's details, if you had moved to another query with the arrow keys while they were open. Closing the details now resumes auto-refresh if it was running when you opened them. Pressing Escape with no details open no longer resumes a stream you paused.
- [PMM-14247](https://perconadev.atlassian.net/browse/PMM-14247): Fixed an issue where the MySQL `EXPLAIN` actions API ignored `database`, and ran the `EXPLAIN` in a schema that Query Analytics had recorded for the query. It now runs in the `database` that you pass.
- [PMM-14247](https://perconadev.atlassian.net/browse/PMM-14247): Fixed an issue where the `SHOW CREATE TABLE` action of PMM Client failed for a MySQL or MariaDB view with `sql: expected 4 destination arguments in Scan, not 2`. It now returns the view's definition. The fix needs PMM Client 3.13.0 or later, and the PMM user needs the `SHOW VIEW` privilege.
- [PMM-14247](https://perconadev.atlassian.net/browse/PMM-14247): Fixed an issue where [Query Analytics](../use/qan/index.md) matched any one of several custom label filters in a query's details, examples and sparklines, while the query list matched all of them.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)

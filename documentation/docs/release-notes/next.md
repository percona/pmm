# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

### Shorter main menu, grouped by task

Finding your way around PMM is now quicker, thanks to three changes to the main menu:

- **New task groups**: entries are grouped under **Monitor**, **Analyze**, **Browse** and **Administer**, so the menu is shorter and you find what you need faster.
- **Panels in the collapsed menu**: when you collapse the menu to icons to give your dashboards more room, click an icon to open its pages in a panel next to it, without expanding the menu first.
- **Clearer location**: the menu highlights the page you're on and marks the group it belongs to, so you can see where you are.

| New task groups | Panels in the collapsed menu | Clearer location |
|:---:|:---:|:---:|
| ![Main menu grouped under Monitor, Analyze, Browse and Administer](../images/PMM_main_menu.png) | ![Collapsed main menu with the Apps pages open in a panel next to it](../images/PMM_main_menu_collapsed.png) | ![Main menu with the Insights page highlighted and its Advisors group marked](../images/PMM_main_menu_current_page.png) |

Some entries have also moved or been renamed. For example, **Real-time queries** now has its own entry, and **Operations for MongoDB** is under **Apps**. 

To go back to the home dashboard, click the PMM logo. 

As before, you see only the entries that your role and PMM settings allow. [Find where each entry is now](../reference/ui/ui_components.md#1-main-menu).

### Create PMM Dump datasets in native PMM UI

[**PMM Dump**](../troubleshoot/pmm_dump.md) now runs in native PMM UI, like [**Inventory**](3.11.0.md#inventory-in-native-pmm-ui) and [**Settings**](3.8.0.md#settings-page-now-in-native-pmm-ui), so preparing a dataset for Percona Support looks and works like the rest of PMM. Your PMM Dump bookmarks keep working.

The datasets list shows each dataset's status, services and time window, and says why an action isn't available yet. The create form groups its options into sections, with the time range in your PMM time zone.

![PMM Dump datasets list with Creating, Ready, encrypted and Failed datasets, and two rows selected for Download, Send to Support or Delete](../images/PMM_Dump_datasets.png){ .wn-shot }

[Read more :material-arrow-right:](../troubleshoot/pmm_dump.md)

## 🔒 Security updates

- [PMM-15927](https://perconadev.atlassian.net/browse/PMM-15927): Fixed an issue where [PMM Dump](../troubleshoot/pmm_dump.md) datasets included the passwords of PMM's ClickHouse and VictoriaMetrics databases and the login token of the user who created them, so anyone with the dataset could use them. If you shared a dataset from PMM 3.11.0 or earlier, [revoke these credentials](../troubleshoot/pmm_dump.md#revoke-credentials-from-datasets-created-in-pmm-3110-or-earlier).
- [PMM-16198](https://perconadev.atlassian.net/browse/PMM-16198): Updated the Grafana ClickHouse data source plugin to 4.26.0, which updates its `golang.org/x/net` dependency to v0.64.0 and fixes [CVE-2026-97044](https://nvd.nist.gov/vuln/detail/CVE-2026-97044) and [CVE-2026-97047](https://nvd.nist.gov/vuln/detail/CVE-2026-97047) there. Scanners still report these and other findings in the plugin's Go standard library until Grafana publishes a release built with Go 1.27.5.

## 📈 Improvements

- [PMM-15909](https://perconadev.atlassian.net/browse/PMM-15909): The main menu is now shorter and grouped into sections, and some entries have moved. [Find out where they are now](#shorter-main-menu-grouped-by-task).
- [PMM-16064](https://perconadev.atlassian.net/browse/PMM-16064): The dashboards that you star now appear in **Starred** at the top of the main menu, in the order that you choose. PMM saves the order with your user account, so it follows you to any browser. You can also unstar a dashboard from there. [Reorder or unstar your starred dashboards](../reference/ui/ui_components.md#starred-dashboards).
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

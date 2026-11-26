# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

### PMM Dump now in native PMM UI

[**PMM Dump**](../troubleshoot/pmm_dump.md) now joins [**Inventory**](3.11.0.md#inventory-page-now-in-native-pmm-ui), [**Settings**](3.8.0.md#settings-page-now-in-native-pmm-ui) and the other pages that run in native PMM UI. Your existing PMM Dump bookmarks keep working.

You create, download and send the same datasets, now with:

- a list that shows each dataset's status, services and time window at a glance, and says why an action isn't available yet
- a create form grouped into sections, with the time range picked in your PMM time zone
- dialogs that name the datasets they act on


## 🔒 Security updates

## 📈 Improvements

- [PMM-14961](https://perconadev.atlassian.net/browse/PMM-14961): **PMM Dump** now runs in [native PMM UI](#pmm-dump-now-in-native-pmm-ui). The **Ignore load** option is now called **Export even when PMM Server is busy**. It is still on by default, and its help text explains that turning it off makes the export fail when PMM Server stays busy.

## ✅ Fixed issues

- [PMM-15773](https://perconadev.atlassian.net/browse/PMM-15773): Fixed an issue where a node could stop sending metrics when another `vmagent` process held the metrics queue of PMM Client. PMM Client now stops a `vmagent` that was left running from before it started. If another process takes the queue later, PMM Client logs which process holds it. PMM Server load no longer rises while a `vmagent` keeps failing to start.

- [PMM-15364](https://perconadev.atlassian.net/browse/PMM-15364): Fixed an issue where, on a PMM Server without internet access, the Home dashboard took up to a minute to load and PMM showed **Internal server error.** The Home dashboard now loads right away. The update check stops after 10 seconds, and PMM shows **Failed to check for PMM Server updates.** To skip the check in an air-gapped environment, turn off [Check for updates](../configure-pmm/advanced_settings.md#check-for-updates).

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)

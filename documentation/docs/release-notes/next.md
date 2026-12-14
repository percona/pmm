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

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

- [PMM-15909](https://perconadev.atlassian.net/browse/PMM-15909): The main menu is now shorter and grouped into sections, and some entries have moved. [Find out where they are now](#shorter-main-menu-grouped-by-task).
- [PMM-16064](https://perconadev.atlassian.net/browse/PMM-16064): The dashboards that you star now appear in **Starred** at the top of the main menu, in the order that you choose. PMM saves the order with your user account, so it follows you to any browser. You can also unstar a dashboard from there. [Reorder or unstar your starred dashboards](../reference/ui/ui_components.md#starred-dashboards).

## ✅ Fixed issues

## 🔶 Known issues

### Dashboard star stays filled after you unstar the open dashboard ([PMM-16064](https://perconadev.atlassian.net/browse/PMM-16064))

If you unstar the open dashboard from **Starred** in the main menu, the star in the dashboard header stays filled until you reload the page. To star the dashboard again without a reload, click that star twice.

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)

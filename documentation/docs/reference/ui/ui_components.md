# UI components

This section explains how to access the interface, navigate the layout, and use the various controls within PMM.

Here's how the UI is laid out, and what the controls do:

![PMM Interface with numbered components](../../images/PMM_Home_Dashboard_Numbered.png)

1. [Main menu](#1-main-menu) (also called the side menu)
2. [Top navigation bar](#2-top-navigation-bar)
3. [Dashboard actions](#3-dashboard-actions)
4. [View controls](#4-view-controls)
5. [View selectors](#5-view-selectors)

## 1. Main menu

The main menu starts with your [starred dashboards](#starred-dashboards), then groups its entries under four sections: **Monitor**, **Analyze**, **Browse** and **Administer**. **Account** and **Help** follow the last section.

Some entries appear only when they apply. A database appears under **Monitor** only when PMM monitors at least one service of that type, and **PMM HA** appears only when PMM runs as a High Availability cluster. Your role and the PMM settings decide which other entries you see.

| Icon | Name | Section | What you can do |
|:----:|------|---------|-----------------|
| :simple-mongodb: | MongoDB | Monitor | View dashboards for MongoDB performance monitoring. |
| :simple-mysql: | MySQL | Monitor | View specialized dashboards for MySQL database performance monitoring. |
| :simple-postgresql: | PostgreSQL | Monitor | Access PostgreSQL-specific monitoring dashboards and metrics. |
| :material-database: | Valkey | Monitor | View dashboards for Valkey and Redis performance monitoring. |
| :material-monitor-dashboard: | Operating system | Monitor | Monitor server-level metrics including CPU, memory, disk, and network performance. |
| :material-chart-timeline-variant: | Query analytics | Analyze | Analyze database queries over time, identify slow queries, optimize performance, and troubleshoot issues. |
| :material-radar: | Real-time queries | Analyze | Watch the operations that run on your MongoDB services right now. See [Real-time Query Analytics](../../use/qan/QAN-realtime-analytics.md). |
| :material-bell-outline: | Alerts | Analyze | Create and manage [alerts](../../alert/index.md) that notify you when metrics exceed thresholds. |
| :material-earth: | Advisors | Analyze | Run health assessment checks on your databases and view recommendations for improving performance. |
| :material-compass-outline: | Explore data | Analyze | Investigate metrics without creating dashboards, for example with custom [PromQL](https://prometheus.io/docs/prometheus/latest/querying/basics/) queries. |
| :material-chart-line: | Explore metrics | Analyze | Browse metrics and filter them by label without writing queries. Appears only after you [install the Grafana Metrics Drilldown plugin](#enable-explore-metrics-menu). |
| :material-toolbox-outline: | Diagnostics | Analyze | Run diagnostic scripts on your database hosts and send the results to your Percona Support case. See [Support diagnostics](../../apps/support-diagnostics.md). |
| :material-view-grid-outline: | Dashboards | Browse | Browse all dashboards, create [folders](../../use/dashboards-panels/manage-dashboards/create-folders.md), import dashboards, create playlists, and manage snapshots. |
| :material-apps: | Apps | Browse | Open [MySQL Backups](../../apps/mysql-backup.md), the other [apps](../../apps/index.md) enabled in PMM Extensions, and [Operations for MongoDB](../../use/mongodb-operations.md). |
| :material-flask-outline: | Inventory | Browse | View and manage all monitored nodes, services, and agents registered in PMM. Check database and agent status, organize services by clusters, and add or remove monitored instances. |
| :material-backup-restore: | Backups | Browse | Configure and manage your [database backups](../../backup/index.md) and storage locations. |
| :material-server-network: | PMM HA | Administer | Check the health of your PMM High Availability cluster. |
| :material-cog-outline: | Configuration | Administer | Configure PMM settings, check for updates, and manage organizations, users, teams, service accounts, and access roles. |
| :material-account-circle-outline: | Account | | Manage your user profile settings, change your password, set notification preferences, and configure your personal PMM experience. |
| :material-help-circle-outline: | Help | | Access PMM documentation, community forums, and support resources. Export diagnostic logs for troubleshooting and view version information. |

To open your home dashboard, click the PMM logo at the top of the menu. To collapse the menu to icons, click :material-chevron-double-left: next to the logo. In the collapsed menu, an entry with sub-pages opens them in a panel next to it.

### Starred dashboards

**Starred** at the top of the main menu lists the dashboards that you starred, so you can open them in one click. To star a dashboard, click :material-star-outline: in its header. When you star or unstar a dashboard, **Starred** updates right away.

A newly starred dashboard goes to the end of the list. PMM saves the order with your user account, so you see the same order in every browser that you sign in from.

To reorder or unstar your starred dashboards:
{.power-number}

1. Expand the main menu, hover over **Starred** and click :material-pencil-outline: (**Edit starred dashboards**).
2. To move a dashboard, drag it to a new place. From the keyboard, select its handle, press Space to pick it up, use the arrow keys to move it, and press Space again to drop it. You can also click the handle and choose **Move up** or **Move down**.
3. To unstar a dashboard, click :material-trash-can-outline: next to it.
4. When you're done, click :material-pencil-off-outline: (**Done editing**).

## 2. Top navigation bar

The top bar helps you navigate and understand your current location:

- **Dashboard title and breadcrumbs**: Shows your current location and navigation path
- **Search**: Quickly find any dashboard by name
- **Enable kiosk mode**: Displays the current dashboard in full-screen view, hiding the sidebar and navigation elements. Press Esc to exit.
- **View shortcuts**: Access frequently used commands
- **Quick actions menu** — Provides shortcuts to common tasks without navigating through the sidebar

## 3. Dashboard actions

- **Star**: Add the dashboard to [**Starred**](#starred-dashboards) at the top of the main menu.
- **Make editable**:  Unlock the dashboard for editing. Built-in dashboards are read-only by default.
- **Export**: Download the dashboard as a JSON file for backup or import into another PMM instance. 
- **Share**: Share dashboards or panels via direct or shortened links, or export panels as rendered PNG images.

## 4. View controls

Customize how you view your dashboard data:

- **Time range selector**: Focus on specific time periods (last hour, day, week)
- **Refresh button**: Manually update dashboard data or set automatic refresh intervals

## 5. View selectors

Filter your monitoring data using these contextual options:

- **Interval**: Control the data granularity (Auto, 1m, 5m, etc.)
- **Environment**: Focus on specific deployment environments
- **Node Names**: Filter metrics to specific servers
- **PMM Annotations**: Toggle visibility of important events on your timelines

These selectors change based on the dashboard you're viewing, showing only relevant options.

## Enable **Explore metrics** menu

Explore metrics lets you visually browse and filter available metrics without writing PromQL queries. It is powered by the Grafana Metrics Drilldown plugin, which you can enable from the **Plugins** page:
{.power-number}

1. Click the PMM logo to open your home dashboard.
2. Click :material-magnify: in the top bar, type **plugins** and select **Plugins**.
3. On the **Plugins** page, search for **Grafana Metrics Drilldown**.
4. Select the plugin and click **Install**.

This adds **Explore metrics** under **Analyze** in the main menu. For more information, see [Grafana Metrics Drilldown](https://grafana.com/docs/grafana-cloud/visualizations/simplified-exploration/metrics).

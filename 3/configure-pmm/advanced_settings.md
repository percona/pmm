> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Advanced PMM settings

*Image: !*

## Data retention

**Data retention** specifies how long data is stored by PMM Server. By default, time-series data is stored for 30 days. You can adjust the data retention time to balance your system’s available disk space with your metrics history requirements.

### Set data retention via the API

If you configure data retention using the [Change Settings API](https://percona-pmm.readme.io/reference/changesettings) (`PUT /v1/server/settings`), express the value in seconds. Hours and minutes formats are not supported and will return an error.

For example, to set 30-day retention: `"data_retention": "2592000s"`

## Telemetry

The **Telemetry** switch enables gathering and sending basic **anonymous** data to Percona, which helps us to determine where to focus the development and what is the uptake for each release of PMM. Specifically, gathering this information helps determine if we need to release patches to legacy versions beyond support, determine when supporting a particular version is no longer necessary, and understand the best frequency of releases.

PMM Telemetry is based on data collected by various PMM components and stored inside PMM Server

When PMM is installed, telemetry is not sent immediately. Before the first telemetry report is generated, PMM provides users with a 24-hour grace period to disable telemetry.

To see the metrics being collected by telemetry, from the [main menu](https://docs.percona.com/percona-monitoring-and-management/3/reference/ui/ui_components.md#1-main-menu) navigate to **Configuration > Settings > Advanced settings > Telemetry** and hover over the exclamation mark.

*Image: !image*

We do not gather anything that can identify your system, but consider the following:

1. The Country Code is evaluated from the submitting IP address before being discarded.
1. We do create an “instance ID” - a random string generated using UUID v4. This instance ID is generated to distinguish new instances from existing ones, for figuring out instance upgrades.

The first telemetry reporting of a new PMM Server instance is delayed by 24 hours to allow enough time to disable the service for those that do not wish to share any information.

The landing page for this service, [check.percona.com](https://check.percona.com), explains what this service is.

Grafana’s [anonymous usage statistics](https://grafana.com/docs/grafana/latest/administration/configuration/#reporting-enabled) is not managed by PMM. To activate it, you must change the PMM Server container configuration after each update.

You can also disable telemetry with the `-e DISABLE_TELEMETRY=1` option in your docker run statement for the PMM Server.

For information on the various config parameters for telemetry, see the [config file](https://github.com/percona/pmm/blob/main/managed/services/telemetry/config.default.yml).

## Check for updates

When this option is on, PMM checks for new versions and shows them in the **PMM Upgrade** panel on the Home dashboard and on **Configuration > Updates**.

If PMM Server can’t reach the Percona version service, the check stops after 10 seconds and PMM shows **Couldn’t check for PMM Server updates. Check that PMM Server can reach check.percona.com.** In an air-gapped environment, turn off **Check for updates** to skip the check, or start PMM Server with [`PMM_ENABLE_UPDATES=0`](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/env_var.md#feature-controls).

## Advisors

Advisor settings have their own tab, **Configuration > Settings > Advisors**. On that tab, you can enable or disable Advisors, set **Advisor history retention**, and configure **Advisor notifications**, including the **Default recipients** and **Default severities**. PMM reports the findings on the **Advisors > Insights** page. You can also [choose when the checks run](https://docs.percona.com/percona-monitoring-and-management/3/advisors/schedule-advisor-checks.md).

## Percona Alerting

Enables [Percona Alerting](https://docs.percona.com/percona-monitoring-and-management/3/alert/index.md) and reveals the **Percona templated alerts** option on the **Alerting** page.

## QAN for PMM Server

By default, Query Analytics (QAN) does not display queries from PMM Server’s internal PostgreSQL database, keeping your dashboards focused on monitored databases rather than PMM’s operational activity.

Enable this setting to troubleshoot PMM Server performance issues, monitor resource usage in [High Availability (HA) deployments](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/HA.md), or verify that applications aren’t misusing the default `postgres` database.

When enabled, open **Query Analytics (QAN)** from the main menu, then filter by the `pmm-server-postgresql` service to view PMM Server queries.

You’ll see queries related to PMM’s inventory, settings, Advisor checks, alerts, backups, and authentication. These queries are typically lightweight so any spikes in volume, latency, or unexpected entries may indicate performance issues or database misuse.

Warning

The default `postgres` database should only be used by PMM’s internal operations. Applications should always use dedicated databases.

## Backup Management

Enables [Backup Management](https://docs.percona.com/percona-monitoring-and-management/3/backup/index.md) option and reveals the **Backup** page from where you can:

- create and restore MongoDB and MySQL backups
- automate backup scheduling
- set retention policies
- monitor your backup and restore activity

## Public Address

The address or hostname PMM Server will be accessible at. Click **Get from browser** to have your browser detect and populate this field automatically.

## Microsoft Azure monitoring

Caution

This is a technical preview feature.

Activates Microsoft Azure monitoring.

## Operations for MongoDB

Caution

This is a Developer Preview feature.

Enables [Operations for MongoDB](https://docs.percona.com/percona-monitoring-and-management/3/use/mongodb-operations.md) and reveals **MongoDB > Operations** in the sidebar, where you can check the health of your MongoDB clusters and install Percona Server for MongoDB replica sets.

This setting requires [PMM Extensions](https://docs.percona.com/percona-monitoring-and-management/3/apps/deploy-pmm-extensions.md). If PMM can’t reach PMM Extensions, the setting doesn’t turn on.

If PMM Server was started with `PMM_ENABLE_OM=1`, you can’t change the setting in the UI: **Apply changes** returns an error.

> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# About Percona Alerting

Alerting notifies of important or unusual activity in your database environments so that you can identify and resolve problems quickly. When something needs your attention, Percona Alerting can be configured to automatically send you a notification through your specified contact points.

Percona Alerting is enabled by default in the PMM Settings. This feature adds the **Alert templates** option on the main menu and alert template options on the **Alerts** page.

These options enable you to create alerts based on a set of Percona-supplied templates with common events and expressions for alerting.

Some templates also support [per-node threshold overrides](https://docs.percona.com/percona-monitoring-and-management/3/alert/alert-thresholds.md), letting you set a different threshold for individual nodes without editing the rule.

You can also [alert on slow queries](https://docs.percona.com/percona-monitoring-and-management/3/alert/alert_rules.md#set-up-query-performance-alerts) using the query data that Query Analytics collects.

## Alert types

Percona Alerting is powered by Grafana infrastructure. It leverages Grafana’s advanced alerting capabilities and provides pre-configured Alert templates that simplify creating powerful alerting rules.

Depending on the datasources that you want to query, and the complexity of your required evaluation criteria, Percona Alerting enables you to create the following types of alerts:

- **Percona templated alerts**: alerts based on a set of Percona-supplied templates with common events and expressions for alerting. If you want to use custom expressions in alert rules, you can create your own alert rule templates.
- **Grafana managed alerts**: alerts that handle complex conditions and can span multiple different data sources like SQL, Prometheus, InfluxDB, etc. These alerts are stored and executed by Grafana.

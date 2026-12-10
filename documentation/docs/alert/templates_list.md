# Alert templates

Use these templates to get alerted about common problems, such as high CPU load or a database going down, without writing the alert rules yourself. You [create an alert rule from a template](alert_rules.md#create-an-alert-rule) and adjust the values if you need to. Some templates, such as the ones for PMM itself, are [already turned on for you](built_in_alerts.md).

This page explains how to find, add and manage templates on the **Alerts > Templates** page, and lists the built-in templates in the [template catalog](#template-catalog).

## Browse templates

The **Alerts > Templates** page lists the built-in templates and the custom templates that you added. The **Source** column shows which is which: **Built-in** or **Custom**.

To narrow the list, use the controls above the table:

- **Category**: the technology a template applies to, such as **MySQL**, **Node** or **Query Analytics**. Each option shows how many templates it contains.
- **Source** and **Severity**: built-in or custom templates, and the default severity of the alerts.
- **Dynamic only**: templates with a threshold that you can [override for individual nodes](alert-thresholds.md). These templates carry a **Dynamic** badge.
- The search field: matches the template summary and name.

To reset the list, click :material-filter-off-outline: **Clear filters**. The filters are part of the page URL, so they stay in place when you reload the page or share the link.

![Alert templates page](../images/alert-templates-list.png)

Each row has a :material-dots-vertical: **More actions** menu with **View details**, **Copy YAML** and **Download .yaml**. With the **Editor** or **Admin** role, each row also has a **Create alert rule** button, and the menu also has **Duplicate**, **Edit** and **Delete**. To download several templates at once, select their rows and click **Download .yaml**.

## View a template

Click a row to open the template details at the bottom of the page. The **Details** tab shows the template summary, category, severity, pending period and source, its parameters with their ranges and defaults, and its expression. The **Raw data** tab shows the template YAML.

From the details, you can:

- Click **Create alert rule** to [create an alert rule from the template](alert_rules.md#create-an-alert-rule). This button is available with the **Editor** or **Admin** role.
- Click **Duplicate** to [make an editable copy](#duplicate-a-template). This button is available with the **Editor** or **Admin** role.
- Click **Download .yaml** to save the template as a file.
- Use the arrow buttons to move to the previous or next template in the list.
- Click :material-share-variant-outline: **Copy link** to copy a link that opens the page with this template's details.

![Alert template details](../images/alert-template-details.png)

## Add a template

To add a template, you need the **Editor** or **Admin** role. You can also store template files in the `/srv/alerting/templates` directory, where PMM loads them at startup. For the fields that a template contains, see [Define a custom template](alert_rules.md#define-a-custom-template).

To add a template on the **Alerts > Templates** page:
{.power-number}

1. Click **New template**. The **New alert template** page opens.
2. Write or paste the template YAML, click **Upload file** to load a `.yaml` file, or click **Insert example** to start from an example.
3. Check the **Preview** panel. PMM checks the YAML as you type and validates the template on the server without saving it. When the template is ready, the panel shows **Valid template** and what PMM will store: the name, summary, category, severity, pending period and parameters. Otherwise, the editor marks the line with the problem.
4. Click **Add template**.

The template appears in the list with the **Custom** source.

## Duplicate a template

Built-in templates are read-only. To change one, duplicate it and edit the copy. To duplicate a template, you need the **Editor** or **Admin** role.

To duplicate a template:
{.power-number}

1. Open the template details, or open the :material-dots-vertical: **More actions** menu on the row, and click **Duplicate**. The **Duplicate template** page opens with a copy of the template.
2. Change the template YAML. PMM changes the name and summary of the copy so that they don't clash with the original.
3. Click **Add copy**.

## Edit a template

With the **Editor** or **Admin** role, you can edit custom templates that were added on the **Alerts > Templates** page or through the API. Templates loaded from `/srv/alerting/templates` are read-only, like the built-in ones.

To edit a template:
{.power-number}

1. On the template row, open the :material-dots-vertical: **More actions** menu and click **Edit**. The **Edit template** page opens.
2. Change the template YAML. The name line is locked, because PMM identifies templates by name. To rename a template, duplicate it and delete the original.
3. Check the **Changes** panel. It lists each change with its old and new value, such as a new default threshold.
4. Click **Save changes**. PMM returns to the list.

![Editing an alert template](../images/alert-template-editor.png)

Saving changes only the template. Alert rules already created from it keep their settings.

If you leave the page with unsaved changes, for example by clicking **Cancel**, PMM asks before discarding them.

## Delete a template

To delete a custom template, open the :material-dots-vertical: **More actions** menu on its row, click **Delete**, and confirm with **Delete template**. Alert rules already created from the template keep working, because they don't depend on it.

## Template catalog

Browse the alert templates by what they monitor:

- [Operating System templates](#os_alerts)
- [PMM templates](#pmm_alerts)
- [PMM High Availability (HA)templates](#pmm_ha_alerts)
- [PMM internal component templates](#pmm_component_alerts)
- [Query Analytics templates](#qan_alerts)
- [MongoDB templates](#mongodb_alerts)
- [PBM templates](#pbm_alerts)
- [MySQL templates](#mysql_alerts)
- [PostgreSQL templates](#postgresql_alerts)
- [ProxySQL templates](#proxysql_alerts)

<a id="os_alerts"></a>
### Operating System (OS) templates

| Area | Template name | Description | Database technology |
| :----|:------------- | :---------- | :------------------ |
| OS | **Node high CPU load** | Monitors node CPU usage and alerts when it surpasses 80% (default threshold). Provides details about specific nodes experiencing high CPU load, indicating potential performance issues or scaling needs. This template has a **Dynamic** badge meaning that you can [set per-node threshold overrides](alert-thresholds.md) without editing the rule. | MySQL, MongoDB, PostgreSQL |
| OS | **Memory available less than a threshold** | Tracks available memory on nodes and alerts when free memory drops below 20% (default threshold). Helps prevent system instability due to memory constraints. | MySQL, MongoDB, PostgreSQL |
| OS | **Node high swap filling up** | Monitors node swap usage and alerts when it exceeds 80% (default threshold). Indicates potential memory pressure and performance degradation, allowing for timely intervention. | MySQL, MongoDB, PostgreSQL |

<a id="pmm_alerts"></a>
### PMM templates

| Area | Template name | Description | Database technology |
| :----|:------------- | :---------- | :------------------ |
| PMM | **PMM agent down** | Monitors PMM Agent status and alerts when an agent becomes unreachable, indicating potential host or agent issues. | MySQL, MongoDB, PostgreSQL, ProxySQL |
| PMM | **Backup failed [Technical Preview]** | Monitors backup processes and raises alerts on failures. Provides details about the failed backup artifact and affected service to ensure data safety and recovery readiness. This template is currently in [Technical Preview](../reference/glossary.md) and is intended for testing purposes only, as it is subject to change. | MySQL, MongoDB, PostgreSQL, ProxySQL |

<a id="pmm_ha_alerts"></a>
### PMM High Availability (HA) templates

These templates warn you when a [PMM HA Cluster](../install-pmm/install-HA-clustered.md) has no leader, splits into separate clusters, keeps switching leaders, loses nodes, or runs low on disk space.

You don't need to create rules from these templates yourself. PMM adds them to every PMM HA Cluster and turns them on automatically. To get notified, customize the rules, or turn them off, see [Manage the built-in alert rules](built_in_alerts.md).

| Template name | Description |
|:------------- | :---------- |
| **PMM HA cluster has no active leader** | Alerts when no PMM Server node is the leader. While this lasts, you can't open the PMM UI or use the API, and cluster-wide tasks such as Advisor checks and scheduled backups stop. |
| **PMM HA split-brain detected** | Alerts when more than one node acts as the leader at the same time, because the nodes have formed separate clusters instead of one. |
| **PMM HA leader is flapping** | Alerts when a node goes through more than 5 leader elections within 10 minutes, usually because of an unstable network or a node that keeps restarting. |
| **PMM HA node unreachable** | Alerts when fewer PMM Server nodes report in than the number configured in `PMM_HA_PEERS`, which means at least one node is down or cut off from the others. |
| **PMM HA quorum at risk** | Alerts when only the minimum number of nodes needed to keep PMM running are still up, so losing one more node would stop PMM. Applies to clusters of three or more nodes. |
| **PMM HA disk space usage is high** | Alerts when a persistent volume in the PMM HA namespace stays more than 80% full for 10 minutes. When a volume fills up, VictoriaMetrics and ClickHouse stop storing new data, and PostgreSQL shuts down, which takes PMM Server down with it. |

#### Coverage limitations

In these situations, the HA alerts stay silent, fire a different alert than you might expect, leave out details, or fire when nothing is wrong:

| Situation | What to expect |
|-----------|----------------|
| Every PMM Server node goes down at once | No alert fires, because no node is left to report the problem. To catch a full outage, monitor the PMM address from outside the cluster. |
| A network problem cuts off one node | *PMM HA leader is flapping* fires, not *PMM HA split-brain detected*, because the isolated node keeps trying to become the leader and fails. The split-brain alert covers the rarer case where nodes start up without finding each other and each forms its own cluster. It fires only if the isolated node can still send metrics to VictoriaMetrics. |
| One or more nodes are missing | *PMM HA node unreachable* names a missing node only if the node reported in the last 6 hours. If more than one node is missing, check **PMM HA > Identify Nodes** to see all of them. |
| The cluster has one or two nodes | *PMM HA quorum at risk* doesn't apply. Rely on *PMM HA node unreachable* instead. |
| You change `PMM_HA_PEERS` | *PMM HA node unreachable* and *PMM HA quorum at risk* can fire until the rolling restart finishes. Wait for the rollout to complete before you treat them as real failures. |

<a id="pmm_component_alerts"></a>
### PMM internal component templates

These templates warn you when VictoriaMetrics, ClickHouse, Grafana, or the Query Analytics API on PMM Server stops responding.

You don't need to create rules from these templates yourself. PMM adds them to every PMM Server and turns them on automatically. To get notified, customize the rules, or turn them off, see [Manage the built-in alert rules](built_in_alerts.md).

| Template name | Description |
|:------------- | :---------- |
| **PMM VictoriaMetrics is down** | Alerts when a VictoriaMetrics component stops responding. Covers the single instance on a standalone PMM Server and the `vmselect`, `vminsert`, `vmstorage`, and `vmagent` components on a PMM HA Cluster. |
| **PMM ClickHouse is down** | Alerts when the ClickHouse instance that stores Query Analytics (QAN) data stops responding. While this lasts, QAN stops collecting data. Metrics aren't affected. |
| **PMM Grafana is down** | Alerts when a Grafana instance stops responding. The PMM UI, dashboards, and alert rules all depend on Grafana. |
| **PMM Query Analytics API is down** | Alerts when the QAN API (`qan-api2`) stops responding. While this lasts, QAN stops accepting new data and the QAN page doesn't load. |

#### Coverage limitations

Whether the component alerts fire depends on which component fails and how:

| Situation | What to expect |
|-----------|----------------|
| VictoriaMetrics or Grafana is down everywhere | These alerts can't fire, because Grafana evaluates them using data from VictoriaMetrics. Instead, every alert rule shows a data source error at the same time. To catch a full outage, monitor PMM from outside. |
| One VictoriaMetrics component or one Grafana instance fails on a PMM HA Cluster | The matching alert fires while the other components keep working. |
| ClickHouse or the QAN API is down | The matching alert always fires, because VictoriaMetrics keeps running and records the failure. |
| A VictoriaMetrics or ClickHouse pod on a PMM HA Cluster isn't monitored by the `pmm-ha` Helm chart | The alert for that pod stays silent instead of firing. |
| A PMM Client stops reporting | These alerts cover PMM Server only. Use the *PMM agent down* template instead. |

<a id="qan_alerts"></a>
### Query Analytics templates

Use these templates to get alerted when queries slow down on your services, based on the data that Query Analytics collects. You can also [write your own Query Analytics template](alert_rules.md#set-up-query-performance-alerts).

| Area | Template name | Description | Database technology |
| :----|:------------- | :---------- | :------------------ |
| QAN | **QAN slow queries** | Alerts when the slowest query on a service in the last 5 minutes runs longer than 10 seconds (default threshold). Uses the maximum query time for MySQL slow log and MongoDB, and the average query time for PostgreSQL and MySQL Performance Schema. Alerts carry the standard node and service labels, such as `service_name`, `node_name`, `region`, and `environment`, so you can filter and route them like metric alerts. You can [set per-node threshold overrides](alert-thresholds.md) without editing the rule. | MySQL, MongoDB, PostgreSQL |

<a id="mongodb_alerts"></a>
### MongoDB templates

| Area | Template name | Description | Database technology |
| :----|:------------- | :---------- | :------------------ |
| MongoDB | **MongoDB down** | Detects when a MongoDB instance becomes unavailable, enabling rapid response to maintain database accessibility. When monitoring MongoDB sharded clusters, alerts using this template detect outages in any cluster component (configuration servers, Mongos routers, data-bearing nodes, and arbiters). | MongoDB |
| MongoDB | **MongoDB restarted** | Detects recent MongoDB restarts, alerting if an instance has been restarted within the last 5 minutes (default threshold). Facilitates investigation of unexpected downtime and potential issues.  | MongoDB |
| MongoDB | **MongoDB DBPath disk space utilization** | Monitors disk space usage in MongoDB's data directory and alerts when it exceeds set thresholds. Helps prevent storage-related issues and ensures adequate space for database operations.  | MongoDB |
| MongoDB | **MongoDB host SSL certificate expiry** | Tracks SSL certificate expiration dates for MongoDB hosts and alerts when certificates are approaching expiry. Enables timely certificate renewal to maintain secure connections.  | MongoDB |
| MongoDB | **MongoDB oplog window** | Monitors the oplog window size and alerts when it falls below the recommended threshold (typically 24-48 hours). Ensures sufficient time for secondary nodes to replicate data and maintain cluster consistency.  | MongoDB |
| MongoDB | **MongoDB read tickets** | Tracks read ticket availability in the WiredTiger storage engine and alerts when it falls below set thresholds. Helps optimize read performance and identify potential bottlenecks.  | MongoDB |
| MongoDB | **MongoDB replication lag is high** | Monitors replication lag and alerts when it exceeds acceptable thresholds. Crucial for maintaining data consistency across replicas and identifying synchronization issues.  | MongoDB |
| MongoDB | **MongoDB ReplicaSet has no primary** | Detects when a replica set loses its primary node and alerts users. Indicates that the cluster is in read-only mode, potentially affecting write operations and overall database functionality.  | MongoDB |
| MongoDB | **MongoDB sharded cluster has no active mongos** | Detects when no mongos router of a sharded cluster responds, so applications can't reach the cluster. Needs [the same cluster name on every mongos](../install-pmm/install-pmm-client/connect-database/mongodb.md#add-replica-sets-and-sharded-clusters). | MongoDB |
| MongoDB | **MongoDB member is in unusual state** | Identifies and alerts when replica set members enter unusual states such as Recovering, Startup, or Rollback. Helps maintain cluster health and performance by enabling quick intervention.  | MongoDB |
| MongoDB | **MongoDB write tickets** | Monitors write ticket availability in the WiredTiger storage engine and alerts when it falls below set thresholds. Aids in optimizing write performance and identifying potential bottlenecks.  | MongoDB |
| MongoDB | **MongoDB too many chunk migrations** | Monitors amount of chunk migrations in a MongoDB sharded cluster and alerts if they are more than set thresholds.  | MongoDB |

<a id="pbm_alerts"></a>
### PBM (Percona Backup for MongoDB) templates

| Area | Template name | Description | Database technology |
| :----|:------------- | :---------- | :------------------ |
| PBM | **MongoDB PBM Agent down** | Monitors the status of Percona Backup for MongoDB (PBM) Agents and alerts when an Agent becomes unresponsive. This indicates potential issues with the host system or with the PBM Agent itself.  | MongoDB |
| PBM | **MongoDB PBM backup has failed** | Monitors the status of backups and alerts if they fail.  | MongoDB |
| PBM | **MongoDB PBM backup duration** |Monitors the time taken to complete a backup and alerts when it exceeds set thresholds. If the backup did not complete, no alerts are sent.  | MongoDB |
| PBM | **MongoDB PBM backup size** | Monitors the amount of disk space taken by a completed backup and alerts when it exceeds set thresholds. If the backup did not complete, no alerts are sent.  | MongoDB |
| PBM | **MongoDB stale PBM backup** | Monitors the time of the last successful backup. If it is older than the configured threshold, it sends an alert. | MongoDB | 

<a id="mysql_alerts"></a>
### MySQL templates

| Area | Template name | Description | Database technology |
| :----|:------------- | :---------- | :------------------ |
| MySQL | **MySQL down** | Monitors MySQL instance availability and alerts when any MySQL service becomes unreachable. Enables quick response to maintain database services.  | MySQL |
| MySQL | **MySQL replication running IO** | Tracks MySQL replication I/O thread status and alerts if it stops running on a replica. Crucial for ensuring data is being received from the primary server. On a multi-source replica, it alerts once for each replication channel whose I/O thread stops, and names the channel.  | MySQL |
| MySQL | **MySQL replication running SQL** | Monitors MySQL replication SQL thread status and alerts if it stops running on a replica. Essential for verifying that received data is being applied correctly to maintain data consistency. On a multi-source replica, it alerts once for each replication channel whose SQL thread stops, and names the channel.  | MySQL |
| MySQL | **MySQL restarted** | Detects recent MySQL restarts, alerting if an instance has been restarted within the last 5 minutes (default threshold). Aids in investigating unexpected downtime and potential issues.  | MySQL |
| MySQL | **MySQL connections in use** | Tracks MySQL connection usage and alerts when the percentage of active connections exceeds 80% of the maximum allowed (default threshold). Helps prevent performance degradation due to connection overload.  | MySQL |

<a id="postgresql_alerts"></a>
### PostgreSQL templates

| Area | Template name | Description | Database technology |
| :----|:------------- | :---------- | :------------------ |
| PostgreSQL | **PostgreSQL down** | Detects when PostgreSQL instances become unavailable, enabling quick response to maintain database services. Provides details about affected services and nodes.  | PostgreSQL |
| PostgreSQL | **PostgreSQL restarted** | Identifies recent PostgreSQL restarts, alerting if an instance has been restarted within the last 5 minutes (default threshold). Aids in investigating unexpected downtime and potential issues.  | PostgreSQL |
| PostgreSQL | **PostgreSQL connections in use** | Monitors PostgreSQL connection usage and alerts when the percentage of active connections exceeds 80% of the maximum allowed (default threshold). Helps prevent performance degradation due to excessive connections.  | PostgreSQL |
| PostgreSQL | **PostgreSQL index bloat is high** | Detects excessive index bloat and alerts users. Helps identify performance degradation due to bloated indexes, enabling timely maintenance to improve query performance.  | PostgreSQL |
| PostgreSQL | **PostgreSQL high number of dead tuples** | Monitors the accumulation of dead tuples in relations and alerts when they exceed set thresholds. Indicates potential issues with vacuum settings and helps optimize storage and query performance.  | PostgreSQL |
| PostgreSQL | **PostgreSQL has a high number of statement timeouts** | Tracks and alerts on frequent query cancellations due to statement timeouts. Helps identify various issues such as high load, poorly written queries, or inadequate resource allocation.  | PostgreSQL |
| PostgreSQL | **PostgreSQL table bloat is high** | Detects excessive table bloat and alerts users. Indicates a need to adjust vacuum settings for specific relations or globally, helping to maintain optimal query performance and storage efficiency.  | PostgreSQL |
| PostgreSQL | **PostgreSQL high rate of transaction rollbacks** | Monitors the ratio of transaction rollbacks to commits and alerts on high rates. Helps identify potential application or database issues leading to frequent transaction failures.  | PostgreSQL |
| PostgreSQL | **PostgreSQL tables not auto analyzed** | Identifies tables that are not being auto-analyzed and alerts users. Crucial for maintaining accurate statistics and generating proper query execution plans.  | PostgreSQL |
| PostgreSQL | **PostgreSQL tables not auto vacuumed** | Detects tables that are not being auto-vacuumed and alerts users. Essential for managing bloat, optimizing storage, and maintaining overall database health.  | PostgreSQL |
| PostgreSQL | **PostgreSQL unused replication slot** | Identifies and alerts on unused replication slots. Helps prevent excessive WAL retention and potential disk space issues, especially when replicas are offline.  | PostgreSQL |

<a id="proxysql_alerts"></a>
### ProxySQL templates

| Area | Template name | Description | Database technology |
| :----|:------------- | :---------- | :------------------ |
| ProxySQL | **ProxySQL server status** | Monitors ProxySQL server status and alerts when a server transitions to OFFLINE_SOFT (3) or OFFLINE_HARD (4) state. Includes critical details such as server endpoint, hostgroup, and associated ProxySQL service. This alert is essential for maintaining high availability and preventing database access disruptions.  | ProxySQL |

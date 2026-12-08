# Override alert thresholds for individual nodes and services

You can change an alert rule's threshold for individual nodes or services without editing or duplicating the rule. Use this when one alert rule applies to most nodes or services but a few need a different limit. Node overrides are available starting with PMM 3.10.0, and service overrides starting with PMM 3.12.0.

## How dynamic thresholds work

A template can mark a threshold parameter as overridable. On the **Alerts &gt; Templates** page, these templates carry a **Dynamic** badge. You can also [make a parameter overridable in a custom template](#make-a-parameter-overridable-in-a-custom-template).

The template decides whether you override the threshold for nodes or for services. The following built-in templates carry the **Dynamic** badge:

| Template | Override for |
|----------|--------------|
| `pmm_node_high_cpu_load` | Nodes |
| `pmm_qan_slow_queries` | Nodes |
| `pmm_postgresql_too_many_connections` | Services |

Node and service overrides are independent. An override for a node doesn't change the threshold of the services on that node, and an override for a service doesn't change the threshold of its node.

When you create an alert rule from a Dynamic template:

- The threshold value you enter becomes the rule's default for every node or service. It doesn't change if you modify the rule later.
- An override replaces the default for one node or service, and the others keep the default.
- Alert descriptions that include the threshold show the value in effect for the node or service that fired.
- Copies of a rule share the same overrides. To manage them separately, create a new rule from the template instead.
- If PMM Server is unavailable for more than 5 minutes, nodes and services with overrides fall back to the rule's default until overrides are restored.

![Dynamic badge on the alert templates list](../images/alert-template-dynamic-badge.png)

## Prerequisites

Before you start, make sure that:

- You have the **Admin** role.
- Percona Alerting is enabled.
- The alert rule was created in PMM 3.10.0 or later from a template with a **Dynamic** badge, such as `pmm_node_high_cpu_load`. For `pmm_postgresql_too_many_connections`, the rule must be created in PMM 3.12.0 or later. To create one, see [Add an alert rule based on a template](alert_rules.md#create-an-alert-rule).

## Override a threshold for a node

To set a different threshold for one node:
{.power-number}

1. Go to **Inventory &gt; Nodes**.
2. Click the :material-dots-vertical: icon next to the node, then select **Override alert thresholds**.

    ![Override alert thresholds action on the Nodes tab](../images/alert-thresholds-inventory-action.png)

3. In the **Override** column, enter the threshold for this node. The value uses the unit in the **Unit** column and must be within the range that the template allows.

    ![Alert thresholds dialog for a node](../images/alert-thresholds-modal.png)

4. Click **Submit changes**. PMM shows **Alert thresholds updated**.

The alert rule uses the new threshold from its next evaluation, usually within a minute. The threshold must stay breached for the rule's **Duration** before the alert fires.

If a value is out of range, correct it and click **Submit changes** again.

## Override a threshold for a service

To set a different threshold for one service:
{.power-number}

1. Go to **Inventory &gt; Services**.
2. Click the :material-dots-vertical: icon next to the service, then select **Override alert thresholds**.
3. In the **Override** column, enter the threshold for this service. The value uses the unit in the **Unit** column and must be within the range that the template allows.
4. Click **Submit changes**. PMM shows **Alert thresholds updated**.

The alert rule uses the new threshold from its next evaluation, usually within a minute.

The dialog lists only the alert rules that support service overrides. If there are none, it shows **No alert rules support threshold overrides for this service.**

## Reset a threshold to the default

To remove an override and return a node or service to the rule's default:
{.power-number}

1. Go to **Inventory &gt; Nodes** or **Inventory &gt; Services**, click the :material-dots-vertical: icon next to the node or service, then select **Override alert thresholds**.
2. Click the :material-restart: icon (**Reset to default**) next to the threshold, or clear the **Override** field.
3. Click **Submit changes**.

Entering the default value removes the override. PMM does not store a copy of it.

## Make a parameter overridable in a custom template

To enable overrides for a parameter in a [custom template](alert_rules.md#define-a-custom-template), the template must meet these requirements:

- uses **queries**, **expressions**, and **condition** instead of **expr**
- marks the parameter with `type: float` and `overridable: true`
- uses the parameter as the whole right-hand side of a comparison, for example `$A > [[ .threshold ]]`; expressions like `$A > [[ .threshold ]] * 100` are rejected
- compares the parameter against the same query in every expression that uses it
- for service overrides, sets `override_scopes: [service]` on the parameter
- keeps the label that PMM matches overrides on in query results, or a column with that name for a ClickHouse query: `node_name` for node overrides, `service_name` for service overrides
- reduces a [ClickHouse query](alert_rules.md#build-the-template) before the comparison, for example `$B > [[ .threshold ]]` where `B` is a `reduce` expression over the query

You can find every other field in the [custom template fields](alert_rules.md#define-a-custom-template).

??? info "Example: CPU load alert with an overridable threshold"
    {% raw %}
    ```yaml
    templates:
      - name: custom_node_high_cpu_load
        version: 1
        summary: Node high CPU load
        queries:
          - ref_id: A
            expr: |-
              (1 - avg by(node_name) (rate(node_cpu_seconds_total{mode="idle"}[5m]))) * 100
        expressions:
          - ref_id: C
            type: math
            expression: "$A > [[ .threshold ]]"
        condition: C
        params:
          - name: threshold
            summary: A percentage from configured maximum
            unit: "%"
            type: float
            range: [0, 100]
            value: 80
            overridable: true
        for: 5m
        severity: warning
        annotations:
          summary: Node high CPU load ({{ $labels.node_name }})
          description: |-
            {{ $labels.node_name }} CPU load is more than [[ .threshold ]]%.
    ```
    {% endraw %}

## Limitations

Dynamic thresholds have the following limitations:

- Overrides apply to individual nodes or services. You can't override a threshold for a whole cluster.
- A parameter accepts either node overrides or service overrides, not both.
- Among the built-in templates, only `pmm_node_high_cpu_load`, `pmm_qan_slow_queries`, and `pmm_postgresql_too_many_connections` support overrides.
- The dialog for a service lists every rule that supports service overrides, including rules that don't monitor that service, such as the PostgreSQL connections rule for a MySQL service. An override on such a rule has no effect.
- When a rule compares a ClickHouse query with an overridable threshold, PMM applies the default threshold only to nodes that also send metrics. A node that sends only Query Analytics data gets no default threshold, so its alerts fire only if you set an override for it.
- Rules created before PMM 3.10.0 don't support overrides, and neither do rules created from `pmm_postgresql_too_many_connections` before PMM 3.12.0. To enable them, make sure your template is Dynamic, then delete the rule and recreate it. If your template uses `expr`, [make it Dynamic first](#make-a-parameter-overridable-in-a-custom-template).


## Automate threshold changes with the API

You can list, set, and clear thresholds with the PMM API, for example to apply the same overrides to many nodes or services at once. For the endpoints, see the alerting section of the [PMM API reference](https://percona-pmm.readme.io/reference/introduction).

## Next steps

- [Configure contact points](contact_points.md) to receive the alerts.
- [Silence alerts](silence_alerts.md) during planned maintenance.
- [Browse the alert template catalog](templates_list.md).

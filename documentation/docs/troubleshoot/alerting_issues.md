# Percona Alerting issues

## No Alert rule templates tab on the Alerting page

Percona Alerting option isn't active.
{.power-number}

1. Go to **Configuration > Settings > Advanced Settings**.
2. Enable **Percona Alerting**.

## Custom alert rule templates not migrated to Percona Alerting

After upgrading from the latest PMM 2 version to PMM 3, you will find all your alert templates under **Alerts > Alert templates**.

If you have any templates available in the `/srv/ia/templates` folder, make sure to transfer them to `/srv/alerting/templates` as PMM 3 will look for custom templates in this location.

## Unreachable external IP addresses

If you get an email or page from your system that the IP is not reachable from outside my organization, do the following:

To configure your PMM Server’s Public Address, select  **Configuration > Settings > Advanced Settings**, and supply an address to use in your alert notifications.

## Alert templates are disabled

Built-in alerts are not editable, but you can copy them and edit the copies. 

If you create a custom alert rule template, you will have access to edit.

## No alert when every mongos router is down

The **MongoDB sharded cluster has no active mongos** alert counts only mongos routers that have a cluster name. It also needs a high metrics resolution of 2 minutes or less and a medium one of 3 minutes or less. It takes about 5 minutes to detect an unreachable mongos host or PMM Client.

To fix it, [add every mongos with the same cluster name](../install-pmm/install-pmm-client/connect-database/mongodb.md#add-replica-sets-and-sharded-clusters), and check the [metrics resolution](../configure-pmm/metrics_res.md), also for mongos exporters that have their own resolution.

## A mongos alert fires while mongos routers are up

The **MongoDB sharded cluster has no active mongos** alert treats mongos routers with different environments as separate clusters. To fix it, [give all mongos routers of a cluster the same environment, or none](../install-pmm/install-pmm-client/connect-database/mongodb.md#add-replica-sets-and-sharded-clusters).

## A mongos alert resolves while the cluster is still down

The **MongoDB sharded cluster has no active mongos** alert resolves after every mongos router has been down for 7 days, or for the data retention period if that's shorter. Check the cluster directly until it's back.

# Percona Alerting issues

## No Templates page in the Alerts menu

The **Alerts > Templates** page is available only when Percona Alerting is enabled. To enable it:
{.power-number}

1. Go to **Configuration > Settings > Advanced Settings**.
2. Enable **Percona Alerting**.

## Custom alert rule templates not migrated to Percona Alerting

After upgrading from the latest PMM 2 version to PMM 3, you will find all your alert templates on the **Alerts > Templates** page.

If you have any templates available in the `/srv/ia/templates` folder, make sure to transfer them to `/srv/alerting/templates` as PMM 3 will look for custom templates in this location.

## Unreachable external IP addresses

If you get an email or page from your system that the IP is not reachable from outside my organization, do the following:

To configure your PMM Server’s Public Address, select  **Configuration > Settings > Advanced Settings**, and supply an address to use in your alert notifications.

## Alert templates can't be edited

Built-in templates and templates loaded from `/srv/alerting/templates` are read-only. To change one, [duplicate it](../alert/templates_list.md#duplicate-a-template) and edit the copy. You can [edit](../alert/templates_list.md#edit-a-template) custom templates that you added on the **Alerts > Templates** page or through the API, if you have the **Editor** or **Admin** role.

## No alert when every mongos router is down

The **MongoDB sharded cluster has no active mongos** alert counts only mongos routers that have a cluster name. It takes about 5 minutes to detect an unreachable mongos host or PMM Client.

To fix it, [add every mongos with the same cluster name](../install-pmm/install-pmm-client/connect-database/mongodb.md#add-replica-sets-and-sharded-clusters).

## A mongos alert fires while mongos routers are up

The **MongoDB sharded cluster has no active mongos** alert can fire while mongos routers are up for these reasons:

- **Only some mongos routers are in PMM.** The alert knows only the mongos routers you added, so it fires when those are down, even if others are up. [Add every mongos with the same cluster name](../install-pmm/install-pmm-client/connect-database/mongodb.md#add-replica-sets-and-sharded-clusters).
- **The mongos routers have different environments.** The alert treats them as separate clusters. [Give all mongos routers of a cluster the same environment, or none](../install-pmm/install-pmm-client/connect-database/mongodb.md#add-replica-sets-and-sharded-clusters).
- **The high metrics resolution is above 2 minutes.** The alert fires, then resolves by itself. Set the high resolution to 2 minutes or less.

## A mongos alert resolves while the cluster is still down

The **MongoDB sharded cluster has no active mongos** alert can resolve while every mongos router is still down for these reasons:

- **The medium metrics resolution is above 3 minutes.** The alert resolves, then fires again. Set the medium resolution to 3 minutes or less.
- **The cluster has been down for 7 days**, or for the data retention period if that's shorter. Check the cluster directly until it's back.

The default and the fixed [metrics resolution](../configure-pmm/metrics_res.md) presets are within these limits. Check **Custom** values, and mongos exporters that have their own resolution.

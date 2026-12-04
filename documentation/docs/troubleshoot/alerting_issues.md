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
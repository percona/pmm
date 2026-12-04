> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Manage access roles

You can manage roles in PMM by editing or deleting a role.

## Edit roles

To edit access roles:

1. From the [main menu](https://docs.percona.com/percona-monitoring-and-management/3/reference/ui/ui_components.md), go to **Configuration > Settings > Advanced settings** then enable **Access control**.
1. Go to **Users and access > Access roles**.
1. In the **Options** column, click the ellipsis (three vertical dots) next to the role you want to edit, then select **Edit** to open the **Edit role** page.
1. Make the required changes to the role.
1. Click **Save changes**.

## Set a role as default

When a user signs in to PMM for the first time and the user has no role assigned, the user is automatically assigned the **Default** role. For administrators, the default role provides a convenient way to configure default permissions for new users.

To set a role as default, do the following:

1. From [main menu](https://docs.percona.com/percona-monitoring-and-management/3/reference/ui/ui_components.md), go to **Configuration > Settings > Advanced Settings** and enable the **Access control** option.
1. Go to **Users and access > Access roles**.
1. On the **Options** column, click the ellipsis (three vertical dots) next to the role you want to set, then select **Set as default**.

## Remove roles

To remove access roles, do the following:

1. From [main menu](https://docs.percona.com/percona-monitoring-and-management/3/reference/ui/ui_components.md), go to **Configuration > Settings > Advanced Settings** and enable the **Access control** option.
1. Go to **Users and access > Access roles**.
1. In the **Options** column, click the ellipsis (three vertical dots) next to the role you want to remove, then select **Delete**.
1. Click **Confirm and delete role**.

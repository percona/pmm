> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Restore a MySQL backup

Deprecated

This feature is deprecated and will be replaced by [MySQL Backups](https://docs.percona.com/percona-monitoring-and-management/3/apps/mysql-backup.md) under **Apps > MySQL Backups** when [PMM Extensions](https://docs.percona.com/percona-monitoring-and-management/3/apps/index.md) reaches GA. Both options are currently in Tech Preview and run alongside each other. Backups created in one are not visible in the other.

## Restore compatibility

MySQL backups can be restored to the same service it was created from, or to a compatible one.

To restore a backup:

1. Go to **Backup > All backups** and find the backup that you want to restore.
1. Click the three dots in the **Actions** column to check all the information for the backup, then click **Restore from backup**.
1. In the **Restore from backup** dialog, select **Same service** to restore to a service with identical properties or **Compatible services** to restore to a compatible service.
1. Select one of the available service names from the drop-down menu.
1. Check the values, then click **Restore**.
1. Go to the **Restores** tab to check the status of the restored backup.

During restoring, PMM disables all the scheduled backup tasks for the current service. Remember to re-enable them manually after the restore.

> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Create a MySQL backup

Deprecated

This feature is deprecated and will be replaced by [MySQL Backups](https://docs.percona.com/percona-monitoring-and-management/3/apps/mysql-backup.md) under **Apps > MySQL Backups** when [PMM Extensions](https://docs.percona.com/percona-monitoring-and-management/3/apps/index.md) reaches GA. Both options are currently in Tech Preview and run alongside each other. Backups created in one are not visible in the other.

Before creating a backup, make sure to check the [MySQL backup prerequisites](https://docs.percona.com/percona-monitoring-and-management/3/backup/mysql-backup/mysql_prerequisites.md).

To create a backup:

1. Go to **Backup > All backups**.

1. Click **Create backup**.

1. Specify the type of backup that you want to create: **On Demand** or **Schedule Backup**.

1. Enter a unique name for this backup.

1. Choose the service to back up from the Service name drop-down menu. This automatically populates the **DB Technology** field and selects the **Physical** data model, as this is the only model available for MySQL backups.

1. Choose a storage location for the backup. MySQL currently only supports storing backups to Amazon S3. If no options are available here, see the [Create a storage location topic](https://docs.percona.com/percona-monitoring-and-management/3/backup/prepare_storage_location.md) section above.

1. If you’re creating scheduled backups, also specify the backup type, the schedule, and a retention policy for your backup:

   - **Backup Type**: currently, PMM only supports **Full** backup types for MySQL.
   - **Schedule**: configure the frequency and the start time for this backup.

   Important

   Make sure that the schedule you specify here does not create overlapping jobs or overhead on the production environment. Also check that your specified schedule does not overlap with production hours.

   - **Retention**: this option is only available for Snapshot backups stored on S3-compatible object storage. If you want to keep an unlimited number of backup artifacts, type `0`.

1. Leave the **Folder** field as is. This field is relevant for MongoDB backups to ensure compatibility with PBM wokflows and comes prefilled with the cluster label.

1. Expand **Advanced Settings** to specify the settings for retrying the backup in case of any issues. You can either let PMM retry the backup again (**Auto**), or do it again yourself (**Manual**). Auto retry mode enables you to select up to ten retries and an interval of up to eight hours between retries.

1. To start creating the backup artifact, click **Backup** or **Schedule** at the top of the window, depending on whether you are creating a scheduled or an on-demand backup.

1. Go to the **All Backups** tab, and check the **Status** column. An animated ellipsis icon shows that a backup is currently being created.

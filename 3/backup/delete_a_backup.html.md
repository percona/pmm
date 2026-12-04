> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Delete a backup

You can only delete backup artifacts stored on Amazon S3-compatible. Local backups must be removed manually.

To delete a backup:

1. Go to **Backup > All backups** and find the row with the backup you want to delete.
1. Click the arrow in the **Actions** column to check all the information for the backup, then click **> Delete backup**.
1. In the **Delete backup artifact** dialog box, enable **Delete from storage** if you also want to delete the actual backup content besides just the backup register.
1. Click **Delete**.

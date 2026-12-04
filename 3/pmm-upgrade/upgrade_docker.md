> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Manual upgrade: Upgrade PMM Server using Docker

## Before you begin

Before starting the upgrade, complete these preparation steps to ensure you can recover your system if needed and confirm compatibility with the new version:

1. [Create a backup](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/backup_container.md) before upgrading, as downgrades are not possible. Therefore, reverting to a previous version requires a backup made prior to the upgrade.

1. Verify your current PMM version: Check your current PMM version by navigating to **Configuration > Updates** or by running the following command:

   ```sh
   docker exec -it pmm-server curl -ku admin:admin https://localhost:8443/v1/version
   ```

1. If your current version is PMM 3.9.1 or earlier and you use the built-in database, this upgrade also migrates your PMM Server data from PostgreSQL 14 to PostgreSQL 18, so the first start takes longer than usual. [Prepare for the PostgreSQL migration](https://docs.percona.com/percona-monitoring-and-management/3/pmm-upgrade/prepare_postgresql_14_removal.md#check-whether-this-affects-you).

## Upgrade steps

Follow these steps to upgrade your PMM Server while preserving your monitoring data and settings. In case of any issues, you can restore your system using the backup created in the preparation steps.

1. Stop the current container:

   ```sh
   docker stop pmm-server
   ```

1. Pull the latest image:

   ```sh
   docker pull percona/pmm-server:3
   ```

1. Rename the original container:

   ```sh
   docker rename pmm-server pmm-server-old
   ```

1. Run the new container:

   ```sh
   docker run \
   --detach \
   --restart always \
   --publish 443:8443 \
   --volumes-from pmm-server-old \
   --name pmm-server \
   percona/pmm-server:3
   ```

1. After upgrading, verify that PMM Server is running correctly and all your data is accessible. You can always [restore your PMM Server](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/restore_container.md) using the backup you created above.

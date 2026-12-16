> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Manual upgrade: Upgrade PMM Server using Podman

## Before you begin

Before starting the upgrade, complete these preparation steps to ensure you can recover your system if needed and confirm compatibility with the new version:

1. [Create a backup](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/podman/backup_container_podman.md) before upgrading, as downgrades are not possible. Therefore, reverting to a previous version requires a backup made prior to the upgrade.

1. Verify your current PMM version: Check your current PMM version by navigating to **Configuration > Updates** or by running the following command:

   ```sh
   podman exec -it pmm-server \
   curl -ku admin:admin https://localhost/v1/version
   ```

1. If your current version is PMM 3.9.1 or earlier and you use the built-in database, this upgrade also migrates your PMM Server data from PostgreSQL 14 to PostgreSQL 18, so the first start takes longer than usual. [Prepare for the PostgreSQL migration](https://docs.percona.com/percona-monitoring-and-management/3/pmm-upgrade/prepare_postgresql_14_removal.md#check-whether-this-affects-you).

1. Upgrading doesn’t change your service file. To get the latest changes to it, [update the existing service file](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/podman/index.md#update-an-existing-service-file).

## Upgrade steps

Follow these steps to upgrade your PMM Server while preserving your monitoring data and settings. In case of any issues, you can restore your system using the backup created in the preparation steps.

1. Update PMM version by editing the PMM Server environment file. Replace 3.0.0 with your target version number:

   ```sh
   sed -i "s/PMM_IMAGE=.*/PMM_IMAGE=docker.io/percona/pmm-server:3.0.0/g" ~/.config/systemd/user/pmm-server.env
   ```

1. Pre-pull the new image to ensure a faster restart:

   ```sh
   source ~/.config/systemd/user/pmm-server.env
   podman pull ${PMM_IMAGE}
   ```

1. Restart PMM Server:

   ```sh
   systemctl --user restart pmm-server
   ```

1. After the upgrade, verify that PMM Server is running correctly:

   ```sh
   podman ps | grep pmm-server
   ```

1. Check the logs for any errors:

   ```sh
   podman logs pmm-server
   ```

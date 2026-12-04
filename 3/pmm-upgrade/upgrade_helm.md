> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Upgrade PMM Server on a Kubernetes single instance

Upgrade a single PMM Server instance deployed on Kubernetes with the [`percona/pmm`](https://github.com/percona/percona-helm-charts/tree/main/charts/pmm) chart when you want to move to a new PMM release.

Percona releases new chart versions to update containers when:

- A new version of the main container is available
- Significant changes are made
- Critical vulnerabilities are addressed

## Before you begin

Before starting the upgrade, complete these preparation steps:

1. [Create a backup](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/helm/backup_container_helm.md) before upgrading. Downgrades are not supported, so a backup is your only recovery option if something goes wrong.
1. If your current version is PMM 3.9.1 or earlier and you use the built-in database, this upgrade also migrates your PMM Server data from PostgreSQL 14 to PostgreSQL 18, so the first start takes longer than usual. [Prepare for the PostgreSQL migration](https://docs.percona.com/percona-monitoring-and-management/3/pmm-upgrade/prepare_postgresql_14_removal.md#check-whether-this-affects-you).

## Upgrade PMM Server

Follow these steps to upgrade your PMM Server while preserving your monitoring data and settings. You can restore from your backup if needed.

1. Update the Helm repository:

   ```sh
   helm repo update percona
   ```

1. Upgrade PMM:

   ```sh
   helm upgrade pmm -f values.yaml --set podSecurityContext.runAsGroup=null --set podSecurityContext.fsGroup=null percona/pmm
   ```

1. After the upgrade, verify that PMM Server is running correctly and all your data is accessible:

   ```sh
   kubectl get pods | grep pmm-server
   ```

1. Check the logs for any errors:

   ```sh
   kubectl logs deployment/pmm-server
   ```

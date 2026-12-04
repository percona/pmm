> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Uninstall PMM using Helm

Remove PMM Server deployed via Helm in a Kubernetes cluster.

Data loss warning

This permanently removes PMM Server and all monitoring data. Ensure you have backed up any important data before uninstalling.

## Prerequisites

- [Unregister PMM Client](https://docs.percona.com/percona-monitoring-and-management/3/uninstall-pmm/unregister_client.md) from PMM Server
- Helm and kubectl access to the cluster
- Permissions to manage resources in the namespace where PMM is deployed

## Uninstall steps

Follow these steps to completely remove PMM Server from your Kubernetes cluster. Helm removes most components, but some resources such as persistent volumes and secrets must be deleted manually.

1. Uninstall the `pmm` Helm release and remove all resources associated with the PMM release and the release history:

   ```sh
   helm uninstall pmm
   ```

1. Manually remove remaining resources as Helm does not delete PVC, PV, and any snapshots:

```sh
# Delete persistent volume claims
kubectl get pvc | grep pmm
kubectl delete pvc <pvc-name>

# Delete secrets (if no longer needed)
kubectl delete secret pmm-secret
# The copy of the encryption key; delete it only together with the data it encrypts
kubectl delete secret pmm-encryption-key

# Delete any remaining config maps
kubectl get configmap | grep pmm
kubectl delete configmap <configmap-name>
```

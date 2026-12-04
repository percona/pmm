> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# About uninstalling PMM

To completely remove PMM from your system:

1. [Unregister PMM Client from PMM Server](https://docs.percona.com/percona-monitoring-and-management/3/uninstall-pmm/unregister_client.md) to disconnect from PMM Server and clean up monitoring

1. Uninstall PMM Client to remove the software using your installation method:

   - [Uninstall PMM client with Docker container](https://docs.percona.com/percona-monitoring-and-management/3/uninstall-pmm/uninstall_docker.md)
   - [Uninstall PMM using Helm](https://docs.percona.com/percona-monitoring-and-management/3/uninstall-pmm/uninstall_helm.md)
   - [Uninstall PMM client with package manager](https://docs.percona.com/percona-monitoring-and-management/3/uninstall-pmm/uninstall_package_manager.md)

Warning

Always unregister before uninstalling to avoid orphaned monitoring data on your PMM Server.

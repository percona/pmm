> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Uninstall PMM Client using Docker container

Completely remove the PMM Client Docker container, image, and client services configuration data.

Data loss warning

This permanently removes PMM Server and all monitoring data. Ensure you have backed up any important data before uninstalling.

## Prerequisites

- [Unregister PMM Client](https://docs.percona.com/percona-monitoring-and-management/3/uninstall-pmm/unregister_client.md) from PMM Server
- Docker access on the system

To uninstall PMM Client with the Docker container:

1. Stop the pmm-client container:

   ```sh
   docker stop pmm-client
   ```

1. Remove the container:

   ```sh
   docker rm pmm-client
   ```

1. Remove the PMM Client image:

   ```sh
   docker rmi $(docker images | grep "percona/pmm-client" | awk {'print $3'})
   ```

1. Remove the data volume:

   ```sh
   docker volume rm pmm-client-data
   ```

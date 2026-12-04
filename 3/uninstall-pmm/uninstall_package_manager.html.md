> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Uninstall PMM Client using package manager

This removes PMM Client installed via system package managers (APT, YUM, etc.).

Data loss warning

This permanently removes PMM Server and all monitoring data. Ensure you have backed up any important data before uninstalling.

## Prerequisites

- [Unregister PMM Client](https://docs.percona.com/percona-monitoring-and-management/3/uninstall-pmm/unregister_client.md) from PMM Server
- Root or sudo access to the system

## Uninstall steps

To uninstall PMM client with package manager:

**Debian-based distributions**

To uninstall PMM client with Debian-based distributions:

1. Uninstall the PMM Client package.

   ```sh
   sudo apt remove -y pmm-client
   ```

1. Remove the Percona repository

   ```sh
   sudo dpkg -r percona-release
   ```

**Red Hat-based distributions**

To uninstall PMM client with Red Hat based distributions:

1. Uninstall the PMM Client package.

   ```sh
   sudo yum remove -y pmm-client
   ```

1. Remove the Percona repository

   ```sh
   sudo yum remove -y percona-release
   ```

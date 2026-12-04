> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Install PMM Client manually using binaries

This method allows you to install PMM Client using pre-compiled binary packages on a wide range of Linux distributions, for both x86_64 and ARM64 architectures.

Installing from binaries offers these advantages:

- supports Linux distributions not covered by package managers
- doesn’t require package managers
- allows installation without root permissions (unique to this method)
- provides complete control over the installation location

Tip for quick installation

For a quick installation:

- Download the PMM Client tar.gz file
- Extract it
- Run `./install_tarball` (or with `-u` flag to preserve existing config during upgrades)

## Prerequisites

Complete these essential steps before installation:

1. Check [system requirements](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/prerequisites.md) to ensure your environment meets the minimum criteria.
1. [Install and configure PMM Server](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/index.md) as you’ll its IP address or hostname to configure the Client.
1. [Set up firewall rules](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/network_and_firewall.md) to allow communication between PMM Client and PMM Server.
1. [Create database monitoring users](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/prerequisites.md#database-monitoring-requirements) with appropriate permissions for the databases you plan to monitor.

Version information

The commands below are for the latest PMM release. If you want to install a different release, make sure to update the commands with your required version number.

## Installation and setup

Binary installation adapts to your environment’s permission model. Complete the installation first, then register your node for monitoring.

### Install PMM Client

Select the appropriate instructions based on your access level:

**With root permissions**

To install with root/administrator privileges:

1. Download the PMM Client package for your architecture:

   **For x86_64 (AMD64)**

   ```sh
   wget https://downloads.percona.com/downloads/pmm3/3.11.0/binary/tarball/pmm-client-3.11.0-x86_64.tar.gz
   ```

   **For ARM64 (aarch64)**

   ```sh
   wget https://downloads.percona.com/downloads/pmm3/3.11.0/binary/tarball/pmm-client-3.11.0-aarch64.tar.gz
   ```

1. Download the corresponding checksum file to verify integrity:

   **For x86_64 (AMD64)**

   ```sh
   wget https://downloads.percona.com/downloads/pmm3/3.11.0/binary/tarball/pmm-client-3.11.0-x86_64.tar.gz.sha256sum
   ```

   **For ARM64 (aarch64)**

   ```sh
   wget https://downloads.percona.com/downloads/pmm3/3.11.0/binary/tarball/pmm-client-3.11.0-aarch64.tar.gz.sha256sum
   ```

1. Verify the download:

   **For x86_64 (AMD64)**

   ```sh
   sha256sum -c pmm-client-3.11.0-x86_64.tar.gz.sha256sum
   ```

   **For ARM64 (aarch64)**

   ```sh
   sha256sum -c pmm-client-3.11.0-aarch64.tar.gz.sha256sum
   ```

1. Unpack the package and move into the directory:

   **For x86_64 (AMD64)**

   ```sh
   tar xfz pmm-client-3.11.0-x86_64.tar.gz && cd pmm-client-3.11.0
   ```

   **For ARM64 (aarch64)**

   ```sh
   tar xfz pmm-client-3.11.0-aarch64.tar.gz && cd pmm-client-3.11.0
   ```

1. Set the installation directory:

   ```sh
   export PMM_DIR=/usr/local/percona/pmm
   ```

1. Run the installer:

   ```sh
   sudo ./install_tarball
   ```

1. Update your PATH:

   ```sh
   PATH=$PATH:$PMM_DIR/bin
   ```

1. Create symbolic links to make PMM commands available system-wide:

   ```sh
   sudo ln -s /usr/local/percona/pmm/bin/pmm-agent /usr/local/bin/pmm-agent
   sudo ln -s /usr/local/percona/pmm/bin/pmm-admin /usr/local/bin/pmm-admin
   ```

1. Set up the agent:

   ```sh
   sudo pmm-agent setup --config-file=/usr/local/percona/pmm/config/pmm-agent.yaml --server-address=192.168.1.123 --server-insecure-tls --server-username=admin --server-password=admin
   ```

1. Run the agent:

   ```sh
   sudo pmm-agent --config-file=${PMM_DIR}/config/pmm-agent.yaml
   ```

**Without root permissions**

Follow these steps for environments where you don’t have root access:

1. Download the PMM Client package for your architecture:

   **For x86_64 (AMD64)**

   ```sh
   wget https://downloads.percona.com/downloads/pmm3/3.11.0/binary/tarball/pmm-client-3.11.0-x86_64.tar.gz
   ```

   **For ARM64 (aarch64)**

   ```sh
   wget https://downloads.percona.com/downloads/pmm3/3.11.0/binary/tarball/pmm-client-3.11.0-aarch64.tar.gz
   ```

1. Download the corresponding checksum file to verify integrity:

   **For x86_64 (AMD64)**

   ```sh
   wget https://downloads.percona.com/downloads/pmm3/3.11.0/binary/tarball/pmm-client-3.11.0-x86_64.tar.gz.sha256sum
   ```

   **For ARM64 (aarch64)**

   ```sh
   wget https://downloads.percona.com/downloads/pmm3/3.11.0/binary/tarball/pmm-client-3.11.0-aarch64.tar.gz.sha256sum
   ```

1. Verify the download:

   **For x86_64 (AMD64)**

   ```sh
   sha256sum -c pmm-client-3.11.0-x86_64.tar.gz.sha256sum
   ```

   **For ARM64 (aarch64)**

   ```sh
   sha256sum -c pmm-client-3.11.0-aarch64.tar.gz.sha256sum
   ```

1. Unpack the package and move into the directory:

   **For x86_64 (AMD64)**

   ```sh
   tar xfz pmm-client-3.11.0-x86_64.tar.gz && cd pmm-client-3.11.0
   ```

   **For ARM64 (aarch64)**

   ```sh
   tar xfz pmm-client-3.11.0-aarch64.tar.gz && cd pmm-client-3.11.0
   ```

1. Set the installation directory:

   ```sh
   export PMM_DIR=YOURPATH
   ```

   Replace YOURPATH with a path where you have required access.

1. Run the installer:

   ```sh
   ./install_tarball
   ```

1. Update your PATH:

   ```sh
   PATH=$PATH:$PMM_DIR/bin
   ```

1. Set up the agent:

   ```sh
   pmm-agent setup --config-file=${PMM_DIR}/config/pmm-agent.yaml --server-address=192.168.1.123 --server-insecure-tls --server-username=admin --server-password=admin --paths-tempdir=${PMM_DIR}/tmp --paths-base=${PMM_DIR}
   ```

1. Run the agent:

   ```sh
   pmm-agent --config-file=${PMM_DIR}/config/pmm-agent.yaml
   ```

### Register the node

After installing PMM Client, register your node with PMM Server to begin monitoring. This enables PMM Server to collect metrics and provide monitoring dashboards for your database infrastructure.

Registration requires authentication to verify that your PMM Client has permission to connect and send data to the PMM Server. PMM supports two authentication methods for registering the node: secure service account tokens and standard username/password credentials.

**Using Service accounts (Recommended)**

[Service accounts](https://docs.percona.com/percona-monitoring-and-management/3/api/authentication.md) provide secure, token-based authentication for registering nodes with PMM Server. Unlike standard user credentials, service account tokens can be easily rotated, revoked, or scoped to specific permissions without affecting user access to PMM.

To register with service accounts, create a service account then generate an authentication token that you can use to register the PMM Client:

1. Log into PMM web interface.

1. Navigate to **Users and access > Service accounts**.

1. Click **Add service account**.

1. Enter a descriptive name (e.g.: `pmm-client-prod-db01`). Keep in mind that PMM automatically shortens names exceeding 200 characters using a `{prefix}_{hash}` pattern.

1. Select the **Admin** role from the drop-down. For detailed information about what each role can do, see [Role types in PMM](https://docs.percona.com/percona-monitoring-and-management/3/admin/roles/index.md).

1. Click **Create > Add service account token**.

1. (Optional) Name your token or leave blank for auto-generated name.

1. (Optional) Set expiration date for enhanced security. Expired tokens require manual rotation. Permanent tokens remain valid until revoked.

1. Click **Generate Token**.

1. **Save your token immediately**. It starts with `glsa_` and won’t be shown again!

1. Register using the token:

   ```bash
   pmm-admin config --server-insecure-tls \
       --server-url=https://service_token:YOUR_GLSA_TOKEN@YOUR_PMM_SERVER:443 \
       [NODE_ADDRESS] [NODE_TYPE] [NODE_NAME]
   ```

   **Parameters explained:**

   - `--server-insecure-tls` - Skip certificate validation (remove for production with valid certificates)
   - `YOUR_PMM_SERVER` - Your PMM Server’s IP address or hostname
   - `service_token` - Use this exact string as the username (not a placeholder!)
   - `YOUR_GLSA_TOKEN` - The token you copied (starts with `glsa_`)
   - `[NODE_ADDRESS]` - (Optional) IP address of the node being registered
   - `[NODE_TYPE]` - (Optional) Node type: `generic`, `container`, etc.
   - `[NODE_NAME]` - (Optional) Descriptive name for the node. Full example with node details

   ```bash
   pmm-admin config --server-insecure-tls \
       --server-url=https://service_token:glsa_aBc123XyZ456...@192.168.33.14:443 \
       192.168.33.23 generic prod-db01
   ```

   This registers node `192.168.33.23` with type `generic` and name `prod-db01`.

**Standard authentication (Not recommended)**

This method exposes credentials in command history, process lists, and logs. Use only for testing or migration scenarios.

```bash
pmm-admin config --server-insecure-tls \
--server-url=https://admin:admin@YOUR_PMM_SERVER:443
```

**Parameters explained:**

- `YOUR_PMM_SERVER`- Your PMM Server’s IP address or hostname
- `443` - Default HTTPS port
- `admin`/`admin` - Default PMM username and password (change this immediately after first login)

Registration with node details

Register a node with IP address `192.168.33.23`, type `generic`, and name `mynode`:

```bash
pmm-admin config --server-insecure-tls \
--server-url=https://admin:admin@192.168.33.14:443 \
192.168.33.23 generic mynode
```

To migrate to [service accounts](https://docs.percona.com/percona-monitoring-and-management/3/api/authentication.md):

1. Create service accounts while still using standard authentication.
1. Test service account tokens on non-critical nodes.
1. Gradually migrate all nodes to token authentication.
1. Change the admin password from default.
1. Consider restricting or disabling direct admin account usage for node registration.

HTTPS requirement

PMM requires HTTPS connections (port `443` by default). HTTP URLs automatically redirect to HTTPS. For connection errors, verify:

- Port `443` is accessible
- Firewall rules allow HTTPS traffic
- TLS certificates are valid (or use `--server-insecure-tls`)

## Verify the connection

Check that PMM Client is properly connected and registered:

```sh
pmm-admin status
```

## Related topics

- [Prerequisites for PMM Client](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/prerequisites.md)
- [Connect databases for monitoring](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/index.md)
- [Uninstall PMM Client](https://docs.percona.com/percona-monitoring-and-management/3/uninstall-pmm/unregister_client.md)
- [Docker installation option](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/docker.md)
- [Package manager installation](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/package_manager.md)

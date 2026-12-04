> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Install PMM Server in isolated environments

To deploy [PMM Server](https://hub.docker.com/r/percona/pmm-server) in air-gapped or isolated environments with no direct internet connectivity, download the Docker image on a separate (internet-connected) host and securely copy it:

1. On an internet-connected host, download the [Docker](https://docs.docker.com/get-docker/) image and its checksum file:

   ```sh
   wget https://downloads.percona.com/downloads/pmm3/3.11.0/docker/pmm-server-3.11.0.docker
   wget https://downloads.percona.com/downloads/pmm3/3.11.0/docker/pmm-server-3.11.0.sha256sum
   ```

1. Transfer both files to the target host where you’ll run PMM Server using a secure method (such as `scp`, physical media, or your organization’s approved file transfer mechanism).

1. On the target host, open a terminal and navigate to where you placed the downloaded files.

1. Verify the Docker image file integrity (recommended):

   ```sh
   shasum -ca 256 pmm-server-3.11.0.sha256sum
   ```

1. Load the Docker image:

   ```sh
   docker load -i pmm-server-3.11.0.docker
   ```

1. [Run the PMM Server container](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/easy-install.md) as if your image is already pulled using your desired method for a storage volume. Skip any `docker pull` commands as the image has been pre-staged and available locally.

## Related resources

- [Docker installation guide](https://docs.docker.com/get-docker/)
- [Docker Compose installation](https://docs.docker.com/compose/)
- [PMM Server Docker tags](https://hub.docker.com/r/percona/pmm-server/tags)
- [PMM Client Docker setup](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/docker.md)
- [Setting up trusted certificates](https://docs.percona.com/percona-monitoring-and-management/3/admin/security/ssl_encryption.md)
- [Easy installation script](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/easy-install.md)

> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Run Docker with the host directory

Not recommended for production environments

Using a host directory for PMM data persistence is not recommended for production environments. This approach may lead to permission issues, inconsistent backup behavior, and potential data corruption during upgrades.

For production deployments, we strongly recommend using [Docker volumes](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/run_with_vol.md) instead, which provide better isolation, portability, and compatibility with Docker’s ecosystem.

## When to use host directories

Host directory mounting can be useful in specific scenarios:

- development and testing environments
- when you need direct filesystem access to PMM data
- integration with existing host-based backup solutions
- migration from other deployment methods

## Installation steps

To deploy PMM Server using a host directory:

1. Pull the latest PMM Server image:

   ```sh
   docker pull percona/pmm-server:3
   ```

1. Create and identify a directory on the host where to store PMM data. For example, `/home/user/srv`.

1. Run PMM Server with the host directory mounted:

   ```sh
   docker run --detach --restart always \
   --publish 443:8443 \
   --volume /home/user/srv:/srv \
   --network=pmm-network \
   --name pmm-server \
   percona/pmm-server:3
   ```

1. Set a secure password for the default `admin` user, replacing `your_secure_password` with a unique password that meets the [password requirements](https://docs.percona.com/percona-monitoring-and-management/3/admin/manage-users/add_users.md#password-requirements):

   ```sh
   docker exec -t pmm-server change-admin-password 'your_secure_password'
   ```

   Keep the single quotes so that your shell doesn’t interpret the symbols in the password. If the password contains a single quote, write it as `'\''`.

1. Access the PMM web interface at `https://localhost:443` in a web browser. If you’re connecting from a different machine, replace `localhost` with your server’s IP address or hostname.

## Migrate from data container to host directory

To migrate data from a Docker volume to a host directory:

```sh
docker cp <container-id>:/srv /target/host/directory
```

## Migrate from host directory to Docker volume

To migrate from a host directory to a Docker volume (recommended for production):

1. Create a new Docker volume:

   ```sh
   docker volume create pmm-data
   ```

1. Copy data from host directory to the volume:

   ```sh
   docker run --rm -v /path/on/host:/source -v pmm-data:/target alpine cp -a /source/. /target/
   ```

1. Update your container to use the volume instead of the host directory.

## Next steps

- [Install PMM Client](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/index.md) to start monitoring your database instances
- [Consider migrating to Docker volumes](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/run_with_vol.md) for production environments
- [Learn how to back up your PMM Server](https://docs.percona.com/percona-monitoring-and-management/3/backup/index.md)

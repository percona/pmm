> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Remove PMM Server Podman container

Remove the PMM Server Podman container, images, and data when you no longer need this installation or want to perform a complete reinstallation.

Data loss warning

These steps delete the PMM Server Docker image and the associated PMM metrics data.

To completely remove your container and data:

1. Stop the PMM Server service:

   ```sh
   systemctl --user stop pmm-server

   # Wait for container to stop completely
   podman wait --condition=stopped pmm-server || true
   sleep 10
   ```

1. Remove the PMM data volume:

   ```sh
   podman volume rm --force pmm-server
   ```

1. Remove the PMM Server images:

   ```sh
   podman rmi $(podman images | grep "pmm-server" | awk {'print $3'})
   ```

1. Disable the systemd service:

   ```sh
   systemctl --user disable pmm-server
   ```

1. Optionally, remove service files:

   ```sh
   rm -f %h/.config/systemd/user/pmm-server.service
   rm -f %h/.config/systemd/user/pmm-server.env
   ```

1. If you no longer need it, remove the PMM network:

   ```sh
   podman network rm pmm_default
   ```

## Related topics

- [Install PMM Server with Podman](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/podman/index.md)
- [Back up PMM Server Podman container](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/podman/backup_container_podman.md)
- [Restore PMM Server Podman container](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/podman/restore_container_podman.md)
- [Install PMM Client](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/index.md)
- [Uninstall PMM Client](https://docs.percona.com/percona-monitoring-and-management/3/uninstall-pmm/index.md)

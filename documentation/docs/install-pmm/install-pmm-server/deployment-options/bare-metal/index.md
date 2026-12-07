# Install PMM Server on a Linux host

Install PMM Server directly on a bare-metal server, a virtual machine, or a cloud instance that can't run containers. The installer is a single self-extracting script. It contains PMM Server and all its components, so it doesn't download anything while it runs.

## Prerequisites

Before you start, make sure that:

- The host runs Linux with systemd on x86_64 or arm64. The installer supports RHEL 9 compatible distributions (Red Hat Enterprise Linux, Rocky Linux, AlmaLinux, Oracle Linux 9 and later) and Debian 12 or Ubuntu 22.04 and later.
- The host meets the [hardware and system requirements](../../../plan-pmm-installation/hardware_and_system.md): 4 CPU cores with SSE4.2 support on x86_64, 8 GB of RAM, and 100 GB of storage.
- You have `sudo` or root access.
- The host can reach the package repositories of its distribution. The installer uses them to install a few small system packages, such as OpenSSL and Python 3.
- Users and PMM Clients can reach the server on port 443 or 8443. See [network and firewall requirements](../../../plan-pmm-installation/network_and_firewall.md).

## Install PMM Server

To install PMM Server:
{.power-number}

1. Download the installer for your architecture and make it executable:

    ```bash
    chmod +x pmm-server-installer-<version>-<arch>.sh
    ```

2. Optional: check that the host meets the requirements without changing anything:

    ```bash
    ./pmm-server-installer-<version>-<arch>.sh check
    ```

3. Run the installer as root. To set the password of the `admin` user, pass it in the `PMM_ADMIN_PASSWORD` variable:

    ```bash
    sudo PMM_ADMIN_PASSWORD='<your-password>' ./pmm-server-installer-<version>-<arch>.sh
    ```

4. Wait for the message that PMM Server is up and running. The first start initializes the databases and can take a few minutes.
5. Open `https://<server-address>` in a browser. The server uses a self-signed certificate until you [replace it](../../../../admin/security/ssl_encryption.md). If you didn't set a password, log in as `admin` with the password `admin` and change it.

The installer verifies the requirements, installs the host packages it needs, creates the `pmm` system user, unpacks the components, and starts PMM Server as the `pmm-server` systemd service. It opens the HTTPS port if `firewalld` or `ufw` is active.

## Installer options

Pass these options after the command:

| Option | Description |
|--------|-------------|
| `--https-port <port>` | Port for HTTPS access. The default is `443`. Use `8443` if your environment restricts ports below 1024. |
| `--force` | Continue when the system requirements aren't met. |
| `--skip-deps` | Don't install host packages. You must install them yourself. |
| `--skip-firewall` | Don't open the HTTPS port in `firewalld` or `ufw`. |
| `--no-start` | Install the service without starting it. |

## Manage the service

Manage PMM Server with `systemctl`, and read its logs with `journalctl`:

```bash
sudo systemctl status pmm-server
sudo journalctl -u pmm-server
```

PMM Server keeps its data and logs in `/srv`. Set [environment variables](../docker/env_var.md) in `/etc/pmm-server/pmm-server.env`, then run `sudo systemctl restart pmm-server`.

## Upgrade PMM Server

To upgrade, run the installer of the newer version on the same host. It stops the service, replaces the components, keeps `/srv` and `/etc/pmm-server/pmm-server.env`, and starts the service again. In-place updates from the PMM user interface are disabled for this installation.

## Uninstall PMM Server

To remove PMM Server but keep its data in `/srv`:

```bash
sudo ./pmm-server-installer-<version>-<arch>.sh uninstall
```

To delete the data and the `pmm` user as well, add `--purge --yes`. This can't be undone.

## Next steps

- [Install PMM Client](../../../install-pmm-client/index.md) on the hosts you want to monitor

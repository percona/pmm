# Upgrade PMM Client

There are two primary methods to update PMM Clients, depending on your initial installation method:
{.power-number}

1. Using your operating system's package manager
2. Updating from a tarball

### 1. Package Manager method

The package manager method is generally more convenient and efficient. Percona provides the [percona-release](https://docs.percona.com/percona-software-repositories/installing.html) package, which helps you install Percona software, including PMM Client. PMM Client is available from the `pmm-client` repository.

To deploy a new version of the Client via package manager, simply replace the currently installed package with the latest version of the PMM Client or with a specific version.

!!! caution "The service no longer runs as root"
    PMM Client versions earlier than 3.12.0 ran the `pmm-agent` service as `root`. After you upgrade to 3.12.0 or later, the service runs as the `pmm-agent` user, and features that depended on `root` stop until you give the service access. Before you upgrade, see [PMM Client service user and permissions](../install-pmm/install-pmm-client/service-permissions.md).

#### Install the latest PMM Client version

Run the commands below to install the latest PMM Client version via package manager and keep your existing Client configuration during the update process.

For example, to install the latest version of the PMM Client on Red Hat or its derivatives:

=== "Debian-based"

    ```sh
    percona-release enable pmm3-client
    apt update
    apt install pmm-client
    ```
=== "Red Hat-based"

    ```sh
    percona-release enable pmm3-client
    yum update pmm-client
    ```

#### Deploy a specific version

To deploy a specific version of the PMM Client via package manager, check the available versions and then provide the full name of the package. For example:

=== "Red Hat-based"
    ```sh
    yum --showduplicates search pmm-client
    pmm-client-3.0.0-6.el9.x86_64 : Percona Monitoring and Management Client (pmm-agent)
    pmm-client-3.0.1-6.el9.x86_64 : Percona Monitoring and Management Client (pmm-agent)
    yum update pmm-client-3.0.1-6.el9.x86_64
    ```

=== "Debian-based"
    ```sh
    apt-cache madison pmm-client
    pmm-client | 3.1.0-6.jammy | http://repo.percona.com/pmm-client/apt jammy/main amd64 Packages
    pmm-client | 3.0.0-6.jammy | http://repo.percona.com/pmm-client/apt jammy/main amd64 Packages
    apt install pmm-client=3.0.1-6.jammy
    ```

### 2. Tarball method

If you initially installed the PMM Client from a tarball, you can update it by replacing the currently installed package with the latest version:
{.power-number}

 1. [Download](https://www.percona.com/downloads) `tar.gz` with `pmm-client`.
 2. Extract the tarball.
 3. Run `./install_tarball` script with the `-u` flag, as the same user as for the installation. If you set `PMM_DIR`, `PMM_USER` or `PMM_GROUP` when you installed PMM Client, set the same values again.

!!! caution alert alert-warning "Important"
    The configuration file will be overwritten if you do not provide the `-u` flag while the `pmm-agent` is updated.

The update does not change the user that runs `pmm-agent`: it runs as the user who starts it, as before.

#### Switch an installation that ran as root to the pmm-agent user

On an installation that ran as `root`, the configuration file and the temporary directory belong to `root`, and the update keeps them. When another user starts `pmm-agent`, it fails with `Failed to load configuration ... permission denied`.

To switch such an installation to the `pmm-agent` user:
{.power-number}

1. Stop `pmm-agent`.

2. Create the user:

    ```sh
    sudo useradd --system --no-create-home --shell /sbin/nologin --user-group pmm-agent
    ```

3. Run the update. If you installed PMM Client in a directory other than `/usr/local/percona/pmm`, add `PMM_DIR` with that directory, and use the directory in the next steps as well:

    ```sh
    sudo ./install_tarball -u
    ```

4. Give the `pmm-agent` user the directories that `pmm-agent` writes to. The PMM Client binaries stay owned by `root`:

    ```sh
    sudo install -d -o pmm-agent -g pmm-agent -m 0700 /usr/local/percona/pmm/tmp /usr/local/percona/pmm/data
    sudo chown -R pmm-agent:pmm-agent /usr/local/percona/pmm/config /usr/local/percona/pmm/tmp /usr/local/percona/pmm/data
    ```

    If `paths.tempdir` in `pmm-agent.yaml` sets a temporary directory other than the default `tmp`, make the `pmm-agent` user the owner of that directory as well. Otherwise, the exporters don't start. Replace `<tempdir>` with the path of the directory:

    ```sh
    sudo chown -R pmm-agent:pmm-agent <tempdir>
    ```

5. Run the agent as the `pmm-agent` user:

    ```sh
    sudo -u pmm-agent /usr/local/percona/pmm/bin/pmm-agent --config-file=/usr/local/percona/pmm/config/pmm-agent.yaml
    ```

    If a systemd unit of your own starts the agent, set `User=pmm-agent` and `Group=pmm-agent` in the unit instead, then reload systemd and start the service. Otherwise, the unit starts the agent as `root` again.

After the switch, features that depended on `root` stop until you give the `pmm-agent` user access. For the list, see [PMM Client service user and permissions](../install-pmm/install-pmm-client/service-permissions.md#features-that-need-more-access).

!!! caution "If you use the unit file from the tarball"
    The tarball includes `config/pmm-agent.service`, the systemd unit file of the RPM and DEB packages. Starting with PMM 3.12.0, this file runs `pmm-agent` as the `pmm-agent` user. If you copy the new file to your system, the service does not start until that user exists and can write to the `config`, `tmp` and `data` directories. Either switch the installation to the `pmm-agent` user first, or keep your current unit file.

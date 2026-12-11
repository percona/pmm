# Install and monitor MongoDB clusters

!!! warning "Developer Preview"
    Operations for MongoDB is a Developer Preview feature. Use it for testing and feedback only, not in production.

Use Operations for MongoDB to check the health of every MongoDB cluster that PMM monitors, and to install Percona Server for MongoDB replica sets on empty nodes without SSH access. Before you start, [review the limitations](#check-what-isnt-supported-yet) that apply in this Developer Preview release.

## Check your role

Monitoring and installing need different roles. Any signed-in PMM user can monitor clusters in **MongoDB > Operations**: check fleet health, open every page except the install form, and click **Refresh** on **Fleet**. To scan nodes and install replica sets, check that you have the [Admin role](../admin/roles/index.md). Only Admins can:

- scan nodes
- start or abort installs
- remove node entries
- change settings

For other users, these controls are disabled or hidden.

## Prepare PMM Server

Operations for MongoDB runs on [PMM Extensions](../apps/deploy-pmm-extensions.md). It isn't supported on AMI, PMM HA, or deployments with an external PostgreSQL database.

Before you enable Operations for MongoDB, prepare PMM Server:
{.power-number}

1. [Deploy PMM Extensions with Docker](../apps/deploy-pmm-extensions.md). This setup already sets `PMM_ENABLE_EXTENSIONS=1`, `PMM_ENABLE_NOMAD=1`, and `PMM_PUBLIC_ADDRESS`. PMM Server connects to PMM Extensions automatically.
2. Publish port `4647` on the `pmm-server` container (`-p 4647:4647`). PMM Client nodes connect to this port to receive scan and install jobs. Without it, remote nodes can't receive jobs.

### Enable Operations for MongoDB

Until you enable Operations for MongoDB, **MongoDB > Operations** doesn't appear in the side menu and PMM doesn't scan your nodes. You can enable it via PMM settings or an environment variable:

=== "via PMM settings"

    Use this method to enable Operations for MongoDB on a running PMM Server, without a restart:
    {.power-number}

    1. Go to **Configuration > Settings > Advanced Settings**.
    2. Turn on **Operations for MongoDB**.
    3. Click **Apply changes**.

    If PMM can't use PMM Extensions, the setting stays off and the error message says why, for example that PMM Extensions is unreachable. Fix the cause and try again.

=== "via environment variable"

    Use this method to keep Operations for MongoDB on every time PMM Server starts, for example from a Docker Compose file or a startup script.

    Start PMM Server with `PMM_ENABLE_OM=1`. While this variable is set, you can't change the setting in the UI. The **Operations for MongoDB** toggle stays visible, but **Apply changes** returns an error.

After you enable it, **MongoDB > Operations** appears in the side menu with a **Preview** label. It includes these pages:

- **Fleet**: check the health of every MongoDB cluster that PMM monitors.
- **Nodes**: see every node PMM knows about and whether it's ready to be scanned or have Percona Server for MongoDB installed.
- **Automations**: review the history of installs and scans.
- **Settings**: control how PMM scans your nodes and what it collects.

## Prepare your nodes

Before you scan or install on a node, make sure it meets the requirements and, if you want scans to connect to MongoDB, that you've provided credentials.

### Node requirements

PMM checks these requirements during scans and reports the results so you can fix issues before you install. **Reported only** means the scan checks and reports the requirement but doesn't block on it. The install enforces it and fails if it isn't met.

??? info "What each node needs for scans and installs"

    | Requirement | Scans | Installs |
    |---|---|---|
    | PMM Client 3.2.0 or later, installed from the DEB or RPM package | Required | Required |
    | `pmm-agent` running as root, which is the default for the package's systemd service | Required | Required |
    | Writable cgroups | Required | Required |
    | The `iproute` package | Required | Required |
    | Outbound TCP access to PMM Server on port `4647` | Required | Required |
    | `python3` with the `venv` module: `python3-venv` on Ubuntu, included on Rocky Linux | Required | Required |
    | Access to PyPI or a configured pip mirror, because scans install `pymongo` | Required | Required |
    | HTTPS access to `repo.percona.com` and OS package mirrors | Reported only | Required |
    | HTTPS access to the `/extensions` URL on PMM Server | Not needed | Required |

### Provide MongoDB credentials for scans

Scans log in to MongoDB on each node to read the replica set state. They don't use the monitoring credentials that PMM already holds, so provide credentials even for instances that PMM monitors.

To provide credentials:
{.power-number}

1. Choose a MongoDB user with the `clusterMonitor` role. You can reuse the PMM monitoring user, which already has this role.
2. On every node that runs MongoDB, create the `.mongodb_uri` file in root's home directory (`/root/.mongodb_uri`), because pmm-agent runs as root. Give the file one line:

    ```
    mongodb://<user>:<password>@<host>:<port>
    ```

    Scans read only the user and password from this line and log in to the `admin` database. Nodes without MongoDB don't need this file.

3. Make the file readable only by root, because it contains a password:

    ```sh
    chown root:root /root/.mongodb_uri
    chmod 600 /root/.mongodb_uri
    ```

4. To check the credentials, click **Scan** in the node's row on the **Nodes** page.
5. Go to **MongoDB > Operations > Automations**, select the **Scans** tab, and expand the latest scan:

    - If the scan shows **Partial** and the service shows **(no answer)** in red, MongoDB may have rejected the password. To see the error, hover over the service.
    - If the scan shows the running version but no replica set state, and no error, check that the file exists.

#### Scan without credentials

To skip MongoDB login entirely, go to **MongoDB > Operations > Settings > General**, turn off **Connect to MongoDB**, and click **Save**. The change applies to the next scan, without a restart. A scan that starts within about 30 seconds of saving can still use the previous setting.

With **Connect to MongoDB** off, scans collect only process and OS details and the installed MongoDB version, without connecting to `mongod`. No credentials needed, but scans won't report replica set state or running version.

## Scan nodes

A scan checks what runs on a node and whether you can install MongoDB on it. Until PMM scans a node, the node shows no data.

With automatic scans on, PMM scans every node every 10 minutes by default. PMM also scans every node after each restart and when Operations for MongoDB is turned on.

### Run a scan now

To scan right away, for example after you add a node, go to **MongoDB > Operations > Nodes** and do one of the following:

- To scan every node, click **Scan all**.
- To scan some nodes, select them and click **Scan selected**.
- To scan one node, click **Scan** in its row.

While a scan runs, **Scan all** is unavailable. Starting with PMM 3.12.0, **Scan** is unavailable only in the rows of the nodes that the scan covers. **Scan selected** is unavailable only when you select one of those nodes.

### Change the scan schedule

By default, PMM scans every node every 10 minutes. Each scan sends a job to every node. To scan more or less often:
{.power-number}

1. Go to **MongoDB > Operations > Settings** and select the **General** tab.
2. In **Scan every** and **Period**, set the time between scans.
3. Click **Save**. The change takes effect without a restart.

### Stop automatic scans

If you want PMM to scan only when you ask, turn off automatic scans:
{.power-number}

1. Go to **MongoDB > Operations > Settings** and select the **General** tab.
2. Turn off **Automatic node scans**.
3. Click **Save**.

PMM then no longer scans on a schedule, when it restarts, or when Operations for MongoDB is turned on. **Scan** and **Scan all** on the **Nodes** page keep working. When you turn **Automatic node scans** back on, PMM scans at the interval set in **Scan every** and **Period**.

## Install a replica set

PMM installs single-member and three-member replica sets. You can select a node for an install once it has at least one completed scan.

### Prerequisites

Before you install, check your nodes and reduce the security exposure, so that the install doesn't fail halfway or leave MongoDB open to your network.

#### Check your nodes

PMM checks some requirements only when the install starts, and some not at all. To avoid a failed install, check each node before you start:
{.power-number}

1. Go to **MongoDB > Operations > Nodes** and check the **Automation** column of each node you plan to use. PMM blocks a node, and shows the reason there, when the node:

    - runs an OS release that PMM doesn't [support for MongoDB](#supported-os-releases), such as Ubuntu 20.04
    - already has `mongod` installed or running, or a MongoDB service registered in PMM
    - runs PMM Server
    - fails its scans, and PMM shows the scan error and how long the scans have been failing
    - can't reach Percona's repository at `repo.percona.com`, directly or through a proxy, according to its last scan
    - has no package manager, `apt-get` on Ubuntu or `dnf` on Rocky Linux, according to its last scan

    If the **Nodes** page shows **Unregistered mongod**, the node runs a mongod that isn't in PMM, most often an arbiter. [Add it to PMM](../install-pmm/install-pmm-client/connect-database/mongodb.md#step-3-add-mongodb-service-to-pmm), an arbiter without a username and password and any other mongod with the credentials it needs. You still can't install on that node.

2. Log in to each node and check what the **Nodes** page doesn't show. If one of these isn't true, the install fails at its pre-check, before anything on the nodes changes:

    - `/etc/mongod.conf` doesn't exist.
    - The data directory, `/var/lib/mongo` by default, is missing or empty, with at least 5 GiB free. For the default data directory, the install form already blocks a node whose last scan found less than 5 GiB free.
    - Nothing else listens on the MongoDB port, `27017` by default.
    - Each member resolves the PMM node names of all members, including its own, through DNS or `/etc/hosts`. Members address each other by these names.
    - On Ubuntu, `curl` is installed. PMM downloads the Percona repository package with it.

3. Check that each member can reach the other members on the MongoDB port. PMM can't check this before the install, because it can only test it once `mongod` is running. If a member can't reach the others, the install fails when PMM forms the replica set, and PMM rolls it back.

#### Supported OS releases

PMM installs each MongoDB version only onto the OS releases that Percona's [release lifecycle for MongoDB](https://www.percona.com/release-lifecycle-percona-software-for-mongodb/) supports. Ubuntu matches on the exact release, and Rocky Linux on the major version, so Rocky Linux 9.4 counts as 9. PMM matches on `ID` and `VERSION_ID` in `/etc/os-release`. RHEL, AlmaLinux, Oracle Linux, and Debian aren't supported.

All nodes in one install must run the same OS, because PMM doesn't start an install whose nodes run different operating systems. The install form offers only the MongoDB versions that every selected node supports:

| OS release | MongoDB 7.0 | MongoDB 8.0 |
|------------|-------------|-------------|
| Ubuntu 22.04, 24.04 | Supported | Supported |
| Rocky Linux 8, 9 | Supported | Supported |
| Rocky Linux 10 | Not supported | Supported |

#### Reduce security exposure

During the install, `mongod` runs without authentication until the final step, when PMM turns authentication on for each node. Until then, any host that can reach the MongoDB port on a node can connect without credentials, and any user it creates keeps working after authentication is on.

To reduce this risk:

- Make sure the nodes aren't reachable from untrusted networks before you start the install.
- Keep the default **Listen on** setting. By default, each member listens only on its own address and on `127.0.0.1`. Listen on all interfaces only if you need it.
- Don't turn off Operations for MongoDB or restart PMM Server while an install is running. If the install stops, `mongod` stays without authentication until the install resumes.

### Run the install

Once your nodes pass the checks and you've reduced the security exposure, you're ready to install. To install a MongoDB replica set:
{.power-number}

1. Go to **MongoDB > Operations > Nodes**. To show only the nodes that you can install onto, select the **Ready to install** filter. The **Install MongoDB** button on the **Automations** page opens the same view.

2. Select one node for a single-member replica set, or three nodes for a three-member replica set, and click **Install MongoDB**. To install on a single node, you can also click **Install MongoDB** in its row.

3. Fill in the form:

    - **MongoDB version**: 7.0 (default) or 8.0, installed as Percona Server for MongoDB. If a selected node runs Rocky Linux 10, the form offers only 8.0.
    - **Replica set name**: the name must not be in use in the same environment and cluster: by a replica set that PMM monitors, by an install that's running, or by a successful install whose members PMM hasn't registered yet, for up to 5 minutes after PMM starts adding them. If you leave **Cluster** empty, PMM uses the replica set name as the cluster.
    - **Data path** (default `/var/lib/mongo`), **Log path** (default `/var/log/mongodb/mongod.log`), and **Port** (default `27017`).
    - **Listen on**: by default, each member listens on its own address. PMM always adds `127.0.0.1`.
    - Optional, for three-node installs only: per-member **priority**, **votes**, **hidden**, and **delay** settings for replica set elections.
    - Optional: **environment** and **cluster** labels for PMM.
    - **Administrator user**: the default name is `admin`, with the `root` role. Enter a password of at least 8 characters, or use the generated one.

4. Review the settings and start the install.

    !!! warning "Save the generated password"
        PMM shows a generated password only once and deletes its copy after it creates the user. Save the password before you close the confirmation screen.

5. Track progress in **MongoDB > Operations > Automations**. On the **Installs** tab, expand your install to see the status of each node. The newest installs are at the top. When all nodes finish, PMM forms the replica set, creates the users, and turns on authentication.

PMM installs on all nodes in parallel, so the install takes a few minutes in total, mostly for downloading packages. When it finishes, the replica set appears on the **Fleet** page and PMM starts monitoring it.

## View fleet health

Check fleet health as part of your regular operational checks, or when a cluster isn't behaving as expected. It helps you spot replication lag early and confirm that your clusters run the versions you expect.

To view fleet health:
{.power-number}

1. Go to **MongoDB > Operations > Fleet**.
2. On the **Clusters** tab, check the summary at the top: how many environments, clusters, and services PMM monitors, and how many services are up or down.
3. To narrow the list, type part of a cluster name in **Search clusters**, or select values in the **Health**, **Type**, and **Environment** filters. A cluster must match the search and every filter that you set. Within one filter, any selected value matches. The filters are saved in the page URL, so you can share the filtered view. To reset, click **Clear filters**.
4. By default, clusters are grouped by environment. If you change **Group by**, the table keeps your choice for the browser session. For each cluster, check the following columns:

    - **Health**: the overall state of the cluster, for example **Healthy**.
    - **Members**: how many members are up, out of all the members in the cluster.
    - **Max repl. lag**: the highest replication lag across secondaries.
    - **Min oplog window**: the smallest oplog window across members.

    To add columns that are hidden by default, such as **Services**, **Process**, **Type**, **Versions**, **Last seen**, **Max CPU**, and **Min conn. free**, click **Show/Hide columns** in the table toolbar. **Process** shows the member types in the cluster, for example routers, shards and arbiters. In the **Versions** column, **Mixed** means that a replica set runs more than one version among the members that hold data. **N versions** means that the cluster's members, routers and arbiters included, run N different versions. To see the versions, hover over the cell.

5. Expand a cluster's row to find the member that causes poor health or high replication lag.
6. Select the **Services** tab to check whether a specific service is up or down. The **Repl. lag** column shows how far each secondary is behind the primary. For a primary, the cell shows a dash, because a primary doesn't replicate from another member.

The page shows when its data was last refreshed and when the nodes were last scanned. To load the latest data, click **Refresh**.

## Troubleshoot

Find the symptom that you see, and follow its steps.

### Pages don't load

If **Nodes**, **Automations** or **Settings** doesn't load and shows **PMM Extensions did not accept the PMM session**, check the `pmm-extensions` container.

PMM signs you in to PMM Extensions with your PMM session, and PMM Extensions accepts it only while `EXTENSIONS__AMBIENT_SESSION_SSO_ENABLED` is on, which is the default.

If the container sets it to `false`, remove the variable and recreate the container.

### A node shows no data or Needs attention

If a node shows no data, or **Needs attention** in the **Automation** column on **MongoDB > Operations > Nodes**:
{.power-number}

1. Read the reason under the node's status, and fix it on the node.
2. If the reason isn't clear, open **MongoDB > Operations > Automations**, select the **Scans** tab, and check the scan errors for the node.
3. If a scan shows **Partial**, MongoDB may be rejecting the scan credentials. Check [the node's service](#a-service-is-failing).

### A service is failing

If a service shows **Down** or no data on **MongoDB > Operations > Fleet**:
{.power-number}

1. Select the **Services** tab and find the service.
2. Read the reason in the **Collected** column, for example **Database unreachable** or **Database authentication failed**.
3. Click the service's status to see the full error and what to do about it.

A service marked **not running** had no `mongod` or `mongos` running when PMM last scanned its node.

### An install fails or has to stop

To see what happened to an install, go to **MongoDB > Operations > Automations**, select the **Installs** tab, and expand the install to see the status of each node.

#### The install failed

Starting with PMM 3.12.0, you can find out why an install failed on the **Installs** tab: hover over its status, or expand it to see the reason under the summary. To see each failed step's reason, the end of its output and its task history ID, click **Show failure details**.

When a step fails, PMM tries it once more. If it fails again, PMM rolls back the install on all nodes and removes the packages, configuration, and data it added. Failed pre-checks aren't retried.

Starting with PMM 3.12.0, if a rollback step also fails twice, PMM stops the rollback and marks the install **Failed**. The install's error names the node and the step that failed. Clean up that node by hand before you install on it again.

#### You need to stop an install

Expand the running install and abort it. PMM rolls back the install the same way as after a failure. Starting with PMM 3.12.0, you can't abort an install once its rollback starts, so that the rollback isn't stopped halfway.

### A node isn't monitored after an install

After the install succeeds, it shows **Confirming PMM monitoring** while PMM adds the new MongoDB services. Starting with PMM 3.12.0, if PMM can't add a node's service within about 5 minutes, this step fails on that node and shows why. PMM then stops trying, and the install still shows **Succeeded**.

To monitor the node, fix the reason shown, then [add its MongoDB service to PMM](../install-pmm/install-pmm-client/connect-database/mongodb.md) manually. For the step to turn green, name the service `<host>-mongod`, where `<host>` is the node as the install lists it, and use the install's port.

After PMM confirms monitoring, the install stays **Succeeded**, even if you later delete its MongoDB service from PMM.

### Installs are blocked on every node

If a node on the **Nodes** page shows **PMM could not read from PMM Extensions which OS releases Operations installs onto**, PMM can't read the list of supported OS releases, so it blocks installs onto every node. The rest of the reason says why. Make sure that PMM Extensions is running and on the [same version as PMM Server](../apps/deploy-pmm-extensions.md#check-versions-before-deploying), then reload the **Nodes** page.

## Check what isn't supported yet

Operations for MongoDB is a Developer Preview feature: you can try it out, but it isn't complete or supported for production yet. It has the following limitations:

- You can install only replica sets with 1 or 3 members, not sharded clusters or standalone instances, though Fleet still shows any sharded clusters that PMM already monitors.
- No TLS or encryption at rest. Members authenticate to each other with a keyfile. TLS and encryption at rest are planned for a future release.
- Installs on the [supported releases](#supported-os-releases) of Ubuntu and Rocky Linux only, using Percona packages.
- Fleet doesn't show replication lag for a secondary that can't reach the primary, or for a member that PMM doesn't monitor. **Max repl. lag** on the **Clusters** tab also excludes them.

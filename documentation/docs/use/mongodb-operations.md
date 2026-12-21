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

Before you scan or install on a node, make sure that it meets the requirements.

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

### How scans connect to MongoDB

Starting with PMM 3.12.0, scans connect to each `mongod` without credentials, so you don't need a MongoDB user for them. They read the replica set state with `hello` and the running version with `buildInfo`. For earlier versions, see [Scans use a credentials file before PMM 3.12.0](#provide-mongodb-credentials-for-scans).

On MongoDB 8.1 and later, a server that requires a login answers `buildInfo` only after one. Because scans no longer log in, they can't show that server's running version.

To check which services a scan reached, go to **MongoDB > Operations > Automations**, select the **Scans** tab, and expand the latest scan. If the scan shows **Partial** and a service shows **(no answer)** in red, the scan got no answer from that `mongod`. To see why, hover over the service.

#### Scan without connecting to MongoDB

To keep scans from connecting to `mongod`, go to **MongoDB > Operations > Settings > General**, turn off **Connect to MongoDB**, and click **Save**. The change applies to the next scan, without a restart. A scan that starts within about 30 seconds of saving can still use the previous setting.

With **Connect to MongoDB** off, scans collect only process and OS details and the installed MongoDB version. Scans don't report the replica set state or the running version.

## Scan nodes

A scan checks what runs on a node and whether you can install MongoDB on it. Until PMM scans a node, the node shows no data.

With automatic scans on, PMM scans every node every 10 minutes by default. PMM also scans every node after each restart and when Operations for MongoDB is turned on.

### Run a scan now

To scan right away, for example after you add a node, go to **MongoDB > Operations > Nodes** and do one of the following:

- To scan every node, click **Scan all**.
- To scan one node, click **Scan** in its row.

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

    If the **Nodes** page shows **Unregistered mongod**, the node runs a mongod that isn't in PMM, most often an arbiter. [Add it to PMM](../install-pmm/install-pmm-client/connect-database/mongodb.md#step-3-add-mongodb-service-to-pmm), an arbiter without a username and password and any other mongod with the credentials it needs. You still can't install on that node.

2. Log in to each node and check what the **Nodes** page doesn't show. If one of these isn't true, the install fails at its pre-check:

    - `/etc/mongod.conf` doesn't exist.
    - The data directory, `/var/lib/mongo` by default, is missing or empty, with at least 5 GiB free.
    - Nothing else listens on the MongoDB port, `27017` by default.

3. Check that the members can reach each other. PMM doesn't check this. If they can't, the install fails when PMM forms the replica set, and PMM rolls it back:

    - Each member resolves the PMM node names of all members, including its own, through DNS or `/etc/hosts`. Members address each other by these names.
    - Each member can reach the other members on the MongoDB port.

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

1. Go to **MongoDB > Operations > Nodes**. To show only nodes without a database, select the **Not monitored** filter.

2. Select one node for a single-member replica set, or three nodes for a three-member replica set, and click **Install MongoDB**. To install on a single node, you can also click **Install MongoDB** in its row.

3. Fill in the form:

    - **MongoDB version**: 7.0 (default) or 8.0, installed as Percona Server for MongoDB. If a selected node runs Rocky Linux 10, the form offers only 8.0.
    - **Replica set name**.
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
2. On the **Clusters** tab, check the **Fleet health** card: how many clusters are healthy, out of all clusters. If any cluster isn't healthy, the card also shows how many are **Critical**, **Unknown** or **Healthy**. A cluster is **Critical** when any of its members is down, and **Unknown** when a member hasn't reported its status. To list only the clusters that are not healthy, click **Show unhealthy clusters**. The page title shows how many clusters and members PMM monitors.

    Beside the **Fleet health** card, the **Alerts** card shows how many alerts are firing on cluster members and on how many clusters. Silenced alerts aren't counted. When none are firing, it shows how many MongoDB alert rules watch your clusters. PMM creates no MongoDB alert rules on its own, so until you [create rules from the MongoDB templates](../alert/alert_rules.md), the card shows **No MongoDB alert rules**.

    The **Events** card shows what happened to your clusters in the last 7 days: MongoDB installs, failed PMM Extensions scans, `mongod` and `mongos` restarts that the scans detected, and members that stopped reporting to PMM and are still down. It also shows how many members fail their own scans now, how many wait for a restart after an upgrade, and the latest event. To see each scan, click **Open scan history**. If PMM Extensions isn't set up, the card shows **Scan history needs PMM Extensions**.
3. To narrow the list, type part of a cluster name in **Filter clusters by name**, or select values in the **Health**, **Type**, **Environment**, and **Version** filters. Each option shows how many clusters it matches with the other filters and the search applied. A cluster must match the search and every filter that you set. Within one filter, any selected value matches. The search and filters are saved in the page URL, so you can share the filtered view. To reset them, click **Clear all**.
4. In **Group by**, select how to group the clusters: **Health status**, **Environment**, **Type**, **Version**, or **None**. If PMM monitors more than one environment, clusters are grouped by environment by default, and otherwise by health status. The table keeps your choice for the browser session. Next to **Group by**, the page shows how many groups and clusters match, and how long ago the data was refreshed.
5. For each cluster, check the following columns:

    - **Members**: the members that are up, out of all members. The count is red while a member is down, and shows **?** for up while no member has reported.
    - **Environment**: the environment that the cluster's services are registered in.
    - **Health**: the overall state of the cluster, and below it the reason, for example which member is down.
    - **Version**: the version that the cluster runs. **Mixed** means that a replica set runs more than one version among the members that hold data. **N versions** means that the cluster's members, routers and arbiters included, run N different versions. To see the versions, hover over the cell.
    - **Last seen**: when PMM last observed the least recently observed member. A clock icon marks a time more than 5 minutes ago.

    To add the **Max repl. lag**, **Oplog window**, **Services**, **Process**, **Max CPU**, and **Min conn. free** columns, click **Show/Hide columns** at the end of the **Group by** row. **Process** shows the member types in the cluster, for example routers, shards and arbiters. The table keeps the columns that you choose in this browser. In **Max repl. lag**, a lag of 30 seconds or more is marked in red, with an icon. In **Oplog window**, a window shorter than 1 hour is marked in red, with an icon.

6. To see a cluster's members, click the cluster's name. The [cluster details](#view-cluster-details) page opens.
7. Select the **Services** tab to check whether a specific service is up or down.

The page shows when its data was last refreshed and when the nodes were last scanned. To load the latest data, click **Refresh**.

## View cluster details

The cluster details page shows the state of one cluster, its members, and what needs your attention, so you can check whether a replica set or a sharded cluster is healthy and why not without switching between dashboards.

To open a cluster's details:
{.power-number}

1. Go to **MongoDB > Operations > Fleet**.
2. On the **Clusters** tab, click the cluster's name. To switch to another cluster, click the cluster name at the end of the breadcrumb at the top of the page and search for it. To go back to the list, click **Fleet** in the breadcrumb.

The header shows the cluster's health, type, replica set name or number of shards, number of members, MongoDB version, feature compatibility version (FCV), environment and region. Next to these, it shows how old the page's data is and when the nodes were last scanned. To open the cluster's dashboard, click **Monitoring dashboard**. To copy the hosts and the replica set name in a MongoDB connection string, click **Copy**. For a sharded cluster, the connection string lists the `mongos` routers. The connection string contains no credentials.

### Check the cluster at a glance

For a replica set or a standalone instance, the **at a glance** section shows the following tiles. **Failover candidate** and **Members up** are shown for replica sets only:

- **Min oplog window**: the shortest oplog window among the members, and which member has it. A window shorter than 1 hour is marked in red.
- **Last successful backup**: the time of the newest completed Percona Backup for MongoDB (PBM) backup, and whether point-in-time recovery (PITR) is on. If PMM finds no completed backup, the tile shows **No PBM backup found**.
- **Lowest free disk**: the least free space on any member's data directory, and in how many days it fills up if it keeps shrinking at the rate of the last 6 hours.
- **Write latency (avg)**: the average write latency of the slowest member over the last 5 minutes, next to its 7-day average. If no member wrote in that time, the tile shows **No writes**.
- **Failover candidate**: the healthy secondary that is least behind the primary, and the next one.
- **Members up**: how many members are up, the majority that an election needs, and how many failures the replica set tolerates.

For a sharded cluster, the section shows **Lowest oplog headroom**, **Last successful backup** with the backup type, and **Lowest free disk**, each naming the member and its shard, and the following tiles:

- **Highest latency (avg)**: the slowest read and the slowest write latency of any shard or config server member over the last 5 minutes, and which member has each. Routers are left out, because their latency includes the whole round trip. A latency above 30 ms is marked in red.
- **Majority commit lag**: how far the newest majority-committed write trails the newest write, on the shard where it trails furthest, the most that any other shard trails, and whether flow control throttles writes.
- **Router connections**: the current client connections of the busiest `mongos` router, and its peak in the last 24 hours.

PMM doesn't collect latency percentiles or the replica set configuration yet. The latency tiles show averages, the failover candidate is chosen by replication lag rather than priority, and **Members up** counts all members rather than voting members.

### Check what needs attention

The **Needs attention** section lists the three most important items of each kind, with a link to the full list:

- **Firing alerts**: alerts that fire for one of the cluster's members, or for the cluster itself, most severe first. To see all alerts, click **All alerts**.
- **Host findings**: members that run a different MongoDB version from the one installed on their host, so they need a restart to finish an upgrade. This list appears only when there are findings.
- **Important events**: the newest events from the last 7 days, except alerts.
- **Recommendations**: advisor checks that fail on one of the members, most severe first. To see all advisor results, click **All advisors**.

If no check failed but some checks couldn't run, for example while a member's PMM agent was disconnected, **Recommendations** says how many couldn't run. Advisor results require the **Editor** role. If you have the **Viewer** role, **Recommendations** says so instead of listing results.

### Check members

The **Members** table lists each member with its role, health, oplog window and replication lag. Select a view to see more readings:

- **Database metrics**: operations per second, errors, and current connections. Operations per second counts reads (find, aggregate, count, and distinct), inserts, updates, and deletes. It leaves out other commands and getMore batches, which include the oplog reads that secondaries make to replicate. **Errors** is regular and user assertions as a share of all operations, commands included, over the last 5 minutes.
- **Infrastructure metrics**: CPU, memory, disk used and free on the data directory's filesystem, and network traffic of the node that the member runs on.

To open a member's dashboard, click its hostname, or click **⋮** at the end of its row and select **Open in PMM dashboards**. A router opens in the **MongoDB Router Summary** dashboard, and any other member in **MongoDB Instance Summary**.

For a sharded cluster, the table groups members into routers, config servers, and one group per shard. Each shard's heading shows its replica set name, number of members, and size of data and indexes, and how many of its members are down. Members that are down are marked in red.

To see one shard or the config servers on their own, click the group's name, or the shard's name in **Shard balance**. The page then shows that replica set as it shows a replica set cluster: its members, history and workload. To switch to another replica set of the same cluster, click the replica set's name at the end of the breadcrumb and search for it. To go back to the sharded cluster, click its name in the breadcrumb.

The table shows 10 members per page. For a sharded cluster, it shows 5 groups per page and never splits a group across pages.

### Check trends and workload

The **Oplog window vs replication lag** section shows the last 7 days, one point every 15 minutes. Each point is the worst reading in its 15 minutes, so a short lag spike still shows. The oplog window chart shows the shortest window among the members against a 1-hour target. The replication lag chart shows the largest lag that any member reports. A window that shrinks while lag stays low usually means that the oplog is too small for the write volume.

The **Workload and read routing** section covers the last hour:

- **Read routing** shows how reads (find, aggregate, count, and distinct) split across the members, so you can see whether secondaries take a share of them.
- **Workload** shows operations per second, documents examined per document returned, transactions per second with the share aborted, the average read latency against its 7-day average (or **No reads** if no member served a read in the last hour), and write conflicts per second. The read latency average also includes getMore batches, because MongoDB doesn't measure them separately.

PMM doesn't count slow operations in metrics, so **Slow ops > 100 ms** shows **Not collected**. To find slow queries, click **Analyze slow queries in QAN**, which opens Query Analytics (QAN) for the cluster's members.

For a sharded cluster, the page shows the following sections instead of **Workload and read routing**:

- **Shard balance**: each shard's size of data and indexes, and its write and read commands per second over the last hour, each with its share of the cluster. A command that writes many documents counts once. A flame marks a shard that takes the largest share of writes or reads, at least 1.5 times and 15 percentage points more than its share of the data, and a line below the table names the hottest one. No shard is marked while the cluster takes fewer than 10 such commands per second. The section also shows chunk migrations in the last 24 hours and whether the balancer is enabled.
- **Workload**: client reads and writes per second through the `mongos` routers, and the write latency of the slowest member against a 30 ms threshold, over the last 1, 6 or 24 hours. It also names the query with the most load in the last hour, by collection and operation, and its share of the cluster's load. To open QAN for the cluster's members, click **Analyze in Query Analytics (QAN)**.

### Review events

The **Events** table lists what happened to the cluster in the last 7 days, newest first. PMM collects events from the following sources:

- Alerts that fire for the cluster or its members
- Installs that **Operations** ran for the cluster
- Inventory scans that failed on a member's host, shown as one event per run of consecutive failures, with the reason while the failures continue
- Members that stopped reporting, at the time they were last seen up
- `mongod` and `mongos` restarts that inventory scans detected, with the version that runs after the restart
- The newest completed PBM backup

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
3. If a scan shows **Partial**, some nodes or services didn't answer. Check [the node's service](#a-service-is-failing).

<a id="provide-mongodb-credentials-for-scans"></a>

### Scans use a credentials file before PMM 3.12.0

Before PMM 3.12.0, scans log in to MongoDB with the `/root/.mongodb_uri` file on each MongoDB node, when the file exists. If MongoDB rejects that login, scans of that service fail with an authentication error. To scan without credentials, upgrade to PMM 3.12.0 or later.

### A service is failing

If a service shows **Down** or no data on **MongoDB > Operations > Fleet**:
{.power-number}

1. Select the **Services** tab and find the service.
2. Read the reason in the **Collected** column, for example **Database unreachable** or **Database error**.
3. Click the service's status to see the full error and what to do about it.

A service marked **not running** had no `mongod` or `mongos` running when PMM last scanned its node.

### An install fails or has to stop

If an install step fails, PMM retries it once. If the retry also fails, PMM rolls back what it installed on all nodes: packages, configuration, and data. PMM doesn't retry failed pre-checks.

To stop an install that's running, expand it on the **Installs** tab and abort it. PMM then rolls back the install in the same way.

### Installs are blocked on every node

If a node on the **Nodes** page shows **PMM could not read from PMM Extensions which OS releases Operations installs onto**, PMM can't read the list of supported OS releases, so it blocks installs onto every node. The rest of the reason says why. Make sure that PMM Extensions is running and on the [same version as PMM Server](../apps/deploy-pmm-extensions.md#check-versions-before-deploying), then reload the **Nodes** page.

## Check what isn't supported yet

Operations for MongoDB is a Developer Preview feature: you can try it out, but it isn't complete or supported for production yet. It has the following limitations:

- You can install only replica sets with 1 or 3 members, not sharded clusters or standalone instances, though Fleet still shows any sharded clusters that PMM already monitors.
- No TLS or encryption at rest. Members authenticate to each other with a keyfile. TLS and encryption at rest are planned for a future release.
- Installs on the [supported releases](#supported-os-releases) of Ubuntu and Rocky Linux only, using Percona packages.

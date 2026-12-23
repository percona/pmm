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

Open a cluster's details to find out why it's unhealthy, or to check it before maintenance, without switching between dashboards.

To open the page, go to **MongoDB > Operations > Fleet** and click the cluster's name on the **Clusters** tab.

### Check what needs attention

Start with **Needs attention**. It lists only the three most important items of each kind, so check the full lists before you decide that nothing else is wrong.

### Find the shard that has a problem

In a sharded cluster, go from the whole cluster to the shard that has the problem:
{.power-number}

1. At the top of the page, check which shard the tiles in red name. In the **Members** table, check which groups have members down.
2. Click the shard's name in **Members** or **Shard balance**. The page now shows that shard as a replica set, with its own members, oplog history and workload. To check the config servers, click **Config servers** in **Members**.
3. To compare it with another shard, click the shard's name at the end of the breadcrumb and select the other one.

### Check whether the load is balanced across shards

Use **Shard balance** to find a shard that takes much more of the reads or writes than its share of the data. PMM marks this shard with a flame. A shard gets the flame when all of these are true:

- it takes the largest share of the cluster's reads or writes
- that share is at least 1.5 times its share of the data, and at least 15 percentage points higher
- the shards together serve at least 10 of these commands per second

To fix a hot shard, check its shard key for values that get most of the traffic. If the data itself is spread unevenly, check that the balancer is enabled and that chunk migrations aren't failing.

The shard rates don't add up to the reads and writes in **Workload**, because **Workload** counts them on the `mongos` routers.

### Check that the cluster can survive a failure

Before maintenance or a planned failover, check these tiles. In a sharded cluster, **Failover candidate** and **Members up** are on each [shard's own page](#find-the-shard-that-has-a-problem).

- **Min oplog window**: red means less than 1 hour. A secondary that is down for longer than the window needs a full resync.
- **Last successful backup**: if PMM finds no backup, [create a MongoDB backup](../backup/mongodb-backup/create_mongo_on_demand.md).
- **Lowest free disk**: PMM estimates the days left from how fast the disk filled up in the last 6 hours. A short burst of writes can make it look worse than it is.
- **Failover candidate**: PMM picks the healthy secondary with the lowest lag, and doesn't know the member priorities. Check the priorities in your replica set configuration, because MongoDB may elect another member.
- **Members up**: PMM counts all members, including those that can't vote. If you have non-voting members, the replica set may tolerate fewer failures than the tile shows.
- **Majority commit lag**, for a sharded cluster: a high value means that secondaries are slow to confirm writes, so writes that wait for a majority take longer.

### Find out why the cluster is slow

To find the cause, compare these readings:

- **Latency:** for a sharded cluster, red means that average read or write latency is above 30 ms on a shard or config server member. Routers aren't included, because their latency also covers the wait for the shards.
- **Docs examined/returned:** a high number means that queries read many documents to return a few, which often points to a missing index.
- **Read routing:** shows whether secondaries take a share of the reads or the primary serves them all.
- **Oplog window vs replication lag:** a window that shrinks while lag stays low usually means that the oplog is too small for the write volume.

To find the queries behind the load, open Query Analytics (QAN) from the **Workload** section. PMM doesn't collect the number of slow operations, so **Slow ops > 100 ms** always shows **Not collected**.

**Ops/s** and the read rates leave out getMore batches, so the oplog reads that secondaries make don't count as load. Read latency does include them, because MongoDB doesn't measure them separately.

### Review events

To find a change that could explain a problem, check the **Events** table for the last 7 days. When you compare times, keep in mind that:

- a member that stopped reporting is listed at the time it was last up
- scans that fail several times in a row on a host are listed as one event
- restarts are listed only when a scan detects them, so they don't appear if scans are off
- only the newest completed backup is listed

### Connect to the cluster

To connect with `mongosh` or an application, copy the **Connection string** at the top of the page and add your credentials, which PMM leaves out. For a sharded cluster, it lists the `mongos` routers.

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

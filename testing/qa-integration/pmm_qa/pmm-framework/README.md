# Bash PMM Framework

`pmm-framework` provisions databases on prebaked Docker images, installs PMM
Client in them and registers them with a PMM Server, so CI jobs and local runs
get the containers and services the CLI and E2E tests expect.

> **Changing the code?** See [ARCHITECTURE.md](ARCHITECTURE.md).

## Requirements

- Bash 5.1 or newer
- Docker with the Compose v2 plugin (2.24 or newer for `SSL_PSMDB`, which uses
  Compose's `!reset` override tag)
- `curl`
- A running PMM Server container, or an explicit `--pmm-server-ip`

On macOS, ensure Homebrew Bash precedes `/bin/bash` in `PATH`; Apple's bundled
Bash 3.2 is unsupported.

Images are pulled from `ghcr.io/percona/pmm/qa`, or built locally from
`images/<image>/Dockerfile` when the pull fails, with a warning saying why.
A local copy is reused without checking the registry; set `PREBAKED_PULL=always`
to pull the latest published image anyway, e.g. on a long-lived machine. Set
`PREBAKED_REGISTRY=` to always build locally, e.g. to try a Dockerfile change,
or prebake them with `./build_images ps=8.4 pdpgsql=17`.

Every image runs Oracle Linux 9 with systemd as PID 1 (MySQL 5.7, PSMDB, PCSM,
the Operations nodes and the KDC excepted; see [ARCHITECTURE.md](ARCHITECTURE.md)). `pmm-agent` runs
as a systemd unit, so `dnf install pmm-client` restarts the agent on its own.

PS and MySQL keep the database container unprivileged. Their
`pmm-agent` runs there too, unless `--nomad` is passed; then it runs in a
companion container that shares the database container's
network, PID namespace, PMM installation, data volumes and temporary files.
Only that companion receives the host cgroup access Nomad needs, so Nomad
cannot interfere with mysqld initialization or lifetime.

## Usage

Run from any working directory:

```bash
qa-integration/pmm_qa/pmm-framework/pmm-framework \
  --database ps=8.4
```

Use an external PMM Server:

```bash
qa-integration/pmm_qa/pmm-framework/pmm-framework \
  --pmm-server-ip 192.0.2.10 \
  --pmm-server-password admin \
  --client-version 3-dev-latest \
  --database pgsql=17,SETUP_TYPE=replication
```

Set up multiple databases sequentially:

```bash
qa-integration/pmm_qa/pmm-framework/pmm-framework \
  --database ps=8.4,SETUP_TYPE=gr \
  --database psmdb=8.0,SETUP_TYPE=sharding,GSSAPI=true \
  --database valkey=8,SETUP_TYPE=sentinel
```

Add Percona Search for MongoDB (mongot) to a PSMDB 8.3 replica set, with one
search and one vector index on `search.movies`; `MONGOT_VERSION` picks the
`percona/percona-search-mongodb` tag:

```bash
qa-integration/pmm_qa/pmm-framework/pmm-framework \
  --database psmdb=8.3,MONGOT=true
```

Run independent setups concurrently:

```bash
qa-integration/pmm_qa/pmm-framework/pmm-framework \
  --parallel \
  --database ps=8.4 \
  --database pgsql=17,SETUP_TYPE=replication \
  --database valkey=8
```

`--parallel` writes each setup's stdout/stderr to its own log file. Successful
setups print a one-line summary and their agents' states as soon as they
finish; failed setups dump their buffered log immediately. Add `--verbose` to
echo the logs of successful setups as well. All setups are allowed to finish,
and the framework returns nonzero if any setup fails. On failure the log
directory is kept for inspection; on a fully successful run it is removed.
`--setup-retries N` reruns a failed setup up to N more times.

Each setup runs in its own process group, so interrupting the framework also
stops the docker commands it started. An interrupt dumps the buffered log of
every setup still running and keeps the log directory; under a `timeout`
wrapper that buffer is the only record of where a setup got stuck.

Setups that cannot run concurrently, two of the same database type or any two
of the MySQL family (PS/MySQL), fall back to sequential execution with a
warning, so every requested setup still runs. Three pairs cannot share a host
at all, and preflight refuses them: two PSMDB setups, EXTERNAL with VALKEY, and
PDPGSQL patroni with PGSQL replication. Provision those on separate machines.
A `PSMDB` with `SETUP_TYPE=standalone_no_pbm` is the exception to the PSMDB rule: it runs
beside a replica set or sharded cluster, but not beside another `standalone_no_pbm`.

`--database` values use this grammar:

```text
NAME[=VERSION][,OPTION=VALUE...]
```

Names and option keys are case-insensitive. Supported setup keys are:

- `PS`, `MYSQL`, `MARIADB`, `SSL_MYSQL`, `PXC`
- `PGSQL`, `PDPGSQL`, `SSL_PDPGSQL`
- `PSMDB`, `SSL_PSMDB`, `PCSM`
- `HAPROXY`, `EXTERNAL`, `VALKEY`
- `OPERATIONS_NODES`

`PCSM` syncs PSMDB replica set `rs-src` (containers `pcsm-src-N`) to `rs-tgt`
(`pcsm-tgt-N`) with an HA group of Percona ClusterSync for MongoDB instances
(`pcsm-N`), registered as external services with `--metrics-mode=push`.
`SOURCE_VERSION` and `TARGET_VERSION` pick the PSMDB versions (6.0, 7.0 or 8.0;
the target the source's major or the next one), `NODES_COUNT` the members per replica
set and `INSTANCES` the PCSM processes, each 1 to 3:

```bash
qa-integration/pmm_qa/pmm-framework/pmm-framework \
  --database pcsm,SOURCE_VERSION=7.0,TARGET_VERSION=8.0,NODES_COUNT=3
```

`SOURCE=psmdb` migrates a PSMDB setup's replica set `rs` (`rs101`–`rs103`, cluster
`replicaset` in PMM) instead of starting `rs-src`. It adds the same ~100 MB
`pcsm_qa` database to it and keeps writing there. List the PSMDB setup first;
the two then run one after the other, even with `--parallel`:

```bash
qa-integration/pmm_qa/pmm-framework/pmm-framework \
  --database psmdb=8.0,SETUP_TYPE=pss --database pcsm,SOURCE=psmdb
```

PCSM's HTTP port has no authentication and also serves `/start` and
`/finalize`, so it stays on `localhost` and PMM Client runs in each `pcsm-N`.
A failover test stops an instance with `docker exec pcsm-N pkill -x pcsm`,
which leaves its PMM Client reporting it down, and starts it again with
`docker exec --detach pcsm-N sh -c 'exec pcsm >>/var/log/pcsm.log 2>&1'`.

`HANDOVER=true` (default `false`, needs `INSTANCES` of 2 or 3) makes every
instance ACTIVE for 60 s while the workload runs, so each one's
replication-worker panels have data. To give the lease to an instance, PCSM
stops on every other one, which restarts as STANDBY. PCSM counts the clone only
in the process that ran it, so the setup then stops every instance, runs
`pcsm reset`, drops the migrated databases on the target and starts a fresh
sync, which clones again into whichever instance is ACTIVE.

Versions, options and their defaults are registered in
[`lib/config.sh`](lib/config.sh). `pmm-framework --list-databases` prints each
type's default and supported versions, without needing Docker. `VERSION`
`latest` means the type's default, in a spec and in a `<TYPE>_VERSION`
variable. `shards`/`sharding` are aliases for PSMDB, and `sentinel`/`sentinels`
for Valkey. `PSMDB` takes `SETUP_TYPE` `pss` (default), `psa`, `sharding` or
`standalone_no_pbm`: one authenticated mongod in the container `psmdb-standalone`, with
no replica set, its `pbm-agent` masked, and no host port published. `PSMDB` also takes
`EXTERNAL_PBM=true` (default `false`) to run PBM the way a customer who drives it from a host of their own does,
not through PMM Backup Management: an empty `pbm-external` container on the setups' base, with PBM installed
from the Percona repository, runs one `pbm-agent` per member over the network (the members' own are masked),
turns PITR on (`pitr.oplogSpanMin=1`) and takes a logical backup every 15 minutes from cron, after a first one at setup.
Agents reach mongod over the network, so only logical backups work. It needs `MINIO=true` and a setup with PBM, so not
`standalone_no_pbm`, and does not support the `extra` compose profile. `PSMDB` `SLOW_OP_MS=<ms>` (default empty: every
operation is profiled) makes the `pss` or `psa` replica set profile only operations slower than that
(`operationProfiling.mode: slowOp`), so a member writes a database's `system.profile` only from its first slow operation.

`PSMDB` takes `OPERATIONS=true` (default `false`) to prepare its nodes for Operations for MongoDB scans. Every
member and `mongos` needs `ip` and a `python3` that builds the venv a scan runs in. The OL9 image has both;
elsewhere, OL8 included, the setup installs `python3`, `python3-pip` and `iproute` from the OS repositories,
and fails when the venv still does not build. Every member but an arbiter gets `/root/.mongodb_uri`, mode 600, with the
`pmm` user, which holds `clusterMonitor`. A scan connects to a service at its node's name, so each node is
registered under its container name (`rs101`, `mongos`), which every container on `pmm-qa` resolves, rather
than the usual `rs101._<random>`. Registration is forced, so it removes any node of that name with its services and agents.
The replica set and sharded containers already give Nomad writable cgroups and run `pmm-agent` as root.
`standalone_no_pbm` runs unprivileged, so it refuses the option. PMM Server needs PMM Extensions with Operations for MongoDB on: see
[`e2e/README.md`](../../../e2e/README.md#getting-started).

```bash
qa-integration/pmm_qa/pmm-framework/pmm-framework \
  --database psmdb,SETUP_TYPE=pss,OPERATIONS=true
```

`OPERATIONS_NODES` starts the hosts the Operations for MongoDB e2e tests find by their PMM node custom labels, each
on the `pmm-qa/operations-node` image (`images/operations-node/`): `ROCKY_TARGETS` (default `3`) empty Rocky Linux 9
install targets `operations-rocky-N` and `UBUNTU_TARGETS` (default `1`) empty Ubuntu 24.04 ones `operations-ubuntu-N`,
labelled `operations_e2e_target=install`, and one `operations-fault-<fault>` node per fault in `FAULTS`, labelled
`operations_e2e_fault=<fault>`. `FAULTS` is `all` (default), `none`, or faults joined by `+`, since a comma ends the option:

| Fault | The node |
| --- | --- |
| `crash`, `silent`, `hang` | Its scan script exits 1 with a traceback, exits 0 with no output, or sleeps for an hour |
| `no-pypi`, `no-python` | pip reads an index that refuses connections, or there is no `python3` |
| `mongod-present` | A fake `/usr/local/bin/mongod` that prints a version |
| `port-busy` | Something listens on 27017 |
| `low-disk` | `/var/lib/mongo` is a 1 GiB tmpfs |
| `no-repo` | `repo.percona.com` resolves to 127.0.0.1 |
| `db-auth`, `db-down` | A standalone mongod on the PSMDB image (`PSMDB_VERSION` picks it), registered as cluster and service `operations-fault-<fault>`; the scan's `/root/.mongodb_uri` has a wrong password, or mongod is stopped with SIGSTOP once its exporter runs |

Every node runs privileged, for Nomad, with `pmm-agent` as root, registered under its container name (no shard
suffix) and forced. Faults are in place before PMM Client registers the node, except `db-down`. The defaults start 15
containers, enough for an install of three Rocky members, about 4 GiB of memory once registered; `FAULTS` and the
target counts cut that. PMM Server needs PMM Extensions with Operations on, as for `PSMDB` `OPERATIONS=true`:

```bash
qa-integration/pmm_qa/pmm-framework/pmm-framework \
  --database psmdb,SETUP_TYPE=pss,OPERATIONS=true --database operations_nodes
```

A version or option not registered in `lib/config.sh` is refused, so a typo cannot quietly run a different setup.

On the PSMDB sharded cluster, `HOT_SHARD=rs1` (or `rs2`) adds a write-only
load that only that shard takes, and `SCAN_SHARD=rs1` (or `rs2`) a load of
queries on an unindexed field, each examining 20,000 documents to return one.
Both run on top of the cluster-wide workload, for the per-shard panels of
MongoDB Sharded Cluster Summary:
`--database psmdb,SETUP_TYPE=sharding,HOT_SHARD=rs1,SCAN_SHARD=rs2`.

Configuration precedence is:

1. Global `--client-version` flag (for `CLIENT_VERSION`)
2. Environment variable
3. Per-database option
4. Registered default

The `--client-version` flag comes first so an explicit override beats an
ambient `CLIENT_VERSION` in the environment (e.g. one exported by CI).
`CLIENT_VERSION` takes a channel (`3-dev-latest`, `pmm3-rc`, `pmm3-latest`), an
exact `3.x.y` release, or a tarball URL; `latest-tarball` is normalized to the
current PMM Client build-cache URL for the host architecture.

A value passed as `--pmm-server-password` stays in the process command line for
the whole run and is readable by other users on the host via `ps`. On shared
runners, export `ADMIN_PASSWORD` instead; it takes precedence over the flag and
is not exposed in the command line.

## Debug a failed setup

- `==> step` / `<== step (time)` lines show how far a setup got.
- `ERROR: Command failed: ...` names the docker command that failed;
  `Gave up on X after N attempt(s); last output: ...` is a wait that timed out.
- With `--parallel`, a failed setup prints its whole log between
  `FAILED (exit=N)` and `END`, and the log directory path is kept.
- `agent-status` lines list each exporter's state on the node.
- To reproduce, start a PMM Server locally and rerun the exact `pmm-framework`
  arguments from the CI log with `PREBAKED_PULL=always`, so the images match
  CI. Add `--verbose` for the full output.

## Changing the framework

[ARCHITECTURE.md](ARCHITECTURE.md) covers the code: the module map, the run
flow, how to add a version, a database type or a flag, and how to test a
change (`make check`).

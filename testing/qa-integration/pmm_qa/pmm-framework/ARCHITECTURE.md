# pmm-framework (Bash) — architecture and contribution guide

How the framework is put together, what happens on a run, and the exact steps
to extend it. For installing and *using* it, see [README.md](README.md).

Every database type runs on a **prebaked image**: the database and its tooling
are baked into an image ahead of time, and the type's setup function starts it
with plain `docker` commands, installs PMM Client at run time and registers the
services. A setup's contract is the **end state** tests look up by name:
container names, host ports, users, and PMM service names and labels.

---

## 1. The big picture

```mermaid
flowchart TB
    subgraph CLI["Input"]
        ARGS["--parallel --database ps=8.4,SETUP_TYPE=gr --database psmdb"]
    end

    subgraph FW["pmm-framework (this directory)"]
        direction TB
        PARSE["lib/cli.sh<br/>parse_args → DATABASE_SPECS"]
        PRE["lib/execution.sh<br/>preflight_database_setups"]
        STRAT{"PARALLEL<br/>still true?"}
        SEQ["sequential<br/>one spec at a time"]
        PAR["parallel<br/>all specs at once"]
        SPEC["run_database_spec<br/>parse_database_spec → DB_TYPE / DB_VERSION / DB_CONFIG"]
        DISP["dispatch_setup"]
        SETUP["images/&lt;database&gt;/setup.sh<br/>setup_NAME"]
        DK["lib/images.sh + lib/run_helpers.sh + lib/pmm_client.sh<br/>ensure_image, docker run/exec, PMM Client"]
    end

    GHCR[("ghcr.io/percona/pmm/qa<br/>prebaked images")]
    DOCKER[("Docker containers<br/>+ PMM Client")]

    ARGS --> PARSE --> PRE --> STRAT
    STRAT -- no --> SEQ --> SPEC
    STRAT -- yes --> PAR --> SPEC
    SPEC --> DISP --> SETUP --> DK --> DOCKER
    GHCR -. pulled by ensure_image .-> DK
```

---

## 2. Module map

| Path | Responsibility |
| --- | --- |
| `pmm-framework` | Bash version gate, path anchors, sources everything, calls `parse_args` then `run_database_setups` |
| `lib/common.sh` | `log_*`, `die`, `require_command`, `bool_string`, `normalize_client_version` |
| `lib/config.sh` | The catalogue (`register_database`), `resolve_value`, and the version, client and password resolvers |
| `lib/cli.sh` | `parse_args`, `parse_database_spec`, `print_help` |
| `lib/pmm_server.sh` | `discover_pmm_server`, `resolve_pmm_server`, `wait_pmm_server_ready` |
| `lib/images.sh` | `build_<engine>_image` per image and `ensure_image` (local, else pull from `PREBAKED_REGISTRY`, else build) |
| `lib/run_helpers.sh` | `must`, `step`, `retry`/`retry_on`, `each_node`, `copy_out`, the network and container helpers |
| `lib/pmm_client.sh` | PMM Client fetch and install, `pmm-agent` setup and registration, exporter waits |
| `lib/fetch_pmm_client_deb.sh` | Fetches a verified PMM Client `.deb` for `pmm3-client-setup.sh` on Ubuntu hosts, waiting out repo.percona.com's publishing race; no image uses it |
| `lib/execution.sh` | `preflight_database_setups`, `dispatch_setup`, the sequential and parallel strategies |
| `images/<image>/` | One folder per published image, named like it: its `Dockerfile`, the `setup.sh` of the types that run on it, and the snake_case files either copies in (`tests/cli.bats` checks the layout) |
| `build_images` | Prebakes images ahead of a run: `./build_images ps=8.4 pxc-proxysql=8.0` |

| `images/` folder | Types | Image |
| --- | --- | --- |
| `ps/` | — (Dockerfile only) | `pmm-qa/ps` |
| `mysql/` | `PS`, `MYSQL`, `MARIADB`, `SSL_MYSQL` | `pmm-qa/mysql` (SSL MySQL runs on `pmm-qa/ps`, MariaDB on `pmm-qa/mariadb`) |
| `mariadb/` | — (Dockerfile only) | `pmm-qa/mariadb`: MariaDB from its own EL9 repository, single node, Performance Schema and its `events_statements_current` consumer on |
| `pxc-proxysql/` | `PXC` | `pmm-qa/pxc-proxysql`: three nodes and ProxySQL in one container, driven by `pmm_pxc` |
| `psmdb/` | `PSMDB`, `SSL_PSMDB` | `pmm-qa/psmdb`, tagged `replica_member/local` so the `pmm_psmdb-pbm_setup` and `pmm_psmdb_diffauth_setup` compose files run it unchanged; the replica set also runs `pmm-qa/kerberos`, tagged `kerberos/local`; `SETUP_TYPE=standalone_no_pbm` runs the image by name with `docker run`, so it needs no tag |
| `pdpgsql/` | `PDPGSQL`, `SSL_PDPGSQL` | `pmm-qa/pdpgsql`; SSL PDPGSQL runs on `pmm-qa/ssl-pdpgsql` |
| `ssl-pdpgsql/` | — (Dockerfile only) | `pmm-qa/ssl-pdpgsql` |
| `kerberos/` | — (Dockerfile only) | `pmm-qa/kerberos`, the KDC both PSMDB compose stacks run |
| `pgsql/` | `PGSQL` | `pmm-qa/pgsql`, for both topologies |
| `haproxy/`, `external/`, `valkey/` | `HAPROXY`, `EXTERNAL`, `VALKEY` | one image each |
| `pcsm/` | `PCSM` | `pmm-qa/pcsm`, the official PCSM image with PMM Client installed at run time; its source and target replica sets run `pmm-qa/psmdb` and reuse `images/psmdb/setup.sh`'s `psmdb_*` helpers |
| `operations-node/` | `OPERATIONS_NODES` | `pmm-qa/operations-node`, an empty host tagged `rocky9` or `ubuntu24.04`; its `db-` fault nodes run `pmm-qa/psmdb` and reuse `images/psmdb/setup.sh`'s `psmdb_*` helpers |

Source order matters only because `lib/config.sh` runs `register_database`
calls at source time, and they validate themselves with `lib/common.sh`'s
`die()`.

`.github/workflows/qa-build-prebaked-images.yml` builds, starts and checks
each image and publishes it to `ghcr.io/percona/pmm/qa/<engine>:<version>`,
labelled `pmm-qa.upstream-version` with what `upstream_version` reported. A
push to `main` rebuilds and publishes only the images whose baked-in files
changed; a pull request builds and checks them without publishing. Daily at
00:00 UTC it rebuilds the engines whose label no longer matches
`upstream_version`, so a new database patch is baked within a day; on Sundays
that run, like a manual one without `engines`, rebuilds everything, for base-image OS updates.

### One base: Oracle Linux 9 and systemd

Every image builds `FROM $BASE_OS` (`lib/images.sh`, default `oraclelinux:9`)
and installs its database from published EL9 RPMs, so there is one package
manager (`dnf`), one init (systemd as PID 1) and one glibc. The exceptions, and
why:

| Image | Base | Why |
| --- | --- | --- |
| `mysql:5.7` | `mysql:5.7` (EL7) | Oracle publishes no EL9 MySQL 5.7; PMM 3 Client installs there only from a tarball |
| `psmdb` | `oraclelinux:$OL_VERSION` (8 or 9) | GSSAPI tests the OS-specific dynamic client |
| `kerberos` | `alpine` | A KDC; nothing is installed into it |
| `valkey` | `$BASE_OS` plus Valkey's own binaries from `valkey/valkey:<v>-bookworm` | Valkey's own releases; AppStream has only an older 8.0 and no 7 |
| `operations-node` | `rockylinux/rockylinux:9` (`rocky9`) or `ubuntu:24.04` (`ubuntu24.04`) | Operations for MongoDB installs only on Rocky Linux and Ubuntu, and its tests need both; PMM Client installs from a tarball, since the Ubuntu one has no dnf |
| `pcsm` | `percona/percona-clustersync-mongodb:<v>` | The official PCSM image, without systemd: `sleep infinity` is its entrypoint, `docker exec` starts PCSM and `pmm-agent`, and PMM Client installs from a tarball |

Setups start containers with `SYSTEMD_RUN` (`lib/run_helpers.sh`): systemd
runs unprivileged with the host cgroup namespace, `/sys/fs/cgroup` mounted
read-write and `/run` on tmpfs; a private cgroup namespace does not boot.
HAProxy, External and OPERATIONS_NODES add `--privileged` for the Nomad agent their `pmm-agent`
runs. `mysqld` (`mariadb` on MariaDB), `postgresql` and `valkey` run as units, and so does
`pmm-agent`, from `/etc/systemd/system/pmm-agent.service`, so a package
upgrade's own `systemctl restart pmm-agent` reaches the running agent; PXC
(`pmm_pxc`), Patroni, etcd, HAProxy and the exporters are started by `docker exec`.
An RPM that enables its own unit at boot (`mysqld`, PXC's `mysql`, `proxysql`,
`percona-telemetry-agent`) is disabled in its Dockerfile.

Every image but MySQL 5.7 (EL7, yum), the Alpine KDC, PCSM and `operations-node:ubuntu24.04` has dnf and runs systemd:
install PMM Client with `install_pmm_client` and upgrade it with
`scripts/upgrade_clients.sh`. `BASE_OS` must be Oracle Linux 9: EPEL,
Oracle MySQL, HAProxy and PGDG are EL9 repositories, `upstream_version` reads
`.el9` packages, and the PGSM build enables `ol9_codeready_builder`.

By default PS and MySQL run `pmm-agent` in their unprivileged database
container, where Nomad cannot start. With `--nomad` they use their database
image twice per node: an unprivileged database container, and a privileged `nomad_agent_<cksum of node>` companion, labelled
`pmm-qa.parent=<node>`, with the image entrypoint replaced by `sleep`. Its name
must not contain `ps` or `mysql`: tests find the database container by grepping
container names for those. The companion shares the database container's
network and PID namespaces plus its PMM, data and `/tmp` volumes. `pmm-agent`
and Nomad run in the companion; `pmm-admin` remains available in the database
container through the shared PMM installation and local network. This preserves
the CLI suite's container contract without exposing mysqld to writable host
cgroups.

---

## 3. What happens on a run

```mermaid
sequenceDiagram
    autonumber
    participant U as User / CI
    participant E as pmm-framework
    participant C as lib/cli.sh
    participant X as lib/execution.sh
    participant S as setup_NAME

    U->>E: --parallel --database pgsql=16 --database psmdb
    E->>C: parse_args
    C-->>E: DATABASE_SPECS=(pgsql=16, psmdb)
    E->>X: run_database_setups
    X->>X: preflight: server? conflicts?
    Note over X: a conflict here turns --parallel off
    loop each spec
        X->>C: parse_database_spec
        C-->>X: DB_TYPE, DB_VERSION, DB_CONFIG
        X->>S: dispatch_setup → setup_pgsql
        S->>S: ensure_image, docker run, install PMM Client, register
    end
    X-->>U: exit 0, or non-zero if any setup failed
```

### Preflight

Every spec is parsed once before anything is provisioned, so a bad request
fails in seconds rather than halfway through. Preflight finds the PMM Server
and applies the conflict rules below.

### The conflict rules

Two setups of the **same type** reuse the same container names and host ports,
and any two of the **MySQL family** (`PS`/`MYSQL`/`MARIADB`) both publish host ports from
3306. They cannot run at the same time. When `--parallel` is asked for, the
framework keeps every setup and gives up only the concurrency:

```text
WARNING: Running setups sequentially: two PS setups cannot run in parallel.
```

CI passes `--parallel` unconditionally, so refusing would fail valid jobs.

One pair depends on order: `PCSM` with `SOURCE=psmdb` syncs the replica set
of a `PSMDB` setup, so it runs after the `PSMDB` setup it is listed after, not
beside it. Listed before one, or after a sharded one, it is refused.

Three pairs cannot share a **host** at all, because each holds the same
container name or host port for as long as it is up:

- **two `PSMDB` setups**: the replica-set and sharded compose files both pin
  `container_name` `rs101`..`rs203` and host port 27027.
- **`EXTERNAL` with `VALKEY`**: both publish host port 6379.
- **`PDPGSQL` patroni with `PGSQL` replication**: both publish host port 6432.

These are refused in preflight, naming the collision:

```text
ERROR: EXTERNAL and VALKEY setups (both publish host port 6379) cannot share a host; provision them on separate machines.
```

A `PSMDB` with `SETUP_TYPE=standalone_no_pbm` is its own kind in preflight: one container,
`psmdb-standalone`, and no host port. It runs beside a replica set or sharded
cluster, and two of them are refused.

### Sequential vs parallel

| | sequential | parallel |
| --- | --- | --- |
| Order | argument order | all at once, reported as they finish |
| Output | streams straight to the console | buffered per setup, printed whole |
| On failure | stops immediately | every setup still finishes, run exits non-zero |
| Successful logs | stream live | summary line and agent states only, unless `--verbose` |
| Failed logs | stream live | always dumped, and the directory is kept |

Every setup reports how long it took, and each `step` in its log carries its
own duration. `--setup-retries N` reruns only the setups that failed.

Parallel mode enables job control (`set -m`) so each setup gets its own process
group, and an interrupt takes down the docker commands under it too. The
interrupt handler dumps the buffered log of every setup still running and keeps
the log directory, because under a CI `timeout` wrapper (the nightly and HA
jobs) that buffer is the only record of where a hung setup got to. Each job gets `</dev/null`: a
background process group that reads the terminal is stopped by `SIGTTIN` and
would hang forever.

---

## 4. Value resolution

Four sources can supply a value. Highest wins:

```mermaid
flowchart LR
    A["1. global flag<br/>--client-version<br/>(CLIENT_VERSION only)"] --> B["2. environment variable<br/>SETUP_TYPE=gr ./pmm-framework ..."]
    B --> C["3. spec option<br/>--database ps,SETUP_TYPE=gr"]
    C --> D["4. registered default<br/>lib/config.sh"]
```

Two resolvers implement this, and they differ on purpose:

| Helper | Used for | Empty env var |
| --- | --- | --- |
| `resolve_value TYPE KEY MAP` | spec options | **wins**, yielding `''` |
| `resolved_version ENV TYPE REQ` | versions | **skipped** |

> ⚠️ `resolve_value` looks variables up by name, and bash sees non-exported
> shell variables too. Never name a global in `lib/cli.sh` after a registered
> option key, or it will silently win over the spec.

The **order of the version list carries no meaning**. The default comes from
the explicit `DEFAULT_VERSION=` entry, and `latest`, in a spec or a
`<TYPE>_VERSION` variable, resolves to it (`canonical_version`). `register_database`
fails at startup on a duplicate type, version, option or default, an option
without a default, or a missing or unlisted `DEFAULT_VERSION`.

---

## 5. How to extend

### Add a database version

- Add it to the type's `register_database` list in
  [`lib/config.sh`](lib/config.sh). Each type has its own list; `SSL_MYSQL`
  and `SSL_PSMDB` reuse their image's (PS, PSMDB). CI's image build reads the
  same list. A catalogue mistake (a duplicate, an option without a default, a
  default the list lacks) stops every run at start-up.
- Search `images/<image>/setup.sh` for version checks (`$version == ...`)
  and decide whether the new version takes each branch.
- Try it: `./build_images ps=9.8`, `./check_image ps=9.8`, then a real run.
- After the merge, run the "QA Build prebaked database images" workflow by
  hand from `main` to publish the image.
- Optional: add test jobs for it in `qa-integration-cli-tests.yml`,
  `qa-gssapi-psmdb-tests-matrix.yml` or `qa-psmdb-pbm-full.yml`.

### Bump a pinned component

| Pin | Where | Rebuilds on push |
|---|---|---|
| PBM, mgodatagen, sysbench, ProxySQL, External exporters | `lib/images.sh` | every engine |
| MinIO | `images/mysql/setup.sh` and the three PSMDB compose files | none, pulled at run time |
| busybox | `lib/run_helpers.sh` | none, pulled at run time |

`tests/dispatch.bats` asserts the ProxySQL and busybox versions; update it too.

### Change a setup

- Edit `images/<image>/setup.sh`. It runs from the checkout, so no image
  rebuild is needed.
- `tests/dispatch.bats` asserts the exact docker and `pmm-admin` commands each
  setup sends: find the line that greps the command you changed, update it,
  then `make check`.

### Add a database type

Say you are adding `FOODB`:

1. **Register it** in `lib/config.sh`. Every option key needs a default, even
   an empty one (`SETUP_TYPE=`); a missing one fails at startup.

   ```bash
   register_database FOODB \
     '1.0 2.0' \
     'CLIENT_VERSION SETUP_TYPE' \
     'DEFAULT_VERSION=2.0' \
     'CLIENT_VERSION=latest-tarball' 'SETUP_TYPE='
   ```

2. **Add `images/foodb/`** with its `Dockerfile` and `setup.sh`, and source the
   `setup.sh` from `pmm-framework`; `tests/helpers/test_helper.bash` sources
   the same list. Build `setup_foodb` from the `lib/run_helpers.sh` and
   `lib/pmm_client.sh` helpers.
3. **Add `build_foodb_image`** to `lib/images.sh` (`build_image foodb:TAG foodb
   --build-arg ...`). The Dockerfile's `ARG`s take no defaults, and the builder
   passes every one of them; `tests/dispatch.bats` checks. Add the image to
   `qa-build-prebaked-images.yml`: its matrix, the files the plan job watches, and
   its "start it and check it works" step.
4. **Add tests** in `tests/dispatch.bats` with `stub_prebaked_docker`,
   asserting the exact `docker run` and `pmm-admin add` lines, plus one
   rejection of an unsupported option.

### Add a global flag

1. default it in the block at the top of `lib/cli.sh`
2. add a `case` arm in `parse_args`; value-taking flags join the shared arm so
   the "next argument looks like a flag" rule stays in one place
3. document it in `print_help`
4. read it where it applies

Do not name it after a registered option key (see the warning above).

---

## 6. Testing

Install `bats-core` and `shellcheck`, then:

```bash
make check     # bash -n, shellcheck -x, and the full bats suite
make syntax    # bash -n only
make lint      # shellcheck only
make test      # bats only
```

None of the suites starts a container:

| Suite | Covers |
| --- | --- |
| `tests/cli.bats` | parsing, precedence, the catalogue, server discovery, log formatting |
| `tests/dispatch.bats` | each type issues the exact `docker run` / `pmm-admin add` commands, and the image builders |
| `tests/preflight.bats` | the conflict rules |
| `tests/integration.bats` | the real entrypoint, sequential and parallel, against fake `docker` and `curl` executables |

`stub_prebaked_docker` in `tests/dispatch.bats` is a `docker` shell function
that records every call and answers the probes a setup polls, so a whole setup
runs end to end without a daemon. `integration.bats` does the same with a
`docker` executable on `PATH`, using `haproxy` and `pgsql` as its samples.

When you change behaviour, make the test fail first. A test that passes both
before and after a fix is not testing the fix.

---

## 7. Conventions and gotchas

**Bash 5.1 or newer**, for `wait -n -p` in `run_parallel_setups`; the
entrypoint checks it.

**`set -euo pipefail` plus `inherit_errexit`.** A failing `$(...)` aborts the
run instead of yielding an empty string. `local x=$(...)` masks the exit
status, so split the declaration from the assignment.

**Both paths run a setup with `set -e` on.** Sequential avoids
`(run_database_spec) || status=$?`, under which bash ignores errexit. Still wrap
commands in `must`, `step`, `retry` or `each_node`, or add `|| die`, so a
failure says what went wrong.

**Never use `[[ cond ]] && cmd` as a statement.** On the parallel path errexit
is on, and a false condition kills the setup. Use `if`.

**Value helpers print, predicates return.** A helper that yields a value writes
it to stdout with no trailing newline; one that answers a question returns 0/1.

**Most setup helpers still read their caller's locals.** `setup_<name>`
declares `version`, `names`, `suffix` and the like as locals, and its helpers
read them through bash's dynamic scoping. The MySQL family is the exception:
its `mysql_*` helpers take `CLUSTER`, the name of the associative array
`setup_mysql_family` fills, so each one's inputs are in its usage line. Follow
that pattern when reworking a setup.

**Arrays are passed by name.** `resolve_value` binds `config_ref`,
`each_node` binds `nodes_ref`, and the `mysql_*` helpers bind `c`, so a caller
must never name a local any of those.

**Unknown database names, versions and options are fatal.** Falling back to a
default would let a typo test a different setup and still pass.

**`die` exits the current shell.** At top level that ends the run; inside
`$(...)` or a parallel job it ends only that subshell, and `set -e` propagates
the failure outward.

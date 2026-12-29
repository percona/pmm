# PMM performance / load tests

Load tests for PMM on Linode. The upgrade under load runs in the nightly; the other
scripts spin up many PMM client VMs by hand for bigger or longer tests, register them against a PMM server,
and upgrade the PMM client across them.

## Upgrade under load

`qa-performance.yml`, a part of the nightly suite, runs the steps of `upgrade_under_load.sh`:

1. PMM Server on a release, and `pmm-client` containers on client VMs, each its own node with one
   MySQL, PostgreSQL or MongoDB service (`clients/`).
2. 20 minutes of load, then 20 minutes measured.
3. The server and every client are upgraded, and measured the same way again.
4. `report.sh` compares each version with the one before.

| | Nightly | Release candidate (a tag with `-rc`) |
| --- | --- | --- |
| Upgrades | last release -> `3-dev-latest` | the two releases before it -> the candidate, e.g. 3.10.0 -> 3.11.0 -> 3.12.0-rc |
| Clients | 50 | 300 |
| PMM Server | 8 vCPU, 16 GB | 16 vCPU, 32 GB |
| Time | about 1.5 hours | about 2.5 hours |

The upgrade to the build under test decides the result; the one between two releases only gets a
report. It fails when a client, a service or its QAN data is missing in either window, or when a CPU
or memory check grows by more than 10% (25% for `pmm-managed`, whose memory swings by itself).
For PMM's own processes the memory check takes the 10th percentile: what a process keeps after
a garbage collection.
The VMs are always deleted. A failed run uploads `performance-evidence`: PMM Server's logs, and
its own metrics as a [pmm-dump](https://docs.percona.com/pmm-dump-documentation/) file that you
can import into any PMM Server.

To run it alone, start the **QA Performance** workflow, or call the steps yourself:

```bash
export LINODE_CLI_TOKEN=...   # Linodes, StackScripts and Firewalls, read/write
export PERF_RUN_ID=myrun-01 PERF_CLIENTS=10 PERF_WARMUP_MIN=5 PERF_WINDOW_MIN=5
for step in server clients measure "upgrade perconalab 3-dev-latest" measure report; do ./upgrade_under_load.sh $step || break; done
./upgrade_under_load.sh cleanup   # always: nothing else deletes the VMs before the next nightly
```

## Secrets — never commit them

Root password and SSH keys are read from the environment. Do not hardcode them:

| Variable | Used by | Purpose |
| --- | --- | --- |
| `LINODE_ROOT_PASS` | create | root password for provisioned VMs (optional; random per run if unset — access is by SSH key) |
| `PMM_PERF_SSH_PUBKEY` | create | SSH public key authorized on the VMs |
| `PMM_SERVER_PASSWORD` | create | PMM server admin password |
| `PMM_PERF_SSH_KEY` | inventory | local private key path (default `~/.ssh/id_rsa`) |
| `PMM_PERF_TAG` | teardown | tag to delete (default `pmm-qa-perf`); only `pmm-qa-perf` or `pmm-qa-perf-run:<id>` accepted |

`linode-cli` must be configured with its own API token (`linode-cli configure`).

## Start the PMM Server

```bash
export PMM_SERVER_PASSWORD=...       # 12+ characters, upper and lower case, a digit and a symbol
export PERF_RUN_ID=myrun-01 PERF_EXPIRES_HOURS=72
./start_pmm_server.sh percona/pmm-server:3   # from stackscripts/pmm_server.sh, only port 443 open
```

Use the same `PERF_RUN_ID` and `PMM_SERVER_PASSWORD` for the clients below.

## Provision a batch

```bash
export LINODE_ROOT_PASS=...          # not in git
export PMM_PERF_SSH_PUBKEY="ssh-rsa AAAA... you@host"
export PMM_SERVER_PASSWORD=...
export PERF_RUN_ID=myrun-01           # optional; defaults to a UTC timestamp
export PERF_EXPIRES_DAYS=3            # optional; when the nightly may delete the VMs
./linode_stackScript_load_pmm3.sh <pmm_server_host> <client_version> <instances> <metrics_mode> <dbtype>
#   dbtype: mysql | postgresql | mongodb
```

Each VM is labelled `sp_fb_<i>_<dbtype>_<metrics_mode>_<PERF_RUN_ID>` and tagged
`pmm-qa-perf`, `pmm-qa-perf-run:<PERF_RUN_ID>` and `expires-<epoch>`. The create step
prints the `PERF_RUN_ID` and the inventory/teardown commands up front, and tears the
batch down automatically if provisioning fails partway.

The performance test of each nightly ends with `teardown_perf_linodes.sh --expired`, which deletes
every `pmm-qa-perf` VM past its `expires-` tag. It is the backstop, not the teardown.

## Inventory + upgrade (one batch)

```bash
PERF_RUN_ID=myrun-01 ./prepare_ansible_client_inventory.sh   # selects that batch by tag; writes inventory_client_container2 (git-ignored)
./start_upgrade_v3.sh <version> <install_repo>               # runs upgrade_client.yml
```

`upgrade_client.yml` copies `upgrade_all_v3.sh` to each host and runs it as a
monitored async job, upgrading the PMM client in every `*client_container*`
Docker container and failing if the upgrade does not complete.

**Host-key precondition:** the inventory is freshly-provisioned VMs with no
`known_hosts` entries, and `start_upgrade_v3.sh` keeps `ANSIBLE_HOST_KEY_CHECKING`
on by default, so Ansible will refuse the first connection. Enroll each host's
key from a trusted source (e.g. the fingerprint Linode reports for the instance)
before running the upgrade. For throwaway hosts you already trust you may instead
run with `ANSIBLE_HOST_KEY_CHECKING=False`, accepting the MITM risk on that run.

## Tear down (do this — the VMs bill until deleted)

```bash
./teardown_perf_linodes.sh --dry-run                                # preview all pmm-qa-perf instances
PMM_PERF_TAG=pmm-qa-perf-run:myrun-01 ./teardown_perf_linodes.sh    # delete just one batch
./teardown_perf_linodes.sh                                          # delete every pmm-qa-perf instance
```

Teardown deletes only instances tagged `pmm-qa-perf` (this harness's own tag),
never the account-wide `pmm-qa-ephemeral`, and then every `pmm-perf-*` firewall with nothing
attached, also one that another run left.

## Reports (GitHub Pages)

On `main`, each upgrade under load that reaches the comparison publishes its report to the `gh-pages` branch under `performance/`, which GitHub Pages serves at
https://percona.github.io/pmm/performance/ as a trend dashboard (per-scale indicator,
deviation chart, runs table). The report schema lives in that branch's `README.md`.

```bash
../pages/performance/ci/publish_report.sh perf-report.json   # adds performance/reports/<run_id>.json, rebuilds performance/data/index.json, pushes
```

In CI the job needs `permissions: contents: write` and either `PAGES_REMOTE` set to an
authenticated URL, or `GITHUB_TOKEN` and `GITHUB_REPOSITORY` in the environment. A
checkout's persisted token does not reach the script's separate clone.

# PMM Playwright E2E Tests

This folder contains the Playwright end-to-end test suite for PMM.
It includes tests, shared fixtures, page objects, helpers, API clients, and test data.

## Folder Map

| Path                   | Purpose                                                                        |
| ---------------------- | ------------------------------------------------------------------------------ |
| `tests/`               | Test entrypoints grouped by PMM area.                                          |
| `fixtures/`            | Shared Playwright fixtures. Tests use `pmmTest` from `@fixtures/pmmTest`.      |
| `pages/`               | Page objects for PMM pages and Grafana dashboards.                             |
| `components/`          | Reusable UI components, mostly dashboard panels.                               |
| `helpers/`             | Shared helpers for API, URL, auth, CLI, k8s, metrics, mocks, MongoDB, timeouts. |
| `api/`                 | API clients used by UI and API tests.                                          |
| `interfaces/`          | Shared TypeScript types.                                                       |
| `testdata/`            | Test data used by specific scenarios.                                          |
| `playwright.config.ts` | Playwright runtime configuration.                                              |

## Getting Started

- Open the `e2e` folder in terminal.
- Install Node.js 18+ and make sure `npx` is available.
- Install dependencies: `npm ci`.
- Install Playwright browsers: `npx playwright install chromium`.
- Make sure the target PMM server is available.

Create `e2e/.env` before running tests. These are default values; change them for your PMM environment:

```env
PMM_UI_URL=http://localhost/
ADMIN_PASSWORD=admin
HEADLESS=true
WORKERS=1
```

| Variable         | Default                 | Purpose                                                |
| ---------------- | ----------------------- | ------------------------------------------------------ |
| `PMM_UI_URL`     | `http://localhost/`     | PMM server base URL.                                   |
| `ADMIN_PASSWORD` | `admin`                 | Password used to authenticate as PMM `admin`.          |
| `HEADLESS`       | `true`                  | Browser visibility; use `false` for a visible browser. |
| `WORKERS`        | `1`                     | Playwright worker count.                               |
| `MAILPIT_URL`    | `http://127.0.0.1:8025` | Mailpit API the Advisors email tests read.             |

`@pmm-ha` and `@ha-backup-restore` tests need `kubectl` on the runner and a `KUBECONFIG`
pointing at the PMM HA cluster. The namespace defaults to `pmm` in the [`K8sHelper`](./helpers/k8s.helper.ts)
constructor — change it there, or pass one in. Nothing skips itself: an unreachable
namespace fails the test with kubectl's own error. `@ha-backup-restore` also needs the
chart's backups on, which [`k8s/install_pmm_ha.sh`](../k8s/install_pmm_ha.sh) `--backup-minio`
sets up; without them it fails on the missing backup-tools Deployment. It is kept out of
`@pmm-ha` because a restore takes the cluster down for about ten minutes.

`@operations` tests run against a PMM with Operations for MongoDB on, and skip when it is off. They read the stack
from PMM: nodes, clusters, members and MongoDB versions from its inventory, each member's state and the address its
replica set knows it by from the `mongodb_members_self` metric, and the rest from the Operations topology, waiting up
to two minutes for it to show every MongoDB service. Node labels mark the nodes the
tests may change, and a node gets them when it registers, for example with
`pmm-agent setup --custom-labels=operations_e2e_target=install`:

| Label                           | Node                                                             |
| ------------------------------- | ---------------------------------------------------------------- |
| `operations_e2e_target=install` | An empty client host the install tests may install MongoDB onto. |
| `operations_e2e_fault=<fault>`  | A host broken in the one way its fault names, as below.          |

The install, node and role tests skip without an empty install target, the fault tests without fault nodes, and the
fault tests need every fault in [`operationsFaults`](./testdata/operationsFaults.ts). Only a first attempt skips: a
retry that no longer finds the nodes it needs, or finds Operations off, fails.

The faults:

| Fault            | How the node is broken                                            |
| ---------------- | ----------------------------------------------------------------- |
| `no-pypi`        | pip cannot reach a package index.                                 |
| `no-python`      | `/usr/bin/python3` is missing.                                    |
| `crash`          | The scan's payload dies with a traceback.                         |
| `silent`         | The scan's payload exits 0 and prints nothing.                    |
| `hang`           | The scan's payload never returns.                                 |
| `mongod-present` | A `mongod` binary is on the `PATH`, with no server behind it.     |
| `low-disk`       | Less than 5 GiB free under `/var/lib/mongo`.                      |
| `no-repo`        | `repo.percona.com` resolves to an address that refuses it.        |
| `port-busy`      | Something already listens on port 27017.                          |
| `db-auth`        | A MongoDB node whose saved MongoDB password is wrong.             |
| `db-down`        | A MongoDB node whose `mongod` stops answering after it registers. |

The install tests start MongoDB installs on the port-busy fault node and on empty install targets, one alone and three
Rocky Linux ones together; the fault install fails and one install is aborted, each rolling back, and `afterEach`
aborts any install a failed test left running. The successful installs clean up their targets with `docker exec` on
the container PMM Extensions reports as each node's executor host, so that container must run on the runner's Docker
host; they skip before installing when one does not. Operations has no uninstall yet, so a successful install test
removes the replica set's services from PMM, removes the install from each target (its MongoDB packages and
configuration, the mongod user and group and the default MongoDB directories), and rescans the targets until
Operations finds them empty again; `afterEach` does the same when the test stops early. The role tests create a Viewer and an
Editor user, sign in as each, and delete them again. The Settings test changes one scan setting and resets it, the
switch test turns Operations off and on again in PMM's settings, and the node removal test removes one empty target's
entry until a scan brings it back; each `afterEach` puts its change back through the API. These changes reach every other
Operations test, so keep `WORKERS` at 1.

PMM-T1482 (`@ia`) needs the `webhookd` container on the `pmm-qa` network beside PMM Server.
It sits behind the `webhookd` compose profile, so a plain `docker compose up -d` skips it;
start it by name from `e2e/`: `docker compose up -d --no-deps webhookd`.

The `@advisors` and `@advisor-scheduling` email tests read the mail PMM Server sends from the
`mailpit` container, which `docker compose up -d` starts with PMM Server; PMM Server sends to it
through its `GF_SMTP_*` variables. Open `http://localhost:8025` to see the messages.

`@advisor-scheduling` tests create schedules due in the next minute and wait for them, and they stop
and restart pmm-managed in the `pmm-server` container, so they run in their own CI job. Its tag must
not start with `@advisors`, which `--grep` would also match.

`@advisor-telemetry` tests start a second PMM Server, `pmm-server-advisor-telemetry` on port 460,
with debug telemetry every 15 s, and read the reports it logs as "Telemetry captured". It monitors the
`ps_pmm_*` container from `pmm-framework --database ps=8.4` twice, as two remote services.

`@server-telemetry` tests start their own PMM Server, `pmm-server-api-usage-telemetry` on port 461,
with debug telemetry every 15 s, and read the reports it logs as "Telemetry captured". They need no database.

`@advisor-databases` tests start their own `mysql:5.7`, `mongo:8.2` and `postgres:17` containers, plus MySQL 8.0 to
26.x, Percona Server 8.4 and 9.7 and MariaDB 10.11 and 11.8 containers for the replica Advisor test, on the
`pmm-qa` network and add them as remote services that PMM Server's own agent monitors. `mysql:5.7` has no
arm64 image, so their CI job runs on amd64 only. `@advisor-versions` tests do the same with pinned MySQL,
Percona Server, MariaDB, MongoDB and PostgreSQL images, in a CI job of their own that also runs on amd64 only.
That job also sets up `ps=8.0`, `psmdb=6.0` and `pgsql=14` with pmm-framework for PMM-T2622, which checks those agent-monitored services.

Tests of PMM Extensions apps and of Operations for MongoDB need PMM Server started with
[`docker-compose-extensions.yml`](./docker-compose-extensions.yml) beside `docker-compose.yml`. It adds the
`pmm-extensions` container and starts PMM Server with `PMM_ENABLE_EXTENSIONS=1`, `PMM_ENABLE_NOMAD=1`,
`PMM_PUBLIC_ADDRESS=pmm-server` and port 4647. Turn on Operations for MongoDB through the settings API, and
repeat the call until PMM says it is on: PMM refuses until it reaches PMM Extensions. `PMM_ENABLE_OM=1` in the
environment also turns it on, but any value there, `0` included, locks the setting: with `1` a test that
switches Operations off fails, and with `0` every Operations test skips. Left unset, it stays unset in the
container. The images are amd64 only. `PMM_EXTENSIONS_IMAGE` picks the PMM Extensions image (default
`percona/pmm-extensions:3`); keep it on PMM Server's version, or the app pages warn about the mismatch.
PMM Extensions forgets a removed service once two of its pulls of PMM's inventory miss it, and pulls by itself
every 15 minutes. The install tests ask for a pull each time they check that a replica set they removed is gone,
so the setup leaves that interval as it is.
PMM-T00032 presents the token PMM and PMM Extensions share. It derives it from the key in the `pmm-server` container, as
both of them do; set `EXTENSIONS_INTERNAL_TOKEN` when the deployment sets its own. It calls PMM Extensions directly at
`PMM_EXTENSIONS_URL` (default `http://127.0.0.1:9000`).

```bash
docker compose -f docker-compose.yml -f docker-compose-extensions.yml up -d
curl -sk -o /dev/null -w '%{http_code}\n' https://127.0.0.1/extensions/health   # 200 once it is up
until curl -sk --user "admin:${ADMIN_PASSWORD:-admin}" -X PUT -H 'Content-Type: application/json' \
  -d '{"enable_om": true}' https://127.0.0.1/v1/server/settings | jq -e .settings.om_enabled >/dev/null; do sleep 10; done
```

In CI, `qa-runner-e2e-tests-playwright.yml` does the same with its `enable_extensions`, `enable_mongodb_operations`
and `pmm_extensions_image` inputs. Without `pmm_extensions_image` it runs the PMM Extensions image of a
`percona/pmm-server` tag or a `perconalab/pmm-server` RC tag, and `percona/pmm-extensions:3` beside a dev or FB
server, which have no image of their own. It also maps `pmm-extensions` to `127.0.0.1` on the runner, so the
PMM Client the runner installs can fetch task scripts too, and with Operations for MongoDB on it installs
`python3-venv` there when a venv does not build, so that node's scans run. It turns Operations for MongoDB on
through the settings API, retrying for five minutes, and fails the job if PMM never turns it on. Monitored MongoDB nodes
that Operations for MongoDB can scan come from `pmm-framework --database psmdb,OPERATIONS=true`.

PMM Extensions pulls PMM's inventory every 15 minutes, so the nodes pmm-framework registers stay out of Operations
for MongoDB until its next pull. After pmm-framework, the runner asks for a pull
(`POST /extensions/api/apps/inventory/sync/`, which takes only a service account token), runs one sweep
(`POST /v1/om/inventory/runs:trigger`), and fails the job if a node with a MongoDB service is still not a host in
Operations for MongoDB. Do the same before a local run, or wait for the next pull.

## Running Tests

Run commands from `e2e/`.

| Goal                  | Command                                                |
| --------------------- | ------------------------------------------------------ |
| Run all tests         | `npx playwright test`                                  |
| Run one file          | `npx playwright test tests/<filename>.test.ts`         |
| Run one folder        | `npx playwright test tests/<folder>`                   |
| Run by test title     | `npx playwright test --grep "<test-title-or-id>"`      |
| Run by tag            | `npx playwright test --grep "@<tag>"`                  |
| Run by multiple tags  | `npx playwright test --grep "@<tag-1>\|@<tag-2>"`      |
| Run previous failures | `npx playwright test --last-failed`                    |
| Run headed            | `npx playwright test --headed`                         |
| Open UI mode          | `npx playwright test --ui`                             |
| Debug one file        | `npx playwright test tests/<filename>.test.ts --debug` |
| Record traces         | `npx playwright test --trace on`                       |
| View a trace          | `npx playwright show-trace <path-to-trace.zip>`        |
| Open HTML report      | `npx playwright show-report <report-folder>`           |

Runtime defaults:

- Browser project: `chromium`
- Test directory: `tests/`
- Test timeout: 10 minutes
- Global timeout: 30 minutes
- Fully parallel: `true`
- Workers: `WORKERS`, or `1`
- Retries: `2` in CI, `0` locally
- Viewport: `1920x1080`
- Headless: `true` unless `HEADLESS=false`
- Screenshots: only on failure
- Traces: retained on first failure

Use shared timeout values from `@helpers/timeouts`.

For test, page-object, fixture, and helper conventions, see [CONTRIBUTING.md](./CONTRIBUTING.md).

## Available Tags

<!-- E2E-TAGS-START -->

- `@advisor-databases`
- `@advisor-scheduling`
- `@advisor-telemetry`
- `@advisor-versions`
- `@advisors`
- `@alerting`
- `@ami-ovf-post-upgrade`
- `@ami-ovf-pre-upgrade`
- `@annotations`
- `@aws`
- `@bm-common`
- `@bm-locations`
- `@bm-mongo`
- `@bm-mysql`
- `@dashboards`
- `@disconnect`
- `@docker-configuration`
- `@downloads`
- `@dump`
- `@exporters`
- `@fb-alerting`
- `@fb-encryption`
- `@fb-instances`
- `@fb-settings`
- `@gcp`
- `@grafana-pr`
- `@gssapi-nightly`
- `@ha-argocd`
- `@ha-backup-restore`
- `@ia`
- `@image-renderer`
- `@instances`
- `@inventory`
- `@inventory-fb`
- `@lbac`
- `@max-length`
- `@menu`
- `@mongodb-exporter`
- `@mysql-rta`
- `@new-navigation`
- `@nightly`
- `@nomad`
- `@not-ui-pipeline`
- `@operations`
- `@os-dashboards`
- `@pbm-alerting`
- `@pbm-external`
- `@pbm-nightly`
- `@pdpgsql-pmm-integration`
- `@permissions-nightly`
- `@pgsm-pmm-integration`
- `@pgss-pmm-integration`
- `@pmm-ha`
- `@pmm-helm-mid-upgrade`
- `@pmm-helm-post-upgrade`
- `@pmm-helm-pre-upgrade`
- `@pmm-mongot-integration`
- `@pmm-pcsm-psmdb-integration`
- `@pmm-ps-integration`
- `@pmm-ps-pxc-haproxy-integration`
- `@pmm-ps-replica-integration`
- `@pmm-psmdb-arbiter-integration`
- `@pmm-psmdb-integration`
- `@pmm-psmdb-replica-integration`
- `@pmm-psmdb-sharding-integration`
- `@pmm-psmdb-slowop-integration`
- `@pmm-pxc-integration`
- `@pmm-server`
- `@pmm-upgrade`
- `@pmm-valkey-integration`
- `@post-release`
- `@post-server-upgrade`
- `@post-upgrade`
- `@postgresql-rta`
- `@pre-upgrade`
- `@pt-summary-nightly`
- `@qan`
- `@rbac`
- `@rta`
- `@server-telemetry`
- `@service-account`
- `@settings`
- `@ssl`
- `@ssl-mongo`
- `@ssl-mysql`
- `@ssl-postgres`
- `@ssl-remote`
- `@standalone`
- `@user-password`

<!-- E2E-TAGS-END -->

## Related Workspaces

- [CLI Tests](../cli/README.md) - focused `pmm-admin` CLI tests.
- [Package Tests](../package/README.md) - PMM client package install and upgrade validation.
- [QA Integration](../qa-integration/README.md) - database and PMM integration environment setup.

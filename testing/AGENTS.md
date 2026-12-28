# PMM-QA Development Guide for AI Agents

<!-- SINGLE ENTRY POINT for all AI coding assistants (Claude Code, Cursor, GitHub Copilot, etc.)
     Compatibility shim: CLAUDE.md
     Last reviewed: 2026-07 -->

## Maintaining This Document

This file is read by every AI agent at session start. **You are responsible for keeping it accurate.** After completing work, check whether any of these apply:

- Added, removed, or renamed a top-level directory or test suite
- Changed CI workflow naming conventions or entry points
- Changed shared environment variables or test-runner defaults

If any apply, update the relevant section of this file. Do **not** update for routine test additions or bug fixes that don't alter repo structure or conventions.

## How This Documentation Is Organized

This file is the **single authoritative entry point** for AI agents working with pmm-qa. It owns the product overview, repository map, and a consolidated per-suite quick-reference. Detailed suite docs live next to the suite's code (`README.md` / config file) — links are in the [Repository Map](#repository-map).

---

## Repository Overview

- **What**: the QA part of the PMM monorepo. Paths in this file are relative to `testing/`. It validates PMM Server + PMM Client across UI, CLI, infra provisioning, OS package install/upgrade, and Kubernetes helm-chart deployments.
- **Product source**: the rest of this repository plus companion `*_exporter` repos. A test for a product change goes in the same PR as the change. For PMM-side architecture, domain model (Node → Service → Agent) and conventions, refer to the [root AGENTS.md](../AGENTS.md).
- **Polyglot**: TypeScript + Playwright, Python + Ansible, Bash + BATS.
- **Suite isolation**: each suite has its own dependency manifest, lint config and runner — **do not assume conventions cross between suites** unless this document explicitly says so.

## Repository Map

Each test suite has its own dependency manifest, lint config and runner. **Read the linked docs before contributing.** Most suites assume `pmm-framework` (the bash CLI under [qa-integration/](qa-integration/)) has already provisioned the required PMM Client and DB containers on the `pmm-qa` Docker network.

| Directory | Purpose | Docs / entry point |
| ----------- | --------- | -------------------- |
| [cli/](cli/) | Playwright-runner CLI tests for `pmm-admin` (no browser) | [README.md](cli/README.md) · [playwright.config.ts](cli/playwright.config.ts) |
| [e2e/](e2e/) | Playwright UI e2e suite — all UI tests go here | [README.md](e2e/README.md) · [CONTRIBUTING.md](e2e/CONTRIBUTING.md) · [playwright.config.ts](e2e/playwright.config.ts) · [fixtures/pmmTest.ts](e2e/fixtures/pmmTest.ts) |
| [qa-integration/](qa-integration/) | `pmm-framework` (bash CLI) that provisions PMM Clients and monitored DBs on prebaked images on the `pmm-qa` Docker network | [pmm-framework/README.md](qa-integration/pmm_qa/pmm-framework/README.md) · [lib/config.sh](qa-integration/pmm_qa/pmm-framework/lib/config.sh) · [ARCHITECTURE.md](qa-integration/pmm_qa/pmm-framework/ARCHITECTURE.md) |
| [psmdb_pbm_auth/](psmdb_pbm_auth/) | Bats suites for PSMDB backup/restore through PMM and each authentication method, run by `qa-psmdb-pbm-full.yml` after pmm-framework sets up PSMDB | [README.md](psmdb_pbm_auth/README.md) |
| [package/](package/) | Ansible playbooks for OS-level pmm-client install + upgrade (deb/rpm/tarball, auth modes, custom path/port, GSSAPI) | [pmm3-client_integration.yml](package/pmm3-client_integration.yml) |
| [performance/](performance/) | Load tests on Linode: the daily upgrade under load and the manual client batches | [README.md](performance/README.md) |
| [k8s/](k8s/) | BATS helm-chart smoke + functional tests against a local Kubernetes cluster | [helm-test.bats](k8s/helm-test.bats) |
| [scripts/](scripts/) | Ad-hoc Python helpers for manual / CI debugging (not part of any suite), and the lint dispatcher | [agent_status.py](scripts/agent_status.py) · [check_upgrade.py](scripts/check_upgrade.py) · [lint/](scripts/lint/) |
| [.agents/](.agents/) | Agent workflow prompts and MCP configuration for LLM-assisted test development | [README.md](.agents/README.md) · [workflows/](.agents/workflows/) |
| Claude Code agents & skills | Test Runner, Investigator, FB Reporter, `qa-code-review`, the `@pmm-ai` Slack listener and their hooks and settings live in [percona/pmm-ai](https://github.com/percona/pmm-ai) (`plugins/pmm-qa`, `environment/`); CI loads the plugin from there | [AUTOMATIONS.md](https://github.com/percona/pmm-ai/blob/main/docs/AUTOMATIONS.md) |
| [.github/workflows/](../.github/workflows/) | GitHub Actions pipelines | See [CI / Pipelines](#ci--pipelines) below |

## Cross-Suite Architecture

```mermaid
flowchart LR
    subgraph Drivers["GitHub Actions"]
        ghaPw["qa-runner-e2e-tests-playwright.yml"]
        ghaCli["qa-runner-integration-cli-tests.yml"]
        ghaPkg["qa-package-tests-matrix.yml"]
        ghaHelm["qa-helm-tests.yml"]
        ghaNightly["qa-nightly-e2e-tests-matrix.yml"]
    end

    subgraph Setup["qa-integration"]
        framework["pmm-framework (bash)"]
    end

    subgraph Suites["Test suites"]
        e2e["e2e (Playwright)"]
        cli["cli (Playwright runner)"]
        pkg["package (Ansible)"]
        helm["k8s (BATS)"]
    end

    Setup --> Suites
    ghaPw --> e2e
    ghaCli --> cli
    ghaPkg --> pkg
    ghaHelm --> helm
    ghaNightly --> e2e
    Suites --> DUT["PMM Server + PMM Client (DUT)"]
```

`pmm-framework` (the bash CLI at [qa-integration/pmm_qa/pmm-framework/](qa-integration/pmm_qa/pmm-framework/)) is the common provisioning step for most CI jobs: it stands up PMM Client containers and monitored DBs on a shared Docker network named `pmm-qa`, then the respective UI / CLI suite runs against that environment.

## CI / Pipelines

All CI runs are GitHub Actions workflows under [.github/workflows/](../.github/workflows/) and start with `qa-`. Naming convention:

- `qa-runner-*.yml` — **reusable** workflow that runs one suite (drives e2e, cli, podman).
- `qa-fb-*.yml` — **feature-build** wrappers invoking a runner against a PR build.
- `qa-*-matrix*.yml` — matrix wrappers fanning a runner across versions/OS/arch.
- `qa-e2e-tests-matrix.yml` — the e2e suite. It does not run on pull requests: the nightly calls it, or start it by hand with your branch in `pmm_qa_branch`.
- `qa-nightly-e2e-tests-matrix.yml` — remote nightly E2E matrix (triggered by Jenkins after PMM Server is up).
- `qa-helm-tests.yml` — the only k8s entry point.
- `qa-lint.yml` — lint gate over `testing/` and the `qa-*` workflows (see [Linting](#linting) below).
- `qa-nightly-test-suite.yml` — every GitHub Actions suite in one dispatch, for a release candidate or for the dev build (see [External orchestration](#external-orchestration) below).
- `qa-perf-daily.yml` — upgrades PMM under load on Linode every night and compares CPU and memory; `qa-perf-server-up.yml` and `qa-perf-server-reap.yml` start one PMM Server for a manual load test and delete expired ones.
- `qa-pmm-version-getter.yml` — reusable version-discovery helper.
- `qa-build-package-test-images.yml` — builds the `package_tests` client images and publishes them to GHCR (daily, on a push to `main` touching `testing/package/docker/**`, or by hand from any branch).
- `qa-build-prebaked-images.yml` — builds the pmm-framework database images and publishes them to GHCR from `main` (nightly, on a push touching `images/**`, or by hand); PRs only build and check. A Dockerfile change reaches CI only after it merges. See [ARCHITECTURE.md](qa-integration/pmm_qa/pmm-framework/ARCHITECTURE.md).
- `qa-pdpgsql.yml`, `qa-proxysql.yml`, `qa-psmdb-pbm-full.yml` — database-specific integration workflows (e.g. PDPGSQL, PROXYSQL, PSMDB PBM).

To find the entry workflow for a suite, search `qa-runner-<suite>*.yml` in [.github/workflows/](../.github/workflows/).

### External orchestration

Only the performance run (`qa-perf-daily.yml`) is on a cron: `qa-nightly-test-suite.yml` carries every other suite that used to schedule itself, and the Jenkins nightly orchestrator (`pmm/v3/pmm3-nightly-orchestrator.groovy`, daily at 00:00) dispatches it against the dev build. A release candidate takes the same workflow with its `pmm_image_tag` set to the candidate's tag, e.g. `3.9.1-rc`.

Full Release-Candidate testing is **not** driven from this repo, and no longer has a pipeline of its own: [`pmm3-release-candidate.groovy`](https://github.com/Percona-Lab/jenkins-pipelines/blob/master/pmm/v3/pmm3-release-candidate.groovy) triggers the same nightly orchestrator, passing the candidate's server image, its AMI and its client tarballs. The orchestrator reads the `-rc` in the image tag and switches the package lanes to the `testing` repository and the candidate's own tarballs; every other lane is the one the nightly runs. `pmm3-rc-testing.groovy` was removed once it had nothing the orchestrator lacked.

## Linting

One gate, two entry points, the same commands: [.github/workflows/qa-lint.yml](../.github/workflows/qa-lint.yml) runs it over all QA files in CI, and the pmm-ai `PreToolUse` commit gate (`plugins/pmm-qa/hooks/pre-commit-lint-gate.sh` in percona/pmm-ai) runs it over the staged files before an agent's `git commit`. Both dispatch through [scripts/lint/lint-changed.sh](scripts/lint/lint-changed.sh), which picks the linter per file kind and lazily installs whatever is missing via [scripts/lint/install-linters.sh](scripts/lint/install-linters.sh) — the same installers the pmm-ai `SessionStart` hook runs eagerly.

| File kind | Command | Config |
| ----------- | --------- | -------- |
| `*.ts` | `npm run lint` in the owning workspace (eslint + `tsc --noEmit`) — `e2e` **needs Node 22** (`nvm use 22`) | `e2e/eslint.config.mjs`, `cli/.eslintrc.json` |
| `*.yml` / `*.yaml` | `yamllint --strict` | [.yamllint](.yamllint) |
| `.github/workflows/*` | `actionlint` (embedded shellcheck at default severity) | — |
| `*.sh` | `shellcheck -S warning` (every tracked script) | — |
| `*.py` | `ruff check` | [ruff.toml](ruff.toml) |
| `*.tf` | `terraform fmt -check -recursive` | — |
| `Dockerfile*` | `hadolint --failure-threshold error` | — |
| `docker-compose*.y*ml` | `docker compose config -q` | — |
| `*.groovy` | `npm-groovy-lint --failon error` | — |

No group covers `*.md`, so the dispatcher selects nothing for a docs-only diff and exits 0: that is "no gate covers this change", not a pass, and it is what such a change should say rather than "linter clean".

The linters do not model `set -u`/`set -e` **runtime** aborts either. `make syntax`, `shellcheck -x -S warning` and a full bats run all passed a trap that reads `${pids[index]}` on a subscript the startup loop had not reached, which bash 5.2 aborts with `pids[index]: unbound variable` — killing the trap before its `wait`, `rm -rf` and `exit 130`. An indexed-array read on a possibly-unset subscript needs the `:-` form, and a new error or cleanup path is *executed* (a throwaway probe script is enough) rather than reasoned about.

`.yamllint` runs `line-length` at **max 200** and `indentation` with `indent-sequences: whatever`; `trailing-spaces` is still off. 200 is where the repo's real ceiling sits: below it there is nothing left to fix, and every line above it is shell command text, so tightening the max means rewrapping provisioning commands rather than YAML. `indent-sequences: whatever` enforces mapping indentation — the kind that changes meaning — while leaving sequence style to the file, because the Ansible playbooks put `- name:` level with `tasks:` and normalising that would reindent every task block in the repo. Three block scalars carry a `# yamllint disable rule:line-length` region with the reason inline: their length lives inside a single-quoted command (or a systemd unit in a heredoc) that a backslash-newline cannot split. Keep the directive line itself bare — yamllint ignores a `disable` line that carries trailing prose.

actionlint's embedded shellcheck is on at its own default severity — info and style included — with no config file and no `SHELLCHECK_OPTS` narrowing. A `run:` block is shell, and the `.sh` files those blocks invoke are held to `-S warning`, so the inline shell is if anything checked harder than the scripts next to it. Five findings carry an inline `# shellcheck disable=SC2016` with the reason beside them, all `bash -c '...'` readiness polls where the inner shell must do the expanding and `%{http_code}` has to reach curl literally. Note that a `# shellcheck ...` line inside a `run:` block is script text, so directives work there — unlike yamllint, whose `disable-line` cannot reach inside a block scalar.

`ruff.toml` declares the rule set explicitly. `ruff check` with no config uses whatever `select` the installed ruff defaults to, and that default has widened between releases — so an unpinned ruff reports a different set of findings on CI than on your machine, which is exactly how the gate first went red. The declared set is `E4`/`E7`/`E9`/`F`, ruff's documented default and the set the baseline was measured against; `qa-lint.yml` logs `ruff --version` so a future drift is visible in the run. Widening the set is a deliberate change, not a config to loosen — see the note in `ruff.toml` for what a broader default currently reports.

The husky `pre-commit` hook covers the same ground for local checkouts, but it is opt-in: `npm run hooks` in `e2e/` points `core.hooksPath` at `testing/.husky`, which replaces any other hooks of the whole clone. Hence the `PreToolUse` gate.

**`e2e` lints only on Node 22**, which is what `qa-lint.yml` sets; its `eslint-plugin-unicorn@^74` declares `node >=22`. On Node 20 `npm run lint` there never reaches a file: eslint aborts importing that plugin (`TypeError: mapTypes.union is not a function`), and past that the `stylish` formatter aborts on `util.styleText`. The `cli` workspace is on eslint 8 and sets no such floor. Since `lint-changed.sh` runs the owning workspace's command for any staged `.ts`, a Node 20 checkout fails the commit gate on an `e2e` file regardless of the diff. A crash at config load is not a clean diff, and it is never a reason to edit `eslint.config.mjs`.

### Why not a bundled linter action

[super-linter](https://github.com/super-linter/super-linter) has been evaluated
twice and declined both times; the reasoning, so it does not need re-deriving:

- **It cannot serve the commit gate.** It runs locally only as
  `docker run` over the whole workspace, and the image is 1.34 GB (slim) to
  1.81 GB. Per-commit that is unusable, so the gate would still need
  `install-linters.sh` and `lint-changed.sh` — and CI would then hold a second
  copy of the linter mapping, which is the duplication `qa-lint.yml` was collapsed
  to 55 lines to remove.
- **It does not remove the configs.** `.yamllint` and `ruff.toml`
  are decisions about *these* tests, not wiring, and
  super-linter reads the same files. Dropping them for its defaults means
  roughly 5300 findings — 2502 from yamllint alone at `line-length: 80`.
- **It does not remove the maintenance either.** Its upgrade guide removes
  linters and variables between majors (16 variables in v7→v8), renames default
  config filenames, and has added linters in a *minor* bump (v8.1→8.2 added the
  Ruff formatter and Biome, with documented conflicts). That is the same drift
  class as the unpinned ruff above, with more tools behind one tag.
- **It drops three checks we run:** `tsc --noEmit` (it type-checks via eslint
  only), `docker compose config -q` over the 11 compose files, and the
  workspace-aware `npm run lint` that resolves each workspace's own plugins.

The tools it would have brought that are worth having were taken directly
instead: pinned checksums on the downloaded binaries, and a pinned ruff.
`zizmor` (workflow-security auditing, which would have caught the
`persist-credentials` issue in `qa-lint.yml`) is still an open candidate — it is a
single small binary, unlike the image.

## Playwright E2E Suite (`e2e/`)

All UI tests live here. See [e2e/README.md](e2e/README.md) for full setup and run instructions.

### Configuration highlights

- **Config**: [e2e/playwright.config.ts](e2e/playwright.config.ts)
- **Base URL**: `PMM_UI_URL` env var (default `http://localhost/`)
- **Browser**: Chromium only
- **Workers**: `WORKERS` env var (default `1`; CI workflows also default to `1`)
- **Retries**: `2` in CI, `0` locally
- **Reporters**: list + HTML + JSON (CI keeps the JSON report as `test-results-*` artifacts for the Tests page)
- **Fixtures**: use `pmmTest` from `@fixtures/pmmTest` — not raw `test` from `@playwright/test`

### Test areas (`e2e/tests/`)

| Area | Path | Notes |
| ------ | ------ | ------- |
| Access control | `accessControl/` | LBAC and permissions |
| Alerting | `api/alerting/` | Alerting permissions API |
| Dashboards | `dashboards/` | MySQL, Valkey, image renderer |
| Docker config | `dockerConfiguration/` | ClickHouse, srv folder |
| HA settings | `ha/` | High-availability settings |
| Inventory | `inventory/` | Nodes, services, agents |
| Navigation | `navigation.test.ts` | New navigation |
| QAN | `qan/` | RTA, stored metrics |
| Post-release | `postRelease.test.ts` | GA validation (`@post-release`) |
| Standalone | `standalone/` | Screenshot capture utilities |

### Page Object Model

Tests use class-based page objects in `e2e/pages/`:

- Page classes encapsulate selectors and actions
- Locators use `data-testid` attributes where available
- Path aliases: `@pages/*`, `@helpers/*`, `@fixtures/*` (via `tsconfig.json`)
- For POM conventions, see [e2e/CONTRIBUTING.md](e2e/CONTRIBUTING.md) and [.agents/workflows/pomRules.md](.agents/workflows/pomRules.md)

### Test titles and test IDs

Every test title starts with its test ID. Version gates (`helpers/versionGates.ts`), quarantine and the nightly report find a test by this ID.
No reporter posts Playwright results to Zephyr.

| Test covers | Title |
| --- | --- |
| One ID | `PMM-T2087 - Verify description @tag` |
| Several IDs | `PMM-T948 + PMM-T947 - Verify A, Verify B @tag` |

- Keep both separators exactly: the IDs end at ` - ` and are joined by ` + `, so they can be parsed back out of the title.
- A test that automates an existing Zephyr case uses that case's key.
- Any other new test takes the next ID from `scripts/next_test_id.sh` (`PMM-T00003`, `PMM-T00004`, …). Do not create a Zephyr case only to get a key.
  These IDs start with `PMM-T0`, and a Zephyr key never does, so the two never clash.
- Lint fails when two test titles carry the same `PMM-T0` ID. After a rebase onto `main`, run the script again and take the ID it prints.
- When an existing test already covers the same steps, add the ID to that test's title with ` + ` instead of writing a second test.

### Test tags

Tests are filtered by tags in titles or annotations. CI workflows use `--grep @tag` for selective runs. Common tags: `@dashboards`, `@qan`, `@inventory`, `@settings`, `@rta`, `@post-release`, `@ha-settings`, `@docker-configuration`, `@nightly`. Full list in [e2e/README.md](e2e/README.md).

### Running locally

```bash
cd e2e
npm ci
npx playwright install-deps chromium
npx playwright install chromium
docker compose up -d   # optional: local PMM Server
npx playwright test
npx playwright test --grep @inventory
```

## Helm / Kubernetes Tests (`k8s/`)

- **Framework**: [Bats](https://github.com/bats-core/bats-core) (Bash Automated Testing System)
- **Target**: PMM Helm chart on minikube
- **Helpers**: `pmm_helper.sh`, `k8s_helper.sh` for cluster and PMM operations
- **CI**: [.github/workflows/qa-helm-tests.yml](../.github/workflows/qa-helm-tests.yml)

## Patterns and Conventions

Agents working here capture reusable lessons with the `skill-gardener` skill; lessons, targets and the weekly Publish PR all live in [percona/pmm-ai](https://github.com/percona/pmm-ai) (`plugins/pmm-qa/skills/skill-gardener`).

### Do

- Use the **Page Object Model** for Playwright browser tests — put selectors and actions in `pages/`
- Use **`data-testid`** locators (stable, not CSS-class dependent)
- Tag tests for CI filtering (`@inventory`, `@dashboards`, `@qan`, etc.)
- Make tests **idempotent** — clean up created resources
- Use `e2e/api/` helpers for test setup/teardown via REST API
- Use path aliases (`@pages/`, `@helpers/`) in imports
- Use Playwright's `test.step()` for readable test structure — a **value-returning** `const x = await pmmTest.step(...)` needs expression statements as neighbours: `@stylistic/padding-line-between-statements` in `e2e/eslint.config.mjs` forbids a blank line between adjacent `const`s while requiring one around block-like statements, so placing one next to another `const` is unsatisfiable and `--fix` answers with `ESLintCircularFixesWarning`
- Read suite-specific docs before contributing to `cli/` or `package/`
- Validating **your own** unmerged script against a live environment: run it from the PR ref, never a working-tree path — `git show origin/<branch>:<path> >/tmp/x.sh` — then fingerprint what actually executed (grep a token unique to the new code) and confirm its result against a raw ground-truth listing. A dry run of a reaper from a checkout sitting on `main` reported `volumes=0`; the PR's own code found 64, against 66 orphans the raw API listing confirmed. The same rule covers anything deployed: verify the deployed artifact's *content*, not a diff against a checkout that may itself be stale. This is for code you are the author of — **reviewing** someone's PR never runs its tooling (`qa-code-review` section 1); inspect it instead
- Write a skill or agent that wraps an **external CLI against the installed binary** — install the version CI actually pins and read `--help` for the real subcommand tree before documenting a single command
- Set **both** git identity fields on a fresh worktree before committing — `git -C "$WT" config user.name` and `git -C "$WT" config user.email`, copied from the repo's previous commit by the same author. A single `-c user.name=…` override leaves the container's default email on the commit, and the amend and force-push that would fix it are denied as destructive, so the PR carries the mismatch

### Don't

- Don't use CSS class selectors for Grafana elements (they change across versions)
- Don't hardcode PMM Server URLs — use `PMM_UI_URL` env var
- Don't hardcode admin passwords — use `ADMIN_PASSWORD` env var (default `admin`)
- Don't skip cleanup — CI runs accumulate state across tests
- Don't write a command into a skill or agent on someone else's say-so — vendor docs or a reviewer's suggestion alike; run it in the environment that file targets first. Vendor docs may describe an unreleased, renamed or separately-packaged tool whose commands the installed one doesn't have, and a reviewer's suggestion is a hypothesis until it runs: two on #1274 were unworkable in this environment and only execution showed it. Where it can't be run or authenticated while authoring, mark command names and flags verified but output field names **unverified**, with an instruction to print one payload and correct them on the first real run, rather than inventing plausible keys — the next session reads an unverified command as confirmed, which is worse than an acknowledged gap

## Environment Variables

| Variable | Default | Purpose |
| ---------- | --------- | --------- |
| `PMM_UI_URL` | `http://localhost/` | PMM Server URL |
| `ADMIN_PASSWORD` | `admin` | Grafana/PMM admin password |
| `WORKERS` | `1` | Playwright parallel workers |
| `HEADLESS` | `true` | Browser visibility (`false` for headed) |
| `DOCKER_VERSION` | `perconalab/pmm-server:3-dev-latest` | PMM Server Docker image (local compose) |
| `PMM_SERVER_LATEST` | — | Required for `@post-release` tests |

## Key Files to Reference

- [e2e/playwright.config.ts](e2e/playwright.config.ts) — Playwright configuration
- [e2e/fixtures/pmmTest.ts](e2e/fixtures/pmmTest.ts) — shared test fixtures
- [e2e/docker-compose.yml](e2e/docker-compose.yml) — local PMM Server environment
- [k8s/helm-test.bats](k8s/helm-test.bats) — Helm chart test suite
- [.github/workflows/qa-runner-e2e-tests-playwright.yml](../.github/workflows/qa-runner-e2e-tests-playwright.yml) — reusable Playwright CI runner
- [.agents/README.md](.agents/README.md) — LLM workflow prompts and MCP config

## House style (applies to QA work: sessions, agents and routines)

This section is the single global lever for cross-cutting preferences — it loads whenever a session touches `testing/`. To change how PMM QA agents write code or behave, edit **here**, not each agent/routine file.

- **Minimal comments.** Write code that reads like the surrounding file. Only comment the non-obvious — a tricky invariant, a workaround with a reason, a public API contract. Do not narrate what the code plainly says, and do not add header/section banners. Match the comment density already present in the file you are editing.
- **A local tooling workaround never mutates a tracked file.** Copy it to the scratch directory, patch the copy, and point the tool at it (`--config`, `--project`, …) — editing a tracked lint or build config in place changes what everyone else runs. When the config resolves paths **relatively** (`./codeceptConfigHelper`, `./tests/helper/hooks.js`), a scratch-directory copy cannot load: put the patched copy beside the original under an untracked name and pass it with the tool's own config flag. Either way the tracked file stays untouched.
- **Address a directory by its literal absolute path.** `cd "$VAR"` guarded only by `||` is forbidden: an unset variable makes `cd ""` a successful no-op, so the fallback never runs and the command executes in whatever directory the harness reset to — that is how `npm init` and downloaded CI artifacts landed in the tracked checkout. `mkdir -p` an absolute scratch subdir and `cd <literal path> || exit 1`, confirming `pwd`, before any file-creating or package-manager command.
- **Capture a command's own exit status; never read it through a pipe.** `out=$(cmd 2>&1); rc=$?`, then branch on `$rc`. A retry loop written as `if git push … 2>&1 | tail -3; then break; fi` tests `tail`, which exits 0 on the first failure and reports a push that never landed; `cmd | head -4; echo "rc=$?"` measures `head` the same way.
- **A scripted multi-line replacement anchors on unique start and end strings**, asserting each is present and unambiguous — never on a `sed -n 'A,Bp'` line-range snapshot, which ends mid-block and leaves a duplicated tail. Run the file's own syntax check (`bash -n`, `node --check`, …) immediately afterwards.
- **Read a third-party action's or library's own inputs before hand-rolling behaviour inside it.** Retry, pagination, auth, logging and timeout are usually already parameters — `actions/github-script` takes `retries`, which collapsed a 93-line hand-written backoff into one line per step. For a pinned ref, `curl raw.githubusercontent.com/<owner>/<repo>/<ref>/action.yml` reads them without guessing.
- **Re-read a copied comment against the file it lands in.** The same block applied to three files carried one justification that was true in one of them and plainly false in the other two. A comment rewritten in response to review gets re-checked for the same defect, not reworded around it.
- **Kill by pid, not by pattern.** `pkill -f <pattern>` matches your own command line, so it kills the calling shell and takes the rest of the compound command with it. `pgrep` first, then `kill -9 <pid>`.
- **Never run a hook by hand as a check.** The harness invokes it with a JSON payload on stdin, so a manual run reads `/dev/null`, reports success having linted nothing, or hangs on stdin. Call the underlying tool instead (`scripts/lint/lint-changed.sh <files>`) and let the gate fire on `git commit`.
- **Poll a harness background task on its exit marker**, `[exited with code`, as well as on any content string — and prefer the completion notification the harness delivers on its own to an interval poll of the output file. A loop matching only content ran twenty 30-second iterations after the work had already finished.
- **Only a 🔵 review finding is optional.** Fix a valid 🟡 or 🔴 one before resolving its thread, not in a later push; reply to a wrong one with the reason.

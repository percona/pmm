# PMM Development Guide for AI Agents

## About these guides

This file is the source of truth for AI agents working anywhere in the repo; each component also has its own guide. Human contributors start at [`CONTRIBUTING.md`](CONTRIBUTING.md) and [`dev/docs/process/`](dev/docs/process/).

If an `AGENTS.local.md` (repo root) or `~/AGENTS.local.md` (home) is present, read it at session start too — it holds machine-specific paths (gitignored). **Never put secrets there**; keep credentials in environment variables or a secret store.

### Component Guides

Read the guide for the component you are changing before planning or editing:

| Component | Guide | Scope |
|-----------|-------|-------|
| **pmm-managed** (server backend) | [managed/AGENTS.md](managed/AGENTS.md) | `managed/**` |
| **pmm-agent** (client agent) | [agent/AGENTS.md](agent/AGENTS.md) | `agent/**` |
| **pmm-admin** (CLI) | [admin/AGENTS.md](admin/AGENTS.md) | `admin/**` |
| **APIs** (protobuf definitions) | [api/AGENTS.md](api/AGENTS.md) | `api/**` |
| **qan-api2** (query analytics) | [qan-api2/AGENTS.md](qan-api2/AGENTS.md) | `qan-api2/**` |
| **vmproxy** (VictoriaMetrics proxy) | [vmproxy/AGENTS.md](vmproxy/AGENTS.md) | `vmproxy/**` |
| **UI** (React frontend) | [ui/AGENTS.md](ui/AGENTS.md) | `ui/**` |
| **Dashboards** (Grafana dashboard definitions) | [dashboards/dashboards/AGENTS.md](dashboards/dashboards/AGENTS.md) | `dashboards/dashboards/**` |
| **QAN App** (Grafana plugin & QAN panel) | [dashboards/pmm-app/AGENTS.md](dashboards/pmm-app/AGENTS.md) | `dashboards/pmm-app/**` |
| **API Tests** (integration tests) | [api-tests/AGENTS.md](api-tests/AGENTS.md) | `api-tests/**` |
| **Build & Packaging** | [build/AGENTS.md](build/AGENTS.md) | `build/**` |
| **Documentation** (user docs & release notes) | [documentation/AGENTS.md](documentation/AGENTS.md) | `documentation/**` |

A component guide covers only what is specific to its area. Global conventions — Go style, error handling, logging, testing, code generation — live in [Global Development Conventions](#global-development-conventions) and are deliberately **not** repeated in component guides: both files load together, so a restated rule costs context twice and creates a second place to forget to update it. When adding a rule, put it in the most specific guide — or guides, where a rule genuinely applies to more than one component but not to all — that covers it, and nowhere else. The one intentional exception is [PMM-specific choices](#pmm-specific-choices-agents-often-get-wrong), a short curated list of pitfalls that repeats a handful of rules on purpose.

### Maintaining these guides

Keep them accurate. Update this file, and the matching component guide, when you:

- Add, remove, or rename a top-level directory or component
- Add or remove a component `AGENTS.md` — every directory with one also carries a `CLAUDE.md` whose only line is `@AGENTS.md`; add or remove both together. The exception is `ui/packages/peak-ui`: its `AGENTS.md` is the consumer guide published to npm, so its `CLAUDE.md` imports the contributor guide, `CONTRIBUTING.md`
- Change the tech stack, the build targets in `Makefile` / `Makefile.include`, global conventions, architecture or data flow, or the development environment (`docker-compose*.yml`, `.devcontainer/`)

Don't update them for routine code changes. This file summarizes and links the process docs; copy a rule here only when agents routinely get it wrong.

---

## How AI agents should work in this repo

Do not assume PMM-specific behavior from general knowledge — verify it against these guides and the code. Skim [Product Overview](#product-overview) and below when you need context.

### Workflow

1. Identify the components your change touches and read their `AGENTS.md` before planning or editing.
2. Keep diffs minimal and focused; match surrounding style and patterns.
3. Test and lint every area you touched ([Verifying a change](#verifying-a-change)).
4. Check the [Definition of Done](#definition-of-done) before calling the work complete.

### Specs, plans and decisions

Specs, implementation plans and ADRs live in [Percona-Lab/pmm-specs](https://github.com/Percona-Lab/pmm-specs), not in this repo, one folder per epic or ticket: `tickets/<JIRA-KEY>-<short-name>/`.

- **Before working on a ticket**, look for its folder or its epic's and follow it.
- **To create one** (epics, larger or cross-component changes only), follow [pmm-specs `AGENTS.md`](https://github.com/Percona-Lab/pmm-specs/blob/main/AGENTS.md) and open a PR there. This overrides tool defaults such as `docs/superpowers/`.

---

## PMM-specific choices (agents often get wrong)

These differ from generic Go/React advice. Match **surrounding code** in the file you edit; when in doubt, follow the component guide.

- **DB (managed):** reform only — never gorm or other ORMs ([`managed/AGENTS.md`](managed/AGENTS.md))
- **DB migrations (managed):** no column `DEFAULT`s, even though older migrations in `managed/models/database.go` have them; backfill a new `NOT NULL` column with a `DEFAULT`, then `DROP DEFAULT` in the same migration ([`managed/AGENTS.md`](managed/AGENTS.md))
- **Unit tests (managed):** `go-sqlmock` by default — use `testdb.Open` only when migrations or fixtures are what you're testing ([`managed/AGENTS.md`](managed/AGENTS.md))
- **API errors (Go):** `status.Error()` with gRPC codes — not ad-hoc HTTP errors in service layers
- **Logging (Go):** `logrus` with `*logrus.Entry` and structured fields — not `fmt.Printf`
- **Mocks (Go):** small interfaces in `deps.go` + mockery — not hand-rolled fakes for every dependency
- **UI server state:** TanStack Query hooks in `ui/apps/pmm/src/hooks/api/` — not `useEffect` + `fetch` in components ([`ui/AGENTS.md`](ui/AGENTS.md))
- **UI client state:** React Context for auth/settings — not Redux or another global store
- **UI components:** MUI + `@percona/peak-ui`, theme-aware `sx` — not ad-hoc CSS
- **UI tables:** peak-ui `Table` + column filters, with URL state from `useTableUrlState` in `apps/pmm` or peak-ui's `usePerconaTableUrlState` in the plugin packages — not raw MRT tables or hand-rolled URL parameters ([`ui/AGENTS.md`](ui/AGENTS.md#tables))
- **UI wire format:** camelCase in TypeScript; JSON on the wire is snake_case (`axios-case-converter` in `ui/apps/pmm/src/api/api.ts`)
- **Generated code:** edit `.proto` / reform models / interfaces — run `make gen`; never hand-edit `*.pb.go`, `*_reform.go`, swagger clients

Mechanical style (imports, formatting, lint rules) is enforced by the linters in [Verifying a change](#verifying-a-change) and by CI.

---

## Verifying a change

PMM has three test layers ([`CONTRIBUTING.md`](CONTRIBUTING.md)): unit, API integration, and e2e (in [pmm-qa](https://github.com/percona/pmm-qa)). For **every** area you touched, run the smallest tests that cover the change and the linter CI runs for that area; fix errors, not just warnings, unless CI allows them.

The Go linter is `bin/golangci-lint`, pinned to the version CI uses. Install it with **`make init`** — do not install golangci-lint another way, since a different build reports different findings than CI.

| If you changed… | Test | Lint |
|-----------------|------|------|
| Go (`managed/`, `agent/`, `admin/`, `qan-api2/`, `vmproxy/`, shared packages) | `go test ./path/to/pkg/...` or `make test` in that component directory; `make test-common` from the repo root for shared/API packages | `bin/golangci-lint run --new-from-rev=$(git merge-base origin/main HEAD) ./path/to/pkg/...` for each changed package (CI fails only on changed lines); `go tool go-sumtype ./...`; `make format`; `go mod tidy`; `make check-license` if you added files |
| `.proto`, reform models, or mocked interfaces | As for Go; update handlers in `managed/` and UI hooks if user-facing | `make gen`, then `make check` (`buf lint`, `golangci-lint`, `go-sumtype`) |
| `managed/models` or DB schema/migrations | Unit tests in `managed/`; use `testdb.Open` only when fixtures or migrations matter ([`managed/AGENTS.md`](managed/AGENTS.md)) | As for Go |
| REST behavior end-to-end | `make env-up`, then `make env-root TARGET=run-managed-ci` (or the `run-*-ci` target for the service you changed), then `make api-test` ([`api-tests/AGENTS.md`](api-tests/AGENTS.md)) | — |
| UI (anything under `ui/`) | `cd ui && make test` | `cd ui && make lint && make format-check && make check-types` (oxlint, oxfmt and `tsc`; same as CI `ui.yml`) |
| Grafana dashboard JSON (`dashboards/dashboards/`) | — | `python3 dashboards/misc/cleanup-dash.py --check-only <file>`, or without `--check-only` to fix; CI enforces it in `dashboards.yml` ([`dashboards/dashboards/AGENTS.md`](dashboards/dashboards/AGENTS.md)) |
| `dashboards/misc/cleanup-dash.py`, `dashboards/misc/test_*.py` | `python3 -m unittest discover -s dashboards/misc -p 'test_*.py'` from the repo root; the other scripts in `dashboards/misc/` have no automated coverage | — |
| Grafana plugin / QAN app (`dashboards/pmm-app`) | `cd dashboards/pmm-app && yarn test:ci` | `cd dashboards/pmm-app && yarn lint:check` (and `yarn typecheck` if TypeScript changed) |
| User documentation (`documentation/`) | `make doc-build-preview` and read the rendered page ([`documentation/AGENTS.md`](documentation/AGENTS.md)) | CI runs `linkspector` on every docs PR |

---

## Change impact recipes

Recurring tasks — follow in order before opening a PR.

### Adding a REST API endpoint

1. Edit `api/<domain>/v1/*.proto` (HTTP annotations, validation rules).
2. Run `make gen`.
3. Implement handler/service logic in `managed/services/<domain>/`.
4. Add or extend tests in `api-tests/<domain>/`.
5. If UI-facing: add API module in `ui/apps/pmm/src/api/` and TanStack Query hooks in `ui/apps/pmm/src/hooks/api/`.
6. If public API docs change: update [`documentation/api/`](documentation/api/) (PR template checkbox).

> Keep proto changes additive — `buf breaking` runs in CI (see [Backward compatibility](#backward-compatibility)).

### Adding a DB table or migration

1. Add a versioned migration in `managed/models/database.go`.
2. Add or update the reform model; run `//go:generate` or `make gen`.
3. Add CRUD helpers in `*_helpers.go` or `*_crud.go` as surrounding code does.
4. Prefer `go-sqlmock` for unit tests; use `testdb.Open` when SQL/migration behavior must be verified.

> Migrations are forward-only — never edit or reorder one that has shipped (see [Backward compatibility](#backward-compatibility)).

### Adding a UI page or settings section

1. Read [`ui/AGENTS.md`](ui/AGENTS.md).
2. Add route in `ui/apps/pmm/src/router.tsx` if needed.
3. API functions in `ui/apps/pmm/src/api/`; TanStack Query hooks in `ui/apps/pmm/src/hooks/api/`.
4. Co-locate Vitest tests (`*.test.ts` / `*.test.tsx`).
5. Before opening a PR, run the UI row of [Verifying a change](#verifying-a-change).
6. JSON on the wire is **snake_case** (`axios-case-converter`); TypeScript uses **camelCase**.

---

## Definition of Done

Before calling a change complete, verify every item that applies — never report done on a check you didn't run:

- [ ] Builds (component build or `make release`) and, when you can exercise it, the app runs.
- [ ] Tests and linters pass for **every** area you touched ([Verifying a change](#verifying-a-change)); new behavior has new/updated tests.
- [ ] Ran `make gen` if you changed `.proto`, reform models, or mocked interfaces.
- [ ] New source files carry the license header (`make check-license`); no secrets, credentials, or stray `fmt.Printf`/debug prints in the diff.
- [ ] Commits use `PMM-XXXX Short summary` and are signed off (`git commit -s`).
- [ ] Updated `AGENTS.md`/component guide **only** if structure, conventions, or workflows changed.

If a change is architecturally significant or spans multiple components, propose a short plan before mass-editing. Never delete or weaken tests just to make them pass, and don't invent APIs or fields — check the proto/generated code.

For any **user-visible** change (metric, dashboard, API, exporter, UI), unit tests are **not** enough: run PMM on a live server, reproduce the issue, deploy the fix, and verify with evidence — dashboards, metrics/API, and logs, across the supported version matrix. Full procedure (run/iterate loop, registering test databases, the evidence protocol): [`dev/docs/process/running-and-verifying-locally.md`](dev/docs/process/running-and-verifying-locally.md).

---

## Git and pull request checklist

Full rules: [`dev/docs/process/GIT_AND_GITHUB.md`](dev/docs/process/GIT_AND_GITHUB.md). PMM uses its own convention — **not Conventional Commits**. Commit and PR titles are `PMM-XXXX Short summary` (Jira key prefix, summary ≤50 chars, final period optional); do **not** use `type(scope):` prefixes.

| Item | Rule |
|------|------|
| Branch name | `PMM-1234-short-description` — start with `PMM-XXXX`; lowercase, dashes, always a short description |
| Commit title | `PMM-XXXX Short summary` — Jira key prefix, ≤50 chars, imperative; final period optional. No `type(scope):` |
| Commit body | Blank line after the title, then an optional description wrapped at 72 chars |
| PR title | Same `PMM-XXXX Short summary` format (squash merge uses the PR title) |
| Ticket | `PMM-XXXX` is required as the title prefix (and in the branch name) |
| Sign-off | Sign commits with `git commit -s` (adds a `Signed-off-by` trailer — DCO convention; most PMM commits carry it) |
| Review fixes | New commit per round — do not amend and force-push; never force-push `main` |
| Merge | Squash and merge on GitHub |
| PR body | What/why, Feature Build link for features/fixes/improvements ([`.github/pull_request_template.md`](.github/pull_request_template.md)), link related PRs; update it when review changes the behavior it describes |
| API changes | Check API docs updated if endpoints changed |
| Before review | Tests and linters pass for every area touched ([Verifying a change](#verifying-a-change)) |

### Handling review comments (incl. bots like CodeRabbit)

- **Bot findings are claims to verify, not facts.** Check each against the actual code/tooling before acting — CodeRabbit mixes correct catches with false positives. Fix the real ones (state what you verified), skip the rest with a brief reason, and keep changes minimal.
- **Fetching them:**
  - With `gh` (local): add `--paginate` for all pages — `gh api --paginate repos/percona/pmm/pulls/<N>/comments` (inline) and `.../issues/<N>/comments` (top-level), or `gh pr view <N> --comments`.
  - **No `gh` (Claude Code web / sandboxes):** the unauthenticated limit is 60/hour, so don't loop — `curl -s 'https://api.github.com/repos/percona/pmm/pulls/<N>/comments?per_page=100'` gets up to 100 **inline** comments in one call (top-level ones live at `issues/<N>/comments`); for the complete thread use `WebFetch` on the PR URL.

---

## User documentation

User-facing docs are Markdown under [`documentation/docs/`](documentation/docs/). The rules for writing them — voice, page structure, Markdown conventions, release-note entries — are in [`documentation/AGENTS.md`](documentation/AGENTS.md); read it before editing anything under `documentation/`. It links out to [`WRITERS-NOTES.md`](documentation/WRITERS-NOTES.md) (admonition colours, icons, symbols) and [`documentation/CONTRIBUTING.md`](documentation/CONTRIBUTING.md) (contributor workflow + local preview) for the parts those files own. MkDocs config lives in [`documentation/`](documentation/); this is separate from the developer process docs in [`dev/docs/process/`](dev/docs/process/).

Documentation is published from the release branch of the latest GA version, not from `main`, so docs merged with an unreleased feature are not published until it ships. When you write the code for a user-facing feature or fix, write or update its docs in the same PR and add its ticket to `documentation/docs/release-notes/next.md`, or, for a fix for a version in RC, to that version's `X.Y.Z.md` ([Release notes](documentation/AGENTS.md#release-notes)). A separate documentation PR is for filling gaps in the docs and for ad-hoc fixes. A fix to the live docs merges to `main` with the `doc-hotfix` label, which copies it to that release branch; a docs fix for a version in RC is cherry-picked like code, without the label ([Publishing](documentation/AGENTS.md#publishing)).

---

## Feature areas

Some areas span multiple directories. When working on them, read **both** the component guide and the paths below.

| Area | Backend | UI | Notes |
|------|---------|-----|-------|
| **PMM Assistant** | `managed/services/adre/` | `ui/apps/pmm/src/pages/adre/`, `components/adre/` | HolmesGPT integration, chat, usage. User-facing name is "PMM Assistant" / "Assistant"; `adre` stays only in code, API paths and env vars |
| **Investigations** | `managed/services/investigations/` | `ui/apps/pmm/src/pages/investigations/` | AI investigation workflows |
| **Native QAN** | `qan-api2/` (existing `/v1/qan/*`) | `ui/apps/pmm/src/pages/qan/` | Native Query Analytics UI at `/pmm-ui/qan` (flag: `nativeQanEnabled`) |
| **OTEL** | `managed/otel/`, `dev/otel/` | Settings → OTEL tab | Log collectors, parser presets |
| **Logs** | `api/logs/v1/`, `managed/services/logs/` | `ui/apps/pmm/src/pages/logs/` | Logs page and API over ClickHouse `otel.logs` (`/v1/logs:*`); see `dev/otel/README.md` |

---

## Product Overview

Percona Monitoring and Management (PMM) is an open-source database monitoring solution for MySQL, MongoDB, PostgreSQL, ProxySQL, HAProxy, Valkey, and cloud databases (AWS RDS, Azure). It uses a **client-server architecture** where lightweight agents on monitored hosts collect metrics and query analytics data, sending them to a central server for storage, alerting, and visualization.

This is a **monorepository** containing multiple PMM components, APIs, documentation, and build scripts. Every backend component is written in Go; the UI is TypeScript/React.

## Architecture and Data Flow

### Metrics Pipeline

```
Exporters (node, mysqld, mongodb, postgres, proxysql, valkey, rds, azure)
  → VMAgent (scrapes exporters)
    → VictoriaMetrics (time-series storage on PMM Server)
      → Grafana (visualization)
      → VMAlert → Alertmanager (alerting)
```

### Query Analytics (QAN) Pipeline

```
QAN Agents (built into pmm-agent: perfschema, slowlog, pg_stat_statements, pg_stat_monitor, MongoDB profiler/log)
  → pmm-managed (gRPC receiver)
    → qan-api2 (gRPC collector)
      → ClickHouse (query analytics storage)
        → PMM UI / Grafana (visualization)
```

### Agent Communication

```
pmm-agent ←→ pmm-managed (bidirectional gRPC stream)
  - Server sends: SetStateRequest, StartAction, StartJob, Ping
  - Agent sends: StateChanged, QanCollect, ActionResult, JobResult, Pong
```

### Backup Pipeline

```
pmm-managed (orchestrator)
  → pmm-agent jobs (PBM for MongoDB, xtrabackup/xbcloud for MySQL)
    → S3/MinIO/local storage
```

## Domain Model

The core inventory model is **Node → Service → Agent**:

- **Node**: a physical or virtual host (generic, container, remote, RDS, Azure)
- **Service**: a database or application running on a node (MySQL, MongoDB, PostgreSQL, ProxySQL, HAProxy, Valkey, external)
- **Agent**: a monitoring agent associated with a node or service (pmm-agent, exporters, QAN agents, VMAgent)

Relationships:
- A Node has many Services
- A Service belongs to one Node
- An Agent runs on a Node (`runs_on_node_id`) and optionally monitors a Service (`service_id`)
- A child Agent belongs to a parent PMM Agent (`pmm_agent_id`)

Full schema, diagrams, and field-level detail: [`dev/docs/managed/data-model.md`](dev/docs/managed/data-model.md). Label-based access control (LBAC) architecture: [`dev/docs/managed/access-control.md`](dev/docs/managed/access-control.md).

## Repository Map

Core components and per-area guides: see [Component Guides](#component-guides) above.

### Supporting Directories

| Directory | Purpose |
|-----------|---------|
| `/dev` | Developer docs in `dev/docs/` — process (git workflow, tech stack, best practices) and managed architecture (data model, access control) — and development utilities (e.g., `mongo-rs-backups`); public API docs live in `documentation/api/` |
| `/documentation` | User-facing documentation (MkDocs project root); pages live in `documentation/docs/` |
| `/version` | Version info and feature flags |
| `/.devcontainer` | Devcontainer setup for local development |

### External Repositories

| Repository | Purpose                                                    |
|------------|------------------------------------------------------------|
| [percona/grafana](https://github.com/percona/grafana) | Percona's Grafana fork with PMM customizations             |
| [percona/node_exporter](https://github.com/percona/node_exporter) | Machine-level metrics exporter                       |
| [percona/mysqld_exporter](https://github.com/percona/mysqld_exporter) | MySQL server metrics exporter                    |
| [percona/mongodb_exporter](https://github.com/percona/mongodb_exporter) | MongoDB server metrics exporter                |
| [percona/postgres_exporter](https://github.com/percona/postgres_exporter) | PostgreSQL server metrics exporter           |
| [percona/proxysql_exporter](https://github.com/percona/proxysql_exporter) | ProxySQL server metrics exporter             |
| [percona/rds_exporter](https://github.com/percona/rds_exporter) | AWS RDS metrics exporter                               |
| [percona/azure_metrics_exporter](https://github.com/percona/azure_metrics_exporter) | Azure database metrics exporter    |
| [percona/pmm-qa](https://github.com/percona/pmm-qa) | End-to-end UI tests, QA automation DB setups and CLI tests         |
| [Percona-Lab/pmm-submodules](https://github.com/Percona-Lab/pmm-submodules) | Feature build orchestration                |
| [Percona-Lab/pmm-specs](https://github.com/Percona-Lab/pmm-specs) | Specs, implementation plans and ADRs ([Specs, plans and decisions](#specs-plans-and-decisions)) |

## Tech Stack

| Technology | Role |
|------------|------|
| **Go** | All backend components |
| **TypeScript / React** | PMM UI (`/ui`) |
| **Protobuf v3 / gRPC** | API definitions and inter-component communication |
| **grpc-gateway** | HTTP/JSON REST API generated from gRPC definitions |
| **PostgreSQL** | Primary data store for pmm-managed (inventory, settings, backups) |
| **ClickHouse** | Query analytics data store (qan-api2) |
| **VictoriaMetrics** | Time-series metrics storage |
| **VMAlert** | Alerting rules evaluation |
| **Grafana** | Dashboards and visualization |
| **reform** | Go ORM: pmm-managed's PostgreSQL store, and pmm-agent's row mappers for monitored MySQL/PostgreSQL system views |
| **logrus** | Structured logging |
| **testify** | Test assertions (`assert`, `require` packages only — NOT suites) |
| **mockery** | Mock generation for Go interfaces |
| **golangci-lint** | Static analysis and linting |
| **Kong** | CLI framework for pmm-admin |
| **MCP Go SDK** (`modelcontextprotocol/go-sdk`) | Model Context Protocol endpoint at `/mcp` in pmm-managed (`managed/services/mcp`) |
| **Docker Compose** | Development environment |
| **Ansible** | Server provisioning and configuration |
| **Packer** | Machine image builds (AMI) |

## Global Development Conventions

### Code Style
- Follow YAGNI and KISS: build only what the ticket needs — no speculative options, abstractions, or helpers for a single call site; choose the simplest code that works, readable over clever
- Format with `gofumpt -s`; run `make format`
- Import grouping: stdlib, then external (`github.com/percona`, third-party), then internal (this repo)
- Use `any` instead of `interface{}`
- Use modern slice helpers (`slices.Contains`), range loops
- Use `new(expr)` instead of `pointer.To(expr)` when a pointer to a value is needed
- Use `sync.WaitGroup.Go` instead of `Add`/`go func`/`Done`
- Don't copy a loop variable to use it in a closure (per-iteration scoping since Go 1.22)
- Don't use named return values
- Don't inline comments (`code // comment`); put comments on separate lines — `//nolint` is the only exception
- Don't inline `err != nil` checks (`if err := f(); err != nil`); assign on one line, check on the next
- Comment only what the code can't say (a non-obvious why, a constraint, a workaround) in one line, two at most; doc comments are one sentence
- Comments, in code and config alike, describe what is there, not its history or why it changed: no "now/previously/fixed/added", incident stories, review back-and-forth or justification for the change (that goes in the commit message); no ticket numbers either, since the commit title carries one
- When behavior changes, fix every comment, doc comment and proto comment that describes it, including ones outside your diff
- Before writing a helper, stub or fixture, search for an existing one; derive a list from its single source instead of copying it
- Delete code your change leaves unused, including exported functions that only tests still call

### Error Handling
- Use `status.Error()` with proper gRPC codes for API errors
- Wrap errors with context: `fmt.Errorf("descriptive context: %w", err)`
- Return early on errors to avoid deep nesting
- Use `errors.Is()`, `errors.As()` or `errors.AsType()` for error inspection
- Use standard `errors` package, not `github.com/pkg/errors` (existing uses may remain until refactored)
- Don't interpolate strings with `%q` in error messages; use `%s`, or `'%s'` when the value can contain spaces

### Logging
- Use `logrus` with structured fields
- Pass `*logrus.Entry` (not `*logrus.Logger`) to maintain context
- Format: `s.l.WithField("key", value).Error("message")`
- Don't interpolate strings with `%q` in log messages; use `%s`, or `'%s'` when the value can contain spaces
- Log to unbuffered stderr; let the process supervisor handle the rest
- Log once per state change, at the level of what actually happened: no `Error` or `Warn` for expected outcomes, no line per retry, no success message before the operation succeeds

### Environment Variables
- `PMM_DEV_*` — development/test only, never for end users
- `PMM_TEST_*` — not part of GA functionality
- `PMM_*` — GA functionality
- Use sub-prefixes for component groups (e.g., `PMM_HA_*`)

### Testing
- Use `testify/assert` and `testify/require` (not testify suites)
- Prefer `t.Context()` over `context.Background()`; `usetesting` misses it inside helper closures
- Mock generation via `mockery` (config in `.mockery.yaml`)
- Unit tests: `*_test.go` next to implementation; they never call external services — use mocks, or `/api-tests/` for integration
- Integration tests: `/api-tests/`, run against live PMM Server
- E2E tests: [pmm-qa](https://github.com/percona/pmm-qa)
- A test must fail if the change it covers is reverted: build mocks with mockery's `newMockX(t)` constructor, which asserts the expectations at cleanup, and give them exact arguments (`mock.Anything` only for a `context.Context`) and `.Once()`; assert the exact error message (an empty expected substring matches anything), and cover each new error branch
- Inject a value a test needs to change instead of making it a mutable package global; set every environment variable the code under test reads with `t.Setenv`; to unset one, call `t.Setenv(key, "")`, then `os.Unsetenv(key)`, so the original value is restored

### Code Generation
- Protobuf/gRPC: `make gen` from repo root
- Mocks: `mockery` per `.mockery.yaml`
- **Never edit generated files** (`.pb.go`, `.pb.gw.go`, `*_reform.go`, `*.pb.validate.go`, swagger specs, `json/client/`)

### Security and secrets
- Never log, hardcode, or commit secrets — credentials, tokens, S3 keys, TLS material. `.env`, `encryption.key`, and key material are gitignored; keep it that way.
- Persist sensitive values encrypted at rest via `managed/services/encryption` (rotation: `managed/cmd/pmm-encryption-rotation`) — not as plaintext columns.
- Respect both access checks: API endpoints are gated by Grafana role (`managed/services/grafana/auth_server.go`), and metrics and QAN data are filtered by LBAC ([`dev/docs/managed/access-control.md`](dev/docs/managed/access-control.md)); don't rely on the UI to hide privileged actions.
- Validate and bound external input; rely on reform's parameterized queries — never string-concatenate SQL.
- Report vulnerabilities per [`SECURITY.md`](SECURITY.md); keep exploit detail out of public issues and PRs.

### Concurrency and context propagation
- Thread `context.Context` as the first argument through call chains; honor cancellation and deadlines.
- Give every goroutine a clear exit tied to a context or `errgroup` — don't leak goroutines on shutdown (see [Graceful Shutdown](#graceful-shutdown)).
- Protect shared state with mutexes or channels; run `go test -race` on concurrency-sensitive packages.

### Backward compatibility
PMM Server talks to pmm-agents and API clients already deployed in the field, so changes must not break them.
- **Proto/API:** additive only — never renumber, retype, or remove an existing field. CI runs `buf breaking` against `api/descriptor.bin` (`cd api && make`).
- **DB migrations:** forward-only — add a new versioned migration in `managed/models/database.go`; never edit or reorder one that has shipped.
- Gate genuinely new behavior behind version checks (`version/features.go`) when older agents/servers must keep working.

### Dependencies and new files
- Prefer the standard library and deps already in `go.mod` / `ui/package.json`; a new dependency needs justification and an AGPL-3-compatible license (CI runs a license check).
- Go: `go get`, then `go mod tidy`. UI: `pnpm add` from `ui/` (or `pnpm --filter <pkg> add` for one workspace package).
- New Go source files need the Percona license header that `.licenserc.yaml` assigns to their path (Apache-2.0 for the paths in its second rule, AGPL-3 elsewhere) — copy it from a neighboring `.go` file or run `go tool license-eye -c .licenserc.yaml header fix`. Enforced by `make check-license`; each rule's `paths-ignore` in `.licenserc.yaml` lists the files it skips.

### Graceful Shutdown
- Handle `SIGTERM` and `SIGINT` by canceling parent context
- Stop handling signals after first receipt so second signal terminates immediately
- Startup errors are fatal; runtime errors are handled, logged, and communicated

## Key Make Targets

| Target | Purpose |
|--------|---------|
| `make init` | Install the pinned golangci-lint into `bin/` (the version CI uses) |
| `make env-up` | Start development container (PMM Server) |
| `make env-update-image` | Pull the latest dev image (`make env-remove` drops the container and its volumes) |
| `make env TARGET=<t>` | Run `make <t>` **inside** the `pmm-server` container as the `pmm` user (bash shell if `TARGET` omitted); use `make env-root` for build/test/lint targets |
| `make env-root TARGET=run-managed-ci` | Rebuild + hot-swap the pmm-managed binary (no image rebuild); see [running and verifying locally](dev/docs/process/running-and-verifying-locally.md). Also `run-agent-ci`, `run-qan-ci`, `run-vmproxy-ci`, `run-all` |
| `make run-ui` | Inside devcontainer: Vite HMR for the main PMM UI |
| `make run-qan-ui` | Inside devcontainer: webpack + livereload for the QAN Grafana plugin |
| `make doc-build-preview` | Preview user docs (`documentation/docs/`) with live reload at http://localhost:8000 |
| `make doc-build` | Build user docs (used in CI); `make doc-build-pdf` for the PDF |
| `make gen` | Generate all code (protobuf, reform, mocks), then format |
| `make release` | Build all binaries (agent, admin, managed, qan-api2) |

## Key Files to Reference

- `docker-compose.dev.yml` — development environment (PMM Server, renderer)
- `docker-compose.yml` — community/quickstart compose (stable image, minimal config)
- `.golangci.yml` — linter configuration
- `dev/docs/process/tech_stack.md` — technology choices and rationale
- `dev/docs/process/best_practices.md` — coding best practices

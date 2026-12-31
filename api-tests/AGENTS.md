# PMM API Tests Development Guidelines

> **Parent guide**: [AGENTS.md](../AGENTS.md) — product overview, architecture, domain model, global conventions
> **Related**: [api/AGENTS.md](../api/AGENTS.md) (API definitions and generated clients used by tests) · [managed/AGENTS.md](../managed/AGENTS.md) (server-side implementation being tested)

The `/api-tests` directory contains **integration tests** for PMM APIs. These tests run against a **live PMM Server** and verify end-to-end API behavior using the generated Go HTTP clients from Swagger specs.

## Architecture

### How Tests Work

```
Go test binary
  → Generated Swagger HTTP clients (from /api/*/v1/json/client/)
    → HTTP/JSON requests to PMM Server (gRPC-Gateway)
      → pmm-managed processes request
        → Database / VictoriaMetrics / ClickHouse
```

Tests use the same generated API clients that pmm-admin uses, ensuring client library correctness alongside API behavior.

### Test Organization

Tests are grouped by API domain, mirroring the `/api` directory structure:

| Directory | API Domain | What's Tested |
|-----------|------------|---------------|
| `accesscontrol/` | Access Control API | LBAC filtering on every Grafana data source route, the VictoriaMetrics surface a viewer must not reach, and the URL shapes that once got past both |
| `alerting/` | Alerting API | Template CRUD, rule creation |
| `assistant/` | Assistant API | PMM Assistant settings: round trip, roles, the key that is never returned; saved conversations: ownership, search, repeated appends; pins; pages: ownership, revisions, limits of the content, their pins; who can read the texts of a page through a link, and who can read and delete a shared investigation, by Access Role and Grafana role; similar investigations; who can read the usage |
| `backup/` | Backup API | Backup operations, storage locations |
| `inventory/` | Inventory API | Node/Service/Agent CRUD, listing, filtering |
| `management/` | Management API | Add/remove MySQL, PostgreSQL, MongoDB, etc. |
| `management/action/` | Actions API | Explain, PT summary |
| `management/services/` | Management Services | Agent management |
| `qan/` | Query Analytics API | Report/metrics/filters request handling, period-range validation |
| `server/` | Server API | Version, auth, settings |
| `user/` | User API | User preferences |

## Running Tests

### Prerequisites
- Running PMM Server (use `make env-up` from repo root)
- `PMM_SERVER_URL` environment variable (format: `https://USERNAME:PASSWORD@HOST`)

### Commands

```bash
# From api-tests/ directory (test binaries are built with -race):
make init         # Build test binaries
make test         # Run tests; server settings tests run last, as they restart Grafana
make test-report  # Run tests, produce JUnit XML report

# Direct invocation, from api-tests/ (-p 1: the server settings tests restart Grafana):
PMM_SERVER_URL=https://admin:admin@127.0.0.1 PMM_SERVER_INSECURE_TLS=1 go test -count=1 -p 1 ./... -v

# From repo root:
make api-test
```

### Docker execution:
```bash
# From api-tests/:
make docker-build-image
make docker-run-tests PMM_SERVER_URL=https://admin:admin@127.0.0.1
```

`make test`, `make test-report` and `make docker-run-tests` exit 0 even when tests fail, because each test binary is piped through `tee`. Read the output or the JUnit report for the result, or use `go test` or `make api-test`, which exit non-zero on failure.

## Patterns and Conventions

### Do
- Make tests **idempotent** — tests must clean up after themselves
- Use helper functions in `helpers.go` for common setup (creating nodes, services, agents)
- Test both success and error paths (invalid input, not found, permission denied)
- Use the generated Swagger clients for API calls (same clients as pmm-admin)
- Test with the `t.Cleanup()` pattern to ensure resources are removed even on failure

### Don't
- Don't leave test resources behind — always clean up nodes, services, agents
- Don't assume a specific server state — tests should be self-contained
- Don't use gRPC directly — use the HTTP/JSON Swagger clients
- Don't hardcode the PMM Server URL — call the `*Client.Default` clients `init.go` sets up, or use `pmmapitests.BaseURL` when you need the URL itself

### Test Structure Pattern

```go
func TestAddMySQL(t *testing.T) {
    t.Parallel()

    // Setup: the helper registers the node's removal itself
    node := pmmapitests.AddGenericNode(t, pmmapitests.TestString(t, "test-node"))

    // Test: perform the operation
    result, err := client.Default.ManagementService.AddService(params)
    require.NoError(t, err)

    // Assert: verify the result
    assert.Equal(t, expected, result.Payload)
}
```

## Key Files to Reference

- `api-tests/init.go` — reads the server settings (`PMM_*` variables override the `-pmm.*` flags) and sets up the API clients
- `api-tests/helpers.go` — shared helper functions for test setup/teardown
- `api-tests/Makefile` — run targets
- `api-tests/inventory/` — comprehensive examples of CRUD test patterns
- `api-tests/management/mysql_test.go` — reference for management API tests

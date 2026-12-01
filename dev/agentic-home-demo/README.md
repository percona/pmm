# Agentic Home demo environment

Throwaway environment for recording the personal Home demo: staged problems, a panel created from a prompt, and a panel created from Claude Code over MCP.

Everything here uses fixed demo credentials for the demo databases. PMM's own credentials come from `PMM_USER` / `PMM_PASSWORD` (default `admin` / `admin`); the scripts never print them. `PMM_URL` defaults to `https://localhost`.

## What the demo databases are

`docker-compose.yml` starts MySQL 8.4 (source `mysql-prod-source` and GTID replica `mysql-prod-01`), PostgreSQL 17 (`pg-orders-02`, `max_connections=50`) and two load containers. pmm-framework from pmm-qa was not used: its MySQL setups are standalone, group replication or PXC, with framework-chosen service names, so it cannot give a named source plus replica.

In PMM they are the services `mysql-prod-01` (the replica, where the replication problem lands), `mysql-prod-source` and `pg-orders-02`.

## Order of commands

1. Export the model key in the shell that runs `make env-up`. It is passed through `docker-compose.dev.yml` and never written to a file:

   ```sh
   export ANTHROPIC_API_KEY=...
   make env-up
   ```

2. Rebuild the pieces inside the dev container:

   ```sh
   make env-root TARGET=run-managed-ci
   make env-root TARGET=build-qan-ui
   ```

3. Allow the unsigned panel plugins. In the container, add `pmm-problems-panel,pmm-assistant-panel` to `allow_loading_unsigned_plugins` in `/etc/grafana/grafana.ini`, then restart Grafana:

   ```sh
   make env-root          # opens a shell in the container
   # edit /etc/grafana/grafana.ini, then:
   supervisorctl restart grafana
   ```

4. Build and serve the UI (`make run-ui` inside the container for HMR on port 5173, or `make build-ui`).

5. Check the backend: `curl -sk -u admin:admin https://localhost/v1/home/summary` answers 200.

6. Bring up the demo databases, the load and the PMM registrations (needs Docker on the host):

   ```sh
   dev/agentic-home-demo/setup.sh
   ```

7. Wait at least 20 minutes. The QAN regression compares the last 15 minutes with the previous hour and needs at least 10 calls in each window, so the load has to run before the index is dropped.

8. Stage the problems:

   ```sh
   dev/agentic-home-demo/stage.sh
   ```

   Within about 5 minutes `curl -sk -u admin:admin https://localhost/v1/home/problems` lists the replica, the PostgreSQL connections, the QAN regression and the Advisor.

9. Open PMM once in the browser before recording, so the Home preference is set.

10. Between takes: `dev/agentic-home-demo/reset.sh`. It deletes the Home dashboard and recreates it (no panels under `My panels`), recreates the index, starts the SQL thread, closes the held connections and runs `stage.sh` again.

## What `stage.sh` stages

| Problem | How | Source in the Home |
| --- | --- | --- |
| Replica stopped | `STOP REPLICA SQL_THREAD` on `mysql-prod-01` | Health (`pmm_mysql_replication_sql_running`) |
| PostgreSQL connections | holds connections (application name `demo-hold`) to 90% of `max_connections`; the template threshold is 80% | Health (`pmm_postgresql_too_many_connections`) |
| QAN regression | drops `idx_orders_customer` on `shop.orders`, so lookups by `customer_id` scan the table | QAN |
| Advisor failure | creates database `test_demo` on `mysql-prod-01` and starts the check | Advisors |
| Alert | rule `Demo: MySQL replication SQL thread` created from `pmm_mysql_replication_sql_running`, in folder `Demo` | Alerts |

The Advisor is `mysql_test_database` (`managed/data/checks/mysql_test_database.yml`): it fails, with severity info, for any database named `test` or `test_%`. It needs no config change and no privileges, and `DROP DATABASE test_demo` undoes it. The database is created with binary logging off, so it does not create an errant GTID on the replica. Advisors must be enabled in PMM settings.

## Claude Code over MCP

Create a Base64 of `user:pass` for the demo user (an Editor or Admin) and register the server:

```sh
claude mcp add --transport http pmm https://localhost/mcp \
  --header "Authorization: Basic $(printf 'admin:admin' | base64)"
```

The dev server uses a self-signed certificate. If Claude Code refuses it, run it with `NODE_EXTRA_CA_CERTS` pointing at the certificate exported from the container, or with `NODE_TLS_REJECT_UNAUTHORIZED=0` for the recording only.

## The video moments

1. Open PMM: it lands on the personal Home. `Needs attention` lists the staged problems sorted by severity, with a 2-3 sentence summary on top.
2. In the prompt box ask, for example, "show active connections of pg-orders-02 against max_connections over the last hour". The agent's steps are visible and the new panel appears under `My panels` with data.
3. In a terminal next to the browser, ask Claude Code, for example, "add a panel to my PMM home with the replication threads status of mysql-prod-01". The panel appears in the open Home within a few seconds, without a manual reload.

Keep requests to one subject, based on metrics, and compare with the past only through `offset 1h`.

## No-model check

Restart pmm-managed without `ANTHROPIC_API_KEY` (unset it in the container's environment, then `make env-root TARGET=run-managed-ci`). The problems list still works and the prompt area says "Configure a model, or connect your own agent to PMM's MCP endpoint to create panels from it".

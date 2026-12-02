# Agentic Home demo environment

Throwaway environment for recording the personal Home demo: staged problems, a panel created from a prompt, and a panel created from Claude Code over MCP.

Everything here uses fixed demo credentials for the demo databases. PMM's own credentials come from `PMM_USER` / `PMM_PASSWORD` (default `admin` / `admin`); the scripts never print them. `PMM_URL` defaults to `https://localhost`.

## What the demo databases are

`docker-compose.yml` starts MySQL 8.4 (source `mysql-prod-source` and GTID replica `mysql-prod-01`), PostgreSQL 17 (`pg-orders-02`, `max_connections=50`) and two load containers (pgbench skips the branch and teller updates). pmm-framework from pmm-qa was not used: its MySQL setups are standalone, group replication or PXC, with framework-chosen service names, so it cannot give a named source plus replica.

In PMM they are the services `mysql-prod-01` (the replica, where the replication problem lands), `mysql-prod-source` and `pg-orders-02`.

## Order of commands

1. Free the container name and ports without deleting anything. From the environment of the main checkout:

   ```sh
   docker stop pmm-server && docker rename pmm-server pmm-server-previous
   ```

   To go back later: run `make env-down` in the worktree, `docker rm pmm-server` (the demo container only), then `docker rename pmm-server-previous pmm-server && docker start pmm-server`. Do not use `make env-remove`: it also removes the shared Go and node caches.

2. In the worktree, create the env file if it does not exist: `cp .env.dev.example .env`.

3. In your own terminal (never in a shared session, never written to a file) start the environment with its own data volume, with the key of either provider. The variables are passed through `docker-compose.dev.yml`.

   With an Anthropic API key:

   ```sh
   export ANTHROPIC_API_KEY=...
   PMM_DATA_VOLUME=pmm-data-demo make env-up
   ```

   With an OpenRouter key (OpenRouter serves the Anthropic API at `https://openrouter.ai/api`):

   ```sh
   unset ANTHROPIC_API_KEY
   read -rs OPENROUTER_KEY   # paste the key, then Enter; it is not echoed or kept in history
   ANTHROPIC_BASE_URL=https://openrouter.ai/api \
   ANTHROPIC_AUTH_TOKEN="$OPENROUTER_KEY" \
   PMM_DATA_VOLUME=pmm-data-demo make env-up
   unset OPENROUTER_KEY
   ```

   The `unset` stops an exported `ANTHROPIC_API_KEY` from taking precedence over the token. The variables are not exported, so Claude Code in the same terminal keeps using your subscription. A Claude Pro/Max subscription token (`sk-ant-oat...`) cannot be used here: it is for Claude Code and Anthropic's own apps only.

   Re-running `make env-up` later without the key recreates the container without it; keep `PMM_DATA_VOLUME=pmm-data-demo` on every run too, or the container comes back on the default `pmm-data` volume.

4. Rebuild pmm-managed inside the dev container. Run this right after every `make env-up` that recreates the container: the image's pmm-managed is built from `main` and cannot read the credentials the branch build stored, so the container stays unhealthy (`make env-up` reports `application not healthy`) until the branch binary is back.

   ```sh
   make env-root TARGET=run-managed-ci
   ```

5. Build the plugin and the UI on the host and copy them into the container. In a git worktree `.git` is a file pointing at a host path, so yarn's git calls fail inside the container, and installing there would put Linux binaries into the `node_modules` the host shares.

   ```sh
   (cd dashboards/pmm-app && yarn build)
   (cd ui && pnpm build)
   docker exec -u root -w /root/go/src/github.com/percona/pmm pmm-server sh -c '
     rm -rf /srv/grafana/plugins/pmm-app/dist && cp -r dashboards/pmm-app/dist /srv/grafana/plugins/pmm-app/dist &&
     rm -rf /usr/share/pmm-ui && cp -r ui/apps/pmm/dist /usr/share/pmm-ui &&
     rm -rf /usr/share/percona-dashboards/panels/pmm-compat-app /srv/grafana/plugins/pmm-compat-app &&
     cp -r ui/apps/pmm-compat/dist /usr/share/percona-dashboards/panels/pmm-compat-app &&
     cp -r ui/apps/pmm-compat/dist /srv/grafana/plugins/pmm-compat-app &&
     chown -R pmm:pmm /srv/grafana/plugins/pmm-app/dist /srv/grafana/plugins/pmm-compat-app'
   ```

6. Allow the unsigned panel plugins and restart Grafana:

   ```sh
   docker exec pmm-server sh -c 'grep -q pmm-problems-panel /etc/grafana/grafana.ini || sed -i "/^allow_loading_unsigned_plugins/s/\$/,pmm-problems-panel,pmm-assistant-panel/" /etc/grafana/grafana.ini'
   docker exec pmm-server supervisorctl restart grafana
   ```

   A recreated container loses everything outside `/srv` (the pmm-managed binary, `/etc/grafana/grafana.ini`, `/usr/share/pmm-ui`) and its attachment to the `pmm-demo` network. After such an `env-up`, repeat step 4, the copy in step 5, step 6 and `dev/agentic-home-demo/setup.sh`.

7. Check the backend: `curl -sk -u admin:admin -o /dev/null -w '%{http_code}\n' https://localhost/v1/home/assistant` prints `204`, which means a model is configured.

8. Bring up the demo databases, the load and the PMM registrations (needs Docker on the host):

   ```sh
   dev/agentic-home-demo/setup.sh
   ```

   It also re-stores the credentials of PMM's own PostgreSQL monitoring, because the image's pmm-managed boots first on a new volume and stores them in a format the branch build cannot read.

9. Wait at least 20 minutes. The QAN regression compares the last 15 minutes with the previous hour and needs at least 10 calls in each window, so the load has to run before the index is dropped.

   For a strong ratio, keep the index (do not stage) for about an hour first, and record 10-15 minutes after staging. Across takes the ratio shrinks, because `reset.sh` recreates the index and `stage.sh` drops it again at once.

10. Stage the problems:

   ```sh
   dev/agentic-home-demo/stage.sh
   ```

   Within about 5 minutes `curl -sk -u admin:admin https://localhost/v1/home/problems` lists the replica, the PostgreSQL connections, the QAN regression and the Advisor.

11. Open PMM once in the browser before recording, so the Home preference is set.

12. Between takes: `dev/agentic-home-demo/reset.sh`. It deletes the Home dashboard and recreates it (no panels under `My panels`), recreates the index, starts the SQL thread, closes the held connections and runs `stage.sh` again. Then open the Home in a new browser tab: `Ask PMM` keeps its last answer for each Home in the tab's session storage.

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

1. Open PMM: it lands on the personal Home. `Needs attention` lists the staged problems sorted by severity.
2. In the prompt box ask, for example, "show active connections of pg-orders-02 against max_connections over the last hour". The agent's steps are visible and the new panel appears under `My panels` with data.
3. In a terminal next to the browser, ask Claude Code, for example, "add a panel to my PMM home with the replication threads status of mysql-prod-01". The panel appears in the open Home within a few seconds, without a manual reload.

Keep requests to one subject, based on metrics, and compare with the past only through `offset 1h`.

## No-model check

The model variables are in the container's environment, which only a recreated container can change. Blank them for pmm-managed alone, through supervisord:

1. Back up the supervisord file, add an empty model environment under `[program:pmm-managed]` and restart pmm-managed with it:

   ```sh
   docker exec -u root pmm-server sh -c '
     cp /etc/supervisord.d/pmm.ini /tmp/pmm.ini.backup &&
     sed -i "/^\[program:pmm-managed\]/a environment = ANTHROPIC_API_KEY=\"\",ANTHROPIC_AUTH_TOKEN=\"\",ANTHROPIC_BASE_URL=\"\"" /etc/supervisord.d/pmm.ini &&
     supervisorctl reread && supervisorctl update pmm-managed'
   ```

2. Check: `curl -sk -u admin:admin -o /dev/null -w '%{http_code}\n' https://localhost/v1/home/assistant` prints `501`. The problems list still works and the prompt area says "Configure a model, or connect your own agent to PMM's MCP endpoint to create panels from it".

3. Restore the file and restart pmm-managed with the model:

   ```sh
   docker exec -u root pmm-server sh -c '
     cp /tmp/pmm.ini.backup /etc/supervisord.d/pmm.ini &&
     supervisorctl reread && supervisorctl update pmm-managed'
   ```

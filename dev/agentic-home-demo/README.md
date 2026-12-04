# Agentic Home demo environment

Throwaway environment for recording the personal Home demo. The Home is a page of the PMM UI at `/pmm-ui/home`; PMM opens on it. It lists the problems that need attention, builds an answer page from a question, pins answers, shares them by link, and takes answers pinned from Claude Code over MCP.

Everything here uses fixed demo credentials for the demo databases. PMM's own credentials come from `PMM_USER` / `PMM_PASSWORD` (default `admin` / `admin`); the scripts never print them. `PMM_URL` defaults to `https://localhost`.

## Try it from the Feature Build image

The Feature Build [Percona-Lab/pmm-submodules#4764](https://github.com/Percona-Lab/pmm-submodules/pull/4764) publishes PMM Server images of this branch, and the PR lists the tag of each build. Those images have the Grafana-based Home (a dashboard with panels); the native Home described here needs a source build. The commands below use `perconalab/pmm-server-fb:PR-4764-4a5d9c3`. The image is amd64 only: on Apple Silicon, Docker runs it under emulation.

1. Start PMM Server. `PMM_ENABLE_MCP=1` is required: MCP is off by default, and both `Ask PMM` and outside agents need it. Use a data volume no other PMM Server uses: on a volume from an older version, the container upgrades that data when it starts. `PMM_ENABLE_UPDATES=0` turns off the update check, so PMM does not offer to replace this build with a release. `PMM_ADMIN_PASSWORD` sets the password of `admin` when the volume is new; with the default `admin`, the first login makes you change it. The model key is optional: without it, the Home still lists problems and any MCP client can pin answers; only `Ask PMM` is off.

   With an Anthropic API key:

   ```sh
   read -rs PMM_PASSWORD; export PMM_PASSWORD   # type the admin password (not "admin"), then Enter
   read -rs KEY                                  # paste the key, then Enter; neither is echoed or kept in history
   PMM_ADMIN_PASSWORD="$PMM_PASSWORD" ANTHROPIC_API_KEY="$KEY" docker run -d --name pmm-server --platform linux/amd64 \
     -p 443:8443 -v pmm-agentic-home:/srv -e PMM_ENABLE_UPDATES=0 \
     -e PMM_ENABLE_MCP=1 -e PMM_ADMIN_PASSWORD -e ANTHROPIC_API_KEY \
     perconalab/pmm-server-fb:PR-4764-4a5d9c3
   unset KEY
   ```

   With an OpenRouter key:

   ```sh
   read -rs PMM_PASSWORD; export PMM_PASSWORD   # type the admin password (not "admin"), then Enter
   read -rs KEY                                  # paste the key, then Enter; neither is echoed or kept in history
   PMM_ADMIN_PASSWORD="$PMM_PASSWORD" ANTHROPIC_AUTH_TOKEN="$KEY" docker run -d --name pmm-server --platform linux/amd64 \
     -p 443:8443 -v pmm-agentic-home:/srv -e PMM_ENABLE_UPDATES=0 \
     -e PMM_ENABLE_MCP=1 -e PMM_ADMIN_PASSWORD \
     -e ANTHROPIC_BASE_URL=https://openrouter.ai/api -e ANTHROPIC_AUTH_TOKEN \
     perconalab/pmm-server-fb:PR-4764-4a5d9c3
   unset KEY
   ```

   Without a key, run either command without the second `read`, `ANTHROPIC_…="$KEY"` and the `unset`. The key is set only for `docker run`, never exported: Claude Code in the same terminal would use an exported `ANTHROPIC_API_KEY` instead of your subscription. `PMM_PASSWORD` stays exported for the demo scripts and the MCP command below.

2. Open `https://localhost` and log in as `admin` with the password you chose. On the first start of a new volume, PMM shows "PMM is being upgraded" while it initializes. PMM opens on your personal Home.

3. Give it something to monitor. A new PMM Server monitors only itself, so `Needs attention` is empty and answers can chart only PMM's own metrics. Connect your own databases with pmm-client, or start the demo databases from a checkout of this branch, in the terminal where you exported `PMM_PASSWORD`: run `dev/agentic-home-demo/setup.sh`, wait at least 20 minutes, then run `dev/agentic-home-demo/stage.sh` (steps 7 to 9 below). The scripts expect the container to be named `pmm-server`.

4. To pin answers from Claude Code, see [Claude Code over MCP](#claude-code-over-mcp).

The rest of this file builds the same environment from source, for recording the demo.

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

3. In your own terminal (never in a shared session, never written to a file) start the environment with its own data volume, with the key of either provider. The variables are passed through `docker-compose.dev.yml`. Use `pmm-data-native`, not the `pmm-data-demo` volume of the Grafana-based Home: this branch adds a database migration, which would change that volume for good.

   With an Anthropic API key:

   ```sh
   export ANTHROPIC_API_KEY=...
   PMM_DATA_VOLUME=pmm-data-native make env-up
   ```

   With an OpenRouter key (OpenRouter serves the Anthropic API at `https://openrouter.ai/api`):

   ```sh
   unset ANTHROPIC_API_KEY
   read -rs OPENROUTER_KEY   # paste the key, then Enter; it is not echoed or kept in history
   ANTHROPIC_BASE_URL=https://openrouter.ai/api \
   ANTHROPIC_AUTH_TOKEN="$OPENROUTER_KEY" \
   PMM_DATA_VOLUME=pmm-data-native make env-up
   unset OPENROUTER_KEY
   ```

   The `unset` stops an exported `ANTHROPIC_API_KEY` from taking precedence over the token. The variables are not exported, so Claude Code in the same terminal keeps using your subscription. A Claude Pro/Max subscription token (`sk-ant-oat...`) cannot be used here: it is for Claude Code and Anthropic's own apps only.

   Re-running `make env-up` later without the key recreates the container without it; keep `PMM_DATA_VOLUME=pmm-data-native` on every run too, or the container comes back on the default `pmm-data` volume.

4. Rebuild pmm-managed inside the dev container. Run this right after every `make env-up` that recreates the container: the image's pmm-managed is built from `main` and cannot read the credentials the branch build stored, so the container stays unhealthy (`make env-up` reports `application not healthy`) until the branch binary is back.

   ```sh
   make env-root TARGET=run-managed-ci
   ```

5. Build the UI on the host and copy it into the container. In a git worktree `.git` is a file pointing at a host path, so git calls fail inside the container, and installing there would put Linux binaries into the `node_modules` the host shares.

   ```sh
   (cd ui && pnpm build)
   docker exec -u root -w /root/go/src/github.com/percona/pmm pmm-server sh -c '
     rm -rf /usr/share/pmm-ui && cp -r ui/apps/pmm/dist /usr/share/pmm-ui &&
     rm -rf /usr/share/percona-dashboards/panels/pmm-compat-app /srv/grafana/plugins/pmm-compat-app &&
     cp -r ui/apps/pmm-compat/dist /usr/share/percona-dashboards/panels/pmm-compat-app &&
     cp -r ui/apps/pmm-compat/dist /srv/grafana/plugins/pmm-compat-app &&
     chown -R pmm:pmm /srv/grafana/plugins/pmm-compat-app'
   ```

   A recreated container loses everything outside `/srv` (the pmm-managed binary, `/usr/share/pmm-ui`) and its attachment to the `pmm-demo` network. After such an `env-up`, repeat step 4, the copy in step 5 and `dev/agentic-home-demo/setup.sh`.

6. Check the backend: `curl -sk -u admin:admin -o /dev/null -w '%{http_code}\n' https://localhost/v1/home/assistant` prints `204`, which means a model is configured.

7. Bring up the demo databases, the load and the PMM registrations (needs Docker on the host):

   ```sh
   dev/agentic-home-demo/setup.sh
   ```

   It also re-stores the credentials of PMM's own PostgreSQL monitoring, because the image's pmm-managed boots first on a new volume and stores them in a format the branch build cannot read. For the same reason it creates the table of pinned and shared answers (`home_views`) when it is missing: the image's pmm-managed, built from `main`, migrates the new volume past this branch's migration 130, which then never runs, and every `/v1/home/views` and `/v1/home/shares` call fails with HTTP 500.

8. Wait at least 20 minutes. The QAN regression compares the last 15 minutes with the previous hour and needs at least 10 calls in each window, so the load has to run before the index is dropped.

   For a strong ratio, keep the index (do not stage) for about an hour first, and record 10-15 minutes after staging. Across takes the ratio shrinks, because `reset.sh` recreates the index and `stage.sh` drops it again at once.

9. Stage the problems:

   ```sh
   dev/agentic-home-demo/stage.sh
   ```

   Within about 5 minutes `curl -sk -u admin:admin https://localhost/v1/home/problems` lists the replica, the PostgreSQL connections, the QAN regression and the Advisor.

10. Between takes: `dev/agentic-home-demo/reset.sh`. It deletes the pinned answers of `PMM_USER`, recreates the index, starts the SQL thread, closes the held connections and runs `stage.sh` again. Then reload the Home: the pinned answers are stored on the server, and an answer that was not pinned is gone when the page is closed or reloaded.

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

Create a Base64 of `user:pass` for the demo user (an Editor or Admin) and register the server. This command uses `admin` and the exported `PMM_PASSWORD`, or `admin` when it is not set:

```sh
claude mcp add --transport http pmm https://localhost/mcp \
  --header "Authorization: Basic $(printf 'admin:%s' "${PMM_PASSWORD:-admin}" | base64)"
```

The dev server uses a self-signed certificate. If Claude Code refuses it, run it with `NODE_EXTRA_CA_CERTS` pointing at the certificate exported from the container, or with `NODE_TLS_REJECT_UNAUTHORIZED=0` for the recording only.

## The video moments

The Home is at `/pmm-ui/home`.

1. Problems: open PMM, which lands on the Home. `Needs attention` lists the staged problems sorted by severity.
2. Ask and refine: in the prompt box ask, for example, "show active connections of pg-orders-02 against max_connections over the last hour". The agent's steps are visible and the answer page appears with data. Ask a follow-up in the box under it to refine the page.
3. Pin: press `Pin`. The answer appears under `Pinned`, stays in `Ask PMM`, and is there when the Home is opened again.
4. Share: press `Share` on the answer or on a pinned card and copy the link. Anyone logged in to the same PMM Server can open it at `/pmm-ui/home/shared/<id>`.
   To see what a user with less access gets from a shared link, run `dev/agentic-home-demo/lbac-viewer.sh`. It turns on access control, creates the role `MySQL only` (filter `{service_type="mysql"}`) and the Viewer `dba-mysql`, and assigns the role to that user. Rerunning it reuses what exists. Choose the password of `dba-mysql` first, in your own terminal: `read -rs DBA_PASSWORD; export DBA_PASSWORD`. The script also needs the credentials of an admin in `PMM_USER` / `PMM_PASSWORD`. Then log in as `dba-mysql` in another browser session and open the shared link: blocks about PostgreSQL services are empty.
5. Pin from Claude Code: in a terminal next to the browser, ask Claude Code, for example, "pin to my PMM home the replication threads status of mysql-prod-01". It calls the MCP tool `pmm_pin_view`, and the answer shows up under `Pinned` in the open Home within a few seconds.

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

2. Check: `curl -sk -u admin:admin -o /dev/null -w '%{http_code}\n' https://localhost/v1/home/assistant` prints `501`. The problems list still works and the prompt area says "Configure a model, or connect your own agent to PMM's MCP endpoint to pin answers to your Home".

3. Restore the file and restart pmm-managed with the model:

   ```sh
   docker exec -u root pmm-server sh -c '
     cp /tmp/pmm.ini.backup /etc/supervisord.d/pmm.ini &&
     supervisorctl reread && supervisorctl update pmm-managed'
   ```

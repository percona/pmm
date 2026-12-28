# UI tests environment

The Docker Compose environment the Jenkins `pmm3-ui-tests` job
([`pmm/v3/pmm3-ui-tests.groovy`](https://github.com/Percona-Lab/jenkins-pipelines/blob/master/pmm/v3/pmm3-ui-tests.groovy))
starts before it runs the Playwright tests in [`e2e/`](../../e2e/README.md).
It moved here from `codeceptjs-e2e/` when that suite was removed.

- `docker-compose.yml`: PMM Server, Percona Server 5.7 and 8.0
  (`pmm-agent_mysql_5_7`, `pmm-agent_mysql_8_0`), MongoDB (`pmm-agent_mongo`),
  PostgreSQL (`pmm-agent_postgres`), `postgresnodb` with its default database
  dropped for PMM-T1087, ProxySQL, sysbench load and `webhookd`, on the
  `pmm-network` bridge (192.168.0.0/24) plus the external `pmm-qa` network.
- `testdata/db_setup.sh`: configures those databases for PMM once they are up.
  Run it from this directory, since it resolves its scripts from `$(pwd)`.

```bash
cd qa-integration/ui-tests-env
docker network create pmm-qa || true
PMM_SERVER_IMAGE=perconalab/pmm-server:3-dev-latest docker compose up -d
bash -x testdata/db_setup.sh
docker compose down
```

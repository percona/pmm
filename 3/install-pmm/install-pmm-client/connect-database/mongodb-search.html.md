> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Monitor Percona Search for MongoDB

Percona Search for MongoDB (mongot) runs the `$search` and `$vectorSearch` queries of your MongoDB deployment. PMM shows whether mongot is up, fast and in sync with MongoDB on the [MongoDB Search Health](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-search-health.md) and [MongoDB Search Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-search-details.md) dashboards.

PMM Client doesn’t collect mongot metrics on its own yet. To monitor mongot, turn on its metrics endpoint and add it to PMM as an external service.

## Prerequisites

Before you start, make sure you have:

- PMM Server 3.12.0 or later.
- PMM Client on each host where mongot runs, [connected to PMM Server](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/index.md). If mongot runs in a container, run PMM Client next to it, for example as a sidecar.
- The MongoDB service of each `mongod` that mongot serves, [added to PMM](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/mongodb.md#step-3-add-mongodb-service-to-pmm).

## Turn on mongot metrics

In the mongot configuration file, for example `/etc/mongot/mongot.yml`, turn on metrics on port 9946:

```yaml
metrics:
  enabled: true
  address: 0.0.0.0:9946
```

Restart mongot so that the change takes effect.

The metrics endpoint has no authentication. Use a firewall rule so that only PMM can reach port 9946.

## Add mongot to PMM

On the host where mongot runs, add each mongot as an external service. Use the same environment, cluster and replica set as the `mongod` it serves:

```sh
pmm-admin add external --service-name=<service-name> --listen-port=9946 --environment=<environment> --cluster=<cluster> --replication-set=<replica-set>
```

With the same labels, the **Environment**, **Cluster** and **Replica Set** filters select a mongot together with the `mongod` services of its replica set. Otherwise, the **mongod to mongot** panels can show every `mongod`.

## Check that PMM collects the metrics

Go to **MongoDB > Search health**. Every tile shows a value. **Overall** can still show a problem, for example while an index is in INITIAL_SYNC.

If the tiles show **No data**, check on the mongot host that `curl http://localhost:9946/metrics` returns metrics, and that `pmm-admin list` shows the external service.

## Related topics

- [MongoDB Search Health dashboard](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-search-health.md)
- [MongoDB Search Details dashboard](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-search-details.md)
- [Connect an external instance to PMM](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/external.md)

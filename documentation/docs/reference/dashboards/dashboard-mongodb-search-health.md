# MongoDB Search Health

Shows at a glance whether Percona Search for MongoDB (mongot) is up, error-free, fast, in sync with MongoDB, and not running out of disk or heap. To investigate a problem, open [MongoDB Search Details](dashboard-mongodb-search-details.md).

To use this dashboard, [add each mongot to PMM](../../install-pmm/install-pmm-client/connect-database/mongodb-search.md).

![MongoDB Search Health with two healthy mongot services: all tiles green except Freshness](../../images/PMM_MongoDB_Search_Health.png)

## Is MongoDB Search healthy?

Each tile shows the worst value across the selected mongot services. Orange means watch it, red means act.

| Tile | What it shows | Orange from | Red from |
|---|---|---|---|
| **Overall** | Number of mongot services with at least one signal in the red. 0 means everything is fine. | | 1 or more |
| **Availability** | mongot services that PMM can't scrape, such as a hung or stopped mongot | | 1 or more |
| **Errors** | Failed and rejected `$search`, `$vectorSearch` and `getMore` commands per second, over the last 5 minutes | 0.01/s | 1/s |
| **Latency P99** | Worst P99 latency of `$search` and `$vectorSearch` | 100 ms | 500 ms |
| **Freshness** | Worst replication lag: how far the search indexes are behind MongoDB, so how stale search results can be | 10 s | 60 s |
| **Index Health** | Indexes whose status isn't STEADY, such as FAILED or INITIAL_SYNC | | 1 or more |
| **Disk Free** | Lowest free space on a mongot data path. mongot pauses replication at 10% free. | Below 25% | Below 15% |
| **Heap** | Highest JVM heap usage | 75% | 90% |

A mongot that hangs shows as down within about a minute. If mongot and its PMM Client both stop, it shows as down after about 5 minutes.

## Health by Service

Shows the same signals for each mongot service, with the same colors. Click a service name to open MongoDB Search Details for that service.

## Trends

- **Latency P99 Trend**: worst `$search` and `$vectorSearch` P99 for each service. The red line is 500 ms.
- **Freshness Trend**: worst replication lag for each service. The red line is 60 seconds.
- **Errors Trend**: failed and rejected search commands per second for each service.

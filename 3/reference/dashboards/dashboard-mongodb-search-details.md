> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# MongoDB Search Details

Shows the full detail of each Percona Search for MongoDB (mongot) service: index status, replication, query performance, indexing, Lucene storage, JVM and system resources. Use it to find why a service shows a problem on [MongoDB Search Health](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-search-health.md).

To use this dashboard, [add each mongot to PMM](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/mongodb-search.md).

*Image: MongoDB Search Details overview for two mongot services, with the Search Services table*

Use the filters at the top to select an environment, cluster, replica set, mongot service or index. Graphs show one line for each service. Graphs about indexes show only the 10 worst or busiest indexes: use the **Index ID** filter to follow a specific index.

## Overview

Tiles with the worst value across the selected services: services down, indexes not STEADY, replication lag, free space on the data path, `$search` and `$vectorSearch` rates, heap usage and the shortest uptime. A short uptime means a service restarted.

The **Search Services** table has one row for each mongot service, with its node, cluster, replica set and the signals that need attention.

## Index Health & Status

The **Search Indexes** table lists each search and vector search index, problems first. mongot metrics identify indexes by ID only. To find the name of an index, run `db.<collection>.getSearchIndexes()` and match the `id` field.

The graphs show how many indexes are in each status, the state of the replication index manager, and failed index initializations, downloads and drops. Any status other than STEADY that lasts, and any failure, needs attention.

## Replication

Shows how far each index is behind MongoDB, replication exceptions, the inserts, updates and deletes applied from the change stream, and change stream activity. Replication lag should be close to 0. Rising lag means search results are stale.

## Query Performance

Shows the rate, errors and latency of `$search`, `$vectorSearch` and `getMore` commands, Lucene search latency, the busiest indexes, vector query types and open cursors. A count of open cursors that keeps growing can mean a cursor leak.

## mongod to mongot

Shows the search requests from the client side, collected from each `mongod`: search stages run, gRPC streams to mongot, the connection pool and request time.

If `mongod` runs search stages but mongot reports no commands, requests aren’t reaching mongot. These panels show the `mongod` services that match the **Environment**, **Cluster** and **Replica Set** filters. To see one `mongod`, select it in the **MongoDB Service** filter. If the filters don’t find it, [add mongot with the same labels as its mongod](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/mongodb-search.md#add-mongot-to-pmm).

## Indexing Throughput & Backpressure

Shows pending indexing and decoding work and how long batches and commits take. A queue that stays above 0 means mongot can’t keep up with the write rate.

## Lucene Storage & Merges

Shows the size of the indexes on disk, the largest indexes, segments per index and Lucene merges. More than 100 segments on one index points to a merge problem. Discarded merges were skipped because of low disk space.

## JVM

Shows heap usage, garbage collection pauses and off-heap buffers. Heap usage that keeps rising can lead to an OutOfMemory error. Long or frequent pauses slow down queries.

## System Resources

Shows CPU, load average, available memory, free space on the data path, disk queue length and major page faults on each mongot host. mongot pauses replication at 90% disk usage and resumes at 85%. Rising major page faults mean the index files don’t fit in memory.

## MongoDB Connection Pools

Shows the connections that mongot holds to MongoDB, and how much of each pool is in use. A pool close to 100% means mongot runs out of connections.

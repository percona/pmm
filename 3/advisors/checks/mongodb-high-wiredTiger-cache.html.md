> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Check WiredTiger cache size

## Description

This advisor warns if the configured WiredTiger cache size is greater than 50% of server memory. It skips `mongos`, which has no WiredTiger cache.

This is important because MongoDB uses the remaining available memory (filesystem cache) beyond its own storage engine cache to maintain connections, aggregation/sort operations, cursors, etc.

Keeping a non-default high cache size for WiredTiger can cause OOM (Out of memory) issues.

To avoid performance issues, see the [WiredTiger Storage Engine blog](https://www.mongodb.com/docs/manual/core/wiredtiger/#memory-use) to check and set the right value for your environment.

## Resolution

- Let WiredTiger use the default cache size of 50% of (RAM - 1 GB), OR
- Make sure that the **storage.wiredTiger.engineConfig.cacheSizeGB** value in the configuration file doesn’t exceed 50% of the server memory.

## Need more support from Percona?

Percona experts bring years of experience in tackling tough database performance issues and design challenges.

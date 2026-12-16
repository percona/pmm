> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# MongoDB write tickets at runtime

The `mongodb_write_tickets_runtime` check warns if the number of write tickets that MongoDB uses at runtime isn’t the recommended one.

## Description

Write tickets limit the number of concurrent write transactions into the storage engine. The `storageEngineConcurrentWriteTransactions` parameter sets the number of write tickets. Before MongoDB 6.0, the parameter was named `wiredTigerConcurrentWriteTransactions`, and later versions keep the old name as an alias.

The check reads the parameter with the `getParameter` command and the server version with the `buildInfo` command. The rule depends on the MongoDB version:

- **MongoDB 8.3 and later**: The parameter is an alias of `executionControlConcurrentWriteTransactions` and defaults to 128. MongoDB still adjusts the number of write tickets dynamically, unless `executionControlConcurrencyAdjustmentAlgorithm` is set to a value other than `throughputProbing`. The check warns only in that case.
- **MongoDB 7.0 to 8.2**: MongoDB adjusts the number of write tickets dynamically, up to 128. The check warns if the parameter is set to a value other than `0`, or `storageEngineConcurrencyAdjustmentAlgorithm` to a value other than `throughputProbing`, because either one fixes the number of tickets.
- **Earlier versions**: The default number of write tickets is 128. The check warns if the number is more than 128, because performance can drop if the number of write tickets is too high. Ideally, the number of tickets is based on the number of available CPUs.

To learn how MongoDB uses the parameter, read about [storageEngineConcurrentWriteTransactions](https://www.mongodb.com/docs/manual/reference/parameters/#mongodb-parameter-param.storageEngineConcurrentWriteTransactions) in the MongoDB documentation. To check the value that the startup options set, use the [MongoDB write tickets in the startup options](https://docs.percona.com/percona-monitoring-and-management/3/advisors/checks/mongodb-write-tickets.md) check.

## Resolution

For MongoDB 7.0 and later, remove the read ticket, write ticket and concurrency adjustment algorithm settings from the configuration file and from the command line, then restart `mongod`. These settings start with `executionControl`, `storageEngine` or `wiredTiger`, for example `executionControlConcurrentWriteTransactions`. Keep a setting only if MongoDB Support recommended it.

For earlier versions, set the number of write tickets to 128 or lower in one of these ways:

- run `setParameter` in `mongosh` to change the value right away, until the next restart:

  ```javascript
  db.adminCommand( { setParameter: 1, wiredTigerConcurrentWriteTransactions: 128 } )
  ```

- set it in the `setParameter` section of the configuration file, which keeps it after a restart. The change takes effect when you restart `mongod`:

  ```yaml
  setParameter:
    wiredTigerConcurrentWriteTransactions: 128
  ```

## Need more support from Percona?

Percona experts bring years of experience in tackling tough database performance issues and design challenges.

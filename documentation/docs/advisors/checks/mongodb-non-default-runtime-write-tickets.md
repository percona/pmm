# MongoDB write tickets at runtime

The `mongodb_write_tickets_runtime` check warns if the number of write tickets that MongoDB uses at runtime isn't the recommended one.

## Description

Write tickets limit the number of concurrent write transactions into the storage engine. The `storageEngineConcurrentWriteTransactions` parameter sets the number of write tickets. Before MongoDB 6.0, the parameter was named `wiredTigerConcurrentWriteTransactions`, and later versions keep the old name as an alias.

The check reads the parameter with the `getParameter` command and the server version with the `buildInfo` command. The rule depends on the MongoDB version:

- **MongoDB 8.3 and later**: The parameter defaults to 128 and is an alias of `executionControlConcurrentWriteTransactions`. MongoDB still adjusts the number of write tickets dynamically unless `executionControlConcurrencyAdjustmentAlgorithm` is set to something other than `throughputProbing`, so the check warns only in that case.
- **MongoDB 7.0 to 8.2**: MongoDB adjusts the number of write tickets dynamically, up to 128. Setting the parameter to any value other than `0`, or `storageEngineConcurrencyAdjustmentAlgorithm` to anything other than `throughputProbing`, replaces the dynamic adjustment with a fixed number of tickets, so the check warns about either.
- **Earlier versions**: The default number of write tickets is 128. The check warns if the number is more than 128, because performance can drop if the number of write tickets is too high. Ideally, the number of tickets is based on the number of available CPUs.

To learn how MongoDB uses the parameter, read about [storageEngineConcurrentWriteTransactions](https://www.mongodb.com/docs/manual/reference/parameters/#mongodb-parameter-param.storageEngineConcurrentWriteTransactions) in the MongoDB documentation. To check the value that the startup options set, use the [MongoDB write tickets in the startup options](mongodb-write-tickets.md) check.

## Resolution

For MongoDB 8.3 and later, remove every concurrency adjustment algorithm and read or write ticket setting, under any of its names (`executionControl...`, `storageEngine...` or `wiredTiger...`), from the configuration file and from the command line, then restart `mongod`. For MongoDB 7.0 to 8.2, remove the parameter and any `storageEngineConcurrencyAdjustmentAlgorithm` setting from the `setParameter` section of the configuration file and from the command line, then restart `mongod`. Keep the parameter only if MongoDB Support recommended it.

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

<div data-tf-live="01JKGYABNVYHQ8A91QNW69A9TP"></div><script src="//embed.typeform.com/next/embed.js"></script>

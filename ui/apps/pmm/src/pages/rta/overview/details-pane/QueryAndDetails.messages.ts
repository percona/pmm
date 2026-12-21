export const Messages = {
  titles: {
    operationId: 'Operation ID',
    elapsedExecTime: 'Elapsed exec. time',
    planSummary: 'Plan summary',
    databaseName: 'Database name',
    collection: 'Collection',
    operation: 'Operation',
    username: 'User name',
    dbInstanceAddress: 'DB instance address',
    clientAppName: 'Client app name',
    operationStartTime: 'Operation start time',
    dataCaptureTime: 'Data capture time',
    clientAddress: 'Client address',
    service: 'Service',
    command: 'Command',
    state: 'State',
    programName: 'Program name',
    rowsExamined: 'Rows examined',
    rowsSent: 'Rows sent',
    fullScan: 'Full scan',
    lockTime: 'Lock time',
    waitEvent: 'Wait event',
    queryId: 'Query ID',
    transactionStartTime: 'Transaction start time',
  },
  tooltips: {
    operationId: "The database's internal identifier for this operation.",
    operationIdMySql:
      'The ID of the MySQL connection that runs this statement. MySQL identifies connections, not statements, so consecutive statements on the same connection share this ID.',
    operationIdPostgreSql:
      'The pid of the PostgreSQL connection that runs this query, as in `pg_stat_activity`. Consecutive queries on the same connection share this ID.',
    elapsedExecTime:
      'How long this operation has been running. For a PostgreSQL session in the `idle in transaction` state, how long its transaction has been open.',
    planSummary:
      'High-level summary of how the database is executing this query. For example, using an index or scanning the full collection.',
    databaseName: 'The database/schema where this operation is running.',
    collection: 'The MongoDB collection targeted by this operation',
    operation:
      'The type of action the database is performing, such as query, insert, update, or command.',
    username: 'The database user who started this operation.',
    clientAddress:
      'The address of the application sending this query. Host and port for MongoDB and PostgreSQL, host only for MySQL.',
    service: 'The PMM service name for this database instance.',
    clientAppName:
      'The name of the application or driver that started this operation.',
    operationStartTime:
      'The exact timestamp when the database started executing this operation.',
    dataCaptureTime:
      'When PMM took this snapshot. Compare with Operation start time to calculate how long the operation has been running so far.',
    dbInstanceAddress:
      'The server hostname and port where this operation is running.',
    command:
      'The type of command the connection is executing, such as Query or Execute.',
    state:
      'The current state of the MySQL thread or PostgreSQL session that runs this statement.',
    programName:
      'The client program connected to MySQL that started this statement.',
    rowsExamined:
      'The number of rows the statement has examined so far. A high value relative to rows sent can indicate an inefficient query.',
    rowsSent: 'The number of rows the statement has returned so far.',
    fullScan:
      'Whether the statement performed a full table scan instead of using an index.',
    lockTime:
      'How long the statement has waited for locks, in milliseconds, from performance_schema LOCK_TIME. MySQL 8.0.28 and later count table and row lock waits but not metadata lock waits; MariaDB and older MySQL count table locks only. A wait is added only when it ends, so a statement that is still blocked shows about 0.',
    waitEvent:
      "What the PostgreSQL session is waiting for, as `wait_event_type`: `wait_event`. Shows Unavailable when it isn't waiting.",
    queryId:
      'The PostgreSQL query identifier, the same as `queryid` in `pg_stat_statements`. Set on PostgreSQL 14 and later when `compute_query_id` is enabled.',
    transactionStartTime:
      'When the current transaction started. A transaction that stays open holds its locks and keeps `VACUUM` from removing dead rows.',
  },
};

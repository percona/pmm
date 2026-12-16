> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# MySQL Replication Summary

This dashboard shows the replication state of MySQL and MariaDB replicas, including each channel of a multi-source replica.

Use the filters at the top to scope the view to a specific service or replication channel.

*Image: MySQL Replication Summary dashboard*

## Channel filter

Limits the [Replication channels](#replication-channels) row to the channels you select. Use this to focus on one source of a multi-source replica. An unnamed channel shows as **(default)**, and MariaDB calls channels named connections.

## IO Thread Running

Shows whether the IO thread is running. It only applies to a replica. The IO thread connects to the source, reads its binary log events and copies them to a local file called the relay log.

Use this to check that the replica gets changes from the source:

- **Yes**: the IO thread is connected and copying events. Nothing to do.
- **Connecting**: the IO thread can’t reach the source yet. Check the network and the replication user’s credentials.
- **No**: the IO thread stopped. To see why, check **Last IO errno** in the [Replication channels table](#replication-channels-table).
- **No value**: the host isn’t a replica.

The value comes from `SHOW REPLICA STATUS`. Before MySQL 8.0.22, the command is `SHOW SLAVE STATUS`.

On a multi-source replica, the panel shows **No** when the IO thread of any channel isn’t running. To find which channel, check the [Replication channels table](#replication-channels-table). Group Replication channels aren’t included.

## SQL Thread Running

Shows whether the SQL thread is running. It only applies to a replica. The SQL thread reads the events from the relay log and applies them to the replica. Depending on the binary log format, it re-executes the statements or applies the row changes.

Use this to check that the replica applies the changes it gets:

- **Yes**: the SQL thread is applying events from the relay log. Nothing to do.
- **No**: the SQL thread stopped. To see why, check **Last SQL errno** in the [Replication channels table](#replication-channels-table).

On a multi-source replica, the panel shows **No** when the SQL thread of any channel isn’t running. To find which channel, check the [Replication channels table](#replication-channels-table). Group Replication channels aren’t included.

## Replication Error No

Shows the number of the last error that stopped the SQL thread.

A common one is error 1062, duplicate entry: replication tries to insert a row that already exists on the replica, and the SQL thread stops to avoid data inconsistency.

## Read only

Shows whether the `read_only` variable is on for the host.

- **Yes**: only users with the `SUPER` or `CONNECTION_ADMIN` privilege can change data. On MariaDB, the privilege is `READ_ONLY ADMIN`. The replication threads still apply changes. Replicas usually run this way, so that no user changes data by mistake and breaks replication.
- **No**: the host isn’t read only.

## Replication Delay

Shows the delay configured for delayed replication, `SQL_Delay`, in seconds. A delayed replica applies each transaction at least this long after the source committed it. The default is 0.

To set the delay, stop replication, run `CHANGE REPLICATION SOURCE TO SOURCE_DELAY = N`, then start replication again. Before MySQL 8.0.23 and on MariaDB, the statement is `CHANGE MASTER TO MASTER_DELAY = N`.

## MySQL Replication Delay

Shows how many seconds the replica is behind the source: `Seconds_Behind_Source` minus the configured `SQL_Delay`, never below 0. Before MySQL 8.0.22, the value is `Seconds_Behind_Master`. It only applies to a replica.

Replication applies changes on the replica asynchronously, so the replica can fall behind. The main causes are:

- **Network round trip time**: a high-latency link always adds some lag.
- **Single-threaded apply**: the source applies changes in parallel, but a replica channel applies them one at a time, which limits its throughput. Group commit can help, but not in every case.
- **Many changed rows or expensive statements**: depending on the binary log format, `ROW` or `STATEMENT`, large changes or CPU-heavy statements slow the replica down.

More CPU or faster disks reduce lag, up to a point.

On a multi-source replica, the graph shows the channel with the highest lag. To see each channel, check [Replication lag by channel](#replication-lag-by-channel).

## Binlog Size

Shows the total size of the binary log files. Sources and replicas can both have them.

The binary log, or binlog, holds the events that describe database changes: `CREATE TABLE`, `ALTER TABLE`, inserts, updates, deletes and other changes. A replica’s IO thread reads it to replicate those changes.

MySQL starts a new binlog file when the current one reaches `max_binlog_size` or the server restarts, and removes old files after `binlog_expire_logs_seconds`. Before MySQL 8.0, the variable is `expire_logs_days`.

When you plan disk space, include the binlog files. Set a rotation policy that fits your disk, or store the binlogs on a separate disk.

## Binlog Data Written Hourly

Shows how much data was written to the binlog files each hour, over the last 24 hours. Use this to see how write-heavy your application is.

## Binlog Count

Shows the number of binlog files, on sources and replicas.

## Binlogs Created Hourly

Shows how many binlog files were created each hour, over the last 24 hours.

## Relay Log Space

Shows the total size of the relay log files, across all replication channels. It only applies to a replica.

The relay log is a set of numbered files that hold the events the replica still has to apply. It has the same format as the binlog. MySQL starts a new relay log file when the current one reaches `max_relay_log_size`, and deletes each file once the SQL thread has applied all its events.

A large value on its own isn’t a problem. If the value keeps growing, the replica can’t apply events as fast as it receives them. Check [MySQL Replication Delay](#mysql-replication-delay) as well.

## Relay Log Written Hourly

Shows how much data was written to the relay log files each hour, over the last 24 hours, across all replication channels.

## Replication channels

This row shows each replication channel of the selected services, including MariaDB named connections. Group Replication channels are on the [MySQL Group Replication Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-group-replication-summary.md) dashboard instead.

### Replication channels table

Shows each replication channel, with stopped channels first, from `SHOW REPLICA STATUS` or, on MariaDB, `SHOW ALL SLAVES STATUS`. Use this to find which channel stopped and why:

- **Source host**: the source that the channel replicates from
- **Threads**: **Running**, or which of the IO and SQL threads isn’t running. An IO thread that is still connecting counts as not running.
- **Lag**: `Seconds_Behind_Source` minus `SQL_Delay`, in seconds, and never below 0. It shows **NULL** when MySQL reports no value, for example while the SQL thread isn’t running.
- **SQL delay**: the configured `SQL_Delay` of the channel, in seconds
- **Last IO errno** and **Last SQL errno**: the last error of each thread, or 0 when there is none
- **Relay log space**: the size of the channel’s relay log files

### Replication lag by channel

Shows the lag of the 10 channels with the highest lag, in seconds. Use this to find which source the replica falls behind on. A line stops when the channel reports no lag: when its SQL thread isn’t running, or when its IO thread isn’t running and its relay log is fully applied. If a line stops, check **Replication threads by channel** to see whether that channel stopped.

### Replication threads by channel

Shows when the IO and SQL threads of each channel stopped, as a timeline. Use this to see how long a channel was down. A single **All channels** row means every channel ran without interruption. **No replication channels** means the selected services don’t replicate, for example because they’re sources.

### Relay log space by channel

Shows the relay log size of the 10 channels with the largest relay logs, in bytes. Use this to find the channel that the replica is slowest to apply. If one keeps growing, check **Replication lag by channel** for it.

### Applier lag by channel

Shows how long ago the original source committed each channel’s current transaction, in seconds, from `performance_schema.replication_applier_status_by_worker`. Each channel shows its slowest worker, and 0 when it’s idle. Use this when **Lag** shows **NULL**.

Only channels whose IO thread is running appear. A rising line means the channel falls behind, for example on a long transaction or a stopped SQL thread. To see why, check **Threads** and **Last SQL errno** in the [Replication channels table](#replication-channels-table). Needs MySQL 8.0 or later with GTIDs, and isn’t available for MariaDB.

## MySQL summary

Shows the version, uptime, queries per second, file handler use, and table cache settings and miss ratio of each selected service. Use this to compare services. Click a service name to open its [MySQL Instance Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-instance-summary.md) dashboard.

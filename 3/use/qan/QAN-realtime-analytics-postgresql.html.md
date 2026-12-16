> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Real-time Query Analytics for PostgreSQL

Technical Preview

Real-time Query Analytics for PostgreSQL is in [Technical Preview](https://docs.percona.com/percona-monitoring-and-management/3/reference/glossary.md#technical-preview) and is subject to change. Use it for testing and feedback, not on production or business-critical systems.

Use Real-time Query Analytics (RTA) to see what your PostgreSQL services are doing right now. RTA shows the sessions that are running, including the ones waiting for a lock and the sessions holding those locks.

RTA also supports MongoDB and MySQL, but shows different data for them. For those services, follow the [MongoDB instructions](https://docs.percona.com/percona-monitoring-and-management/3/use/qan/QAN-realtime-analytics.md) or the [MySQL instructions](https://docs.percona.com/percona-monitoring-and-management/3/use/qan/QAN-realtime-analytics-mysql.md) instead.

## Choose between RTA and QAN

Use RTA when you’re troubleshooting a problem as it happens. For example, if a table seems frozen, RTA shows the stuck query and what’s blocking it. The blocker is often a forgotten open transaction or a runaway `UPDATE`.

[Query Analytics (QAN)](https://docs.percona.com/percona-monitoring-and-management/3/use/qan/QAN-stored-metrics.md) works differently. It stores metrics for queries after they finish, so you can find slow, frequent or resource-intensive queries and spot trends over time. A query that’s still running, or that’s cancelled before it finishes, never shows up in QAN.

## Prerequisites

### Check that your server is supported

RTA works with PostgreSQL 12 and later. Some details depend on the version:

| Detail                                                                      | PostgreSQL 12         | PostgreSQL 13         | PostgreSQL 14 and later                  |
| --------------------------------------------------------------------------- | --------------------- | --------------------- | ---------------------------------------- |
| **Query ID** in the **Details** tab                                         | Shows **Unavailable** | Shows **Unavailable** | Shown when `compute_query_id` is enabled |
| How long a blocked session has waited, in the **Blocked by** pane           | Not shown             | Not shown             | Shown                                    |
| Lock waits of parallel workers, shown on the session that started the query | Not shown             | Shown                 | Shown                                    |

### Check the service requirements

RTA needs at least one PostgreSQL service monitored by PMM. If you haven’t set one up yet, [connect PostgreSQL to PMM](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/postgresql.md).

You need:

- **PMM Client 3.12.0 or later** on the host that monitors the service. That’s the host where you ran `pmm-admin add`, or PMM Server for a service added in the PMM UI. To check the version, run `pmm-admin status` there.

- **A monitoring user that can see every session.** RTA reuses the credentials of the service’s PostgreSQL exporter or QAN agent. A superuser sees every session. Any other monitoring user needs `pg_monitor` or `pg_read_all_stats`:

  ```sql
  GRANT pg_monitor TO pmm;
  ```

  Without it, RTA shows only the monitoring user’s own sessions, and a warning above the live table says so.

RTA doesn’t need `pg_stat_statements` or `pg_stat_monitor`. PMM Server’s own PostgreSQL service, `pmm-server-postgresql`, isn’t offered for RTA, because its sessions are PMM’s, not your application’s.

### Check your role

Starting and stopping RTA sessions requires the **Admin** role. Users with other roles can view sessions that an Admin has already started.

To check what each role can do, [review the standard role permissions](https://docs.percona.com/percona-monitoring-and-management/3/admin/roles/index.md).

### Review privacy implications

RTA displays query text as PostgreSQL reports it, which may include:

- literal values in `WHERE` clauses and `INSERT` or `UPDATE` statements
- credentials passed inside a query in a form that RTA doesn’t recognize, such as a secret passed to a function
- personal or confidential data used in query conditions

Any PMM user who can open the **Query Analytics > Real-time** page can see this data. If you use [access control](https://docs.percona.com/percona-monitoring-and-management/3/admin/roles/access-control/intro.md), a user sees only the services that match their roles. Consider your security requirements before you use RTA in production.

RTA displays what the server returns and exposes nothing beyond what `pg_stat_activity` already shows the monitoring user. Connection credentials and TLS material are redacted. PMM Client also replaces these passwords with `***` before it sends a query to PMM Server:

- the string constant after `PASSWORD`, as in `CREATE ROLE`, `ALTER ROLE` and user mapping options
- the password of a connection string inside a string constant, as `password=` or in a `postgresql://` URI, which `dblink` and `CREATE SUBSCRIPTION` take

## Start an RTA session

To start monitoring a PostgreSQL service:

1. Go to **Query Analytics** in the sidebar.

1. Select the **Real-time** tab. If sessions are already running, the tab opens the sessions list. Click **+ New session** there.

1. Select a PostgreSQL service from the **Cluster/Service** drop-down and click **Start session**. The drop-down groups services by database type, and the services of a cluster under the cluster’s name:

   *Image: Cluster/Service drop-down with PostgreSQL services grouped by cluster*

   The **Real-time sessions** list opens, with a row for each session you started.

1. To open the live query table, click the session’s name in the **Session** column. The table starts updating automatically.

1. (Optional) To watch more services at once, for example a primary and its replicas, select all of them in step 3. To add a service later, click **All sessions**, then **+ New session**.

The view shows one database type at a time, so you can’t combine PostgreSQL services with MongoDB or MySQL services in it.

## Find sessions that need attention

When something is slow or stuck, start with the live query table. It lists the sessions that are running a query or holding a transaction open, with the longest-running ones at the top. Idle sessions outside a transaction aren’t listed:

*Image: RTA overview for a PostgreSQL service, with Blocked by and idle in transaction labels*

To find the sessions behind your problem:

1. Start at the top of the table. A session with a high **Elapsed time** has been running for a long time and is a likely cause. For a session idle in transaction, **Elapsed time** is how long its transaction has been open.
1. Look for an **idle in transaction** label. Such a session runs nothing, but it keeps every lock its transaction took, which makes it the most common cause of a lock pile-up.
1. Look for a **Blocked by** label. It means that the session is waiting for a lock. To find what’s holding it, see [Find out what is blocking a query](#find-out-what-is-blocking-a-query).
1. If you’re watching several services, check **Host** to see which one the session is running on.
1. To see which database and user the session belongs to, click **Show/Hide columns** and add the **Database** and **User** columns.
1. When you’ve found the session, [investigate it](#investigate-a-query). If it has to stop right away, [stop it](#stop-a-problematic-query).

A parallel query is listed once, under the session that started it. On PostgreSQL 13 and later, that row also shows the lock waits of its parallel workers.

### Narrow down the sessions

On a busy server, the live query table can list many sessions at once. To narrow it down to the ones behind your problem:

1. If several sessions are running, select only the services you’re investigating in **Cluster/Service**.
1. If you’re investigating a lock problem, turn on **Blocked only**. The count next to the toggle shows how many sessions are waiting. Sessions that RTA couldn’t judge stay visible, so you don’t miss one.
1. To find specific queries, click **Show/Hide filters** and filter by query text, host, database, user, or a **Min** and **Max** elapsed time. To match several databases or users, separate them with commas.

The **Hide transaction control** toggle is available only for MySQL. On PostgreSQL, a session idle in transaction is often listed by its last query, such as `BEGIN`. Hiding it would hide the session that holds the lock.

### Pause the view

If a query you want to check keeps moving or disappears on the next refresh, pause the view:

1. Click **Pause**. The view stops updating, but PMM Client keeps collecting in the background.
1. Check the sessions you need. To see the latest data without resuming live updates, click **Refresh**. To keep a copy of what you see, [export it](#export-rta-data).
1. To go back to live updates, click **Resume**.

### Control the refresh rate

Use **Auto-refresh** to adjust how often the view updates, from 1 to 5 seconds. The default is 2 seconds. A faster refresh adds no load to your database, because it only sets how often your browser reads data that PMM Server already holds.

PMM Client reads sessions from the database every 2 seconds, and you can’t change this interval for PostgreSQL. Its query starts with `WITH pmm_agent_rta AS`. Query Analytics and the live table leave it out, so it doesn’t show up as part of your workload.

## Investigate a query

The **Details** tab of a session shows where its query comes from and what the session is doing:

*Image: Details tab of a running query, with its state, wait event, application name, query ID and transaction start time*

To check a session:

1. Click the session’s row. The view pauses while the pane is open, and the **Details** tab shows the session as it was when you clicked it. If live updates were running, they resume when you close the pane.
1. To check whether the query is still running, click **Refresh** in the pane.
1. To see newer values, close the pane and click the row again.

### Find out who sent a query

Stopping a problem query helps only until it runs again. To fix it at the source, find the application or person behind it:

1. In the session’s **Details** tab, check **Client app name**, **User name** and **Client address** to find the application and host that sent the query. **Client app name** is the `application_name` that the client sets when it connects.
1. Check **Database name** to see which database the query affects.

### Spot waits and long transactions

To find out what a session is doing, check these fields in its **Details** tab:

| Field                      | What it tells you                                                                                                              |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| **State**                  | The session’s state in `pg_stat_activity`, such as `active` or `idle in transaction`                                           |
| **Wait event**             | What the session waits for, as `wait_event_type: wait_event`. Shows **Unavailable** when the session isn’t waiting             |
| **Transaction start time** | When the session’s transaction began. A transaction that stays open holds its locks and keeps `VACUUM` from removing dead rows |
| **Query ID**               | PostgreSQL’s query identifier, the same value as `queryid` in `pg_stat_statements`                                             |

For example, a **Wait event** of `Lock: transactionid` means that the session waits for another transaction’s row lock. `IO: DataFileRead` means that it reads from disk.

PostgreSQL sets the **Query ID** on PostgreSQL 14 and later when `compute_query_id` is enabled, which is the default when `pg_stat_statements` is loaded. A query that’s still waiting for a lock on a table it reads has no query ID yet, so the field shows **Unavailable**.

### See the full text of a long query

If a query has a **Truncated** label, RTA shows only its beginning, because PostgreSQL keeps only the first 1024 bytes of a query by default. To see more of long queries:

1. In the PostgreSQL configuration, raise `track_activity_query_size`.
1. Restart the server, because you can’t change this setting while it’s running.

### View raw data

The raw data is the complete `pg_stat_activity` row for the session. Use it to confirm exactly what the server reported, or to find a value that the **Details** tab doesn’t show, such as `backend_start` or `backend_xid`.

To view it, click the session’s row and open the **Raw data** tab. A password in the query is hidden here, as in the table.

## Find out what is blocking a query

When a session is waiting for a lock, it has a **Blocked by** label that names its blocker by process ID:

- If the session waits for another session’s transaction to end, for example for a row that session updated, the label names that session, even if it’s waiting too.
- Otherwise the session is queued for a lock, and the label names the root blocker: the session at the head of the chain, which isn’t waiting for anything and is the one to resolve.

The **Details** tab of a blocked session shows its blocker:

*Image: Details tab of a blocked session, showing the blocker's last query, its state and user, how long the session has waited, and the transaction queued ahead of it with its state, transaction age and statement*

To find the session to resolve:

1. Click the row of a session with a **Blocked by** label to open its **Details** tab.

1. Check **Blocked by**. It shows the blocker’s process ID and, on PostgreSQL 14 and later, how long this session has waited.

1. Check the sessions listed under **more transactions ahead**. They’re further along the chain:

   - If the named blocker isn’t waiting, they’re queued for the same lock. They clear on their own once the named blocker releases it.
   - If the named blocker is waiting too, they include the sessions that it waits for, and the one marked **Root** heads the chain. To see what the named blocker waits for, open its row.

If the label shows a number of transactions instead of a process ID, several sessions hold the lock independently. The pane shows one of them and lists the others under **more transactions holding it independently**, each marked **Root**. The waiting session stays blocked until you resolve all of them.

Only waits on heavyweight locks, the locks that `pg_locks` shows, have a blocker. If a waiting session has no **Blocked by** label, see [A waiting query has no Blocked by label](#a-waiting-query-has-no-blocked-by-label).

### Find out why the blocker holds the lock

Before you end a blocking session, check what it’s doing, so you know whether it’s safe to end it and who to contact about it. To find out:

1. Click the row of the blocked session to open its **Details** tab.
1. Check **Blocker state**, such as `active` or `idle in transaction`. It also shows how long the blocker’s transaction has been open. For a background process that reports no state, it shows the backend type.
1. Check **Blocker’s statement**. For an idle blocker, this is the last query it ran. That’s usually the one that took the lock, but an earlier query in the same transaction may have taken it instead.
1. Check **Blocker user** to find out who owns the blocking session.

### Get the waiting sessions running again

A waiting session continues as soon as the blocker that its **Blocked by** label names releases the lock. If that blocker is waiting too, it can’t finish until its own wait ends, so resolve the session that it waits for first. How to release a lock depends on **Blocker state**:

| Blocker state          | To release the lock                                                                                                                                                 |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `active`               | The blocker is still running a query. Its transaction releases its locks when it ends.                                                                              |
| `idle in transaction`  | Commit or roll back the blocker’s transaction. Until then, it keeps every lock it took.                                                                             |
| `idle`                 | The blocker holds a session-level lock, such as an advisory lock. Call `pg_advisory_unlock_all()` in that session, or end the session.                              |
| `prepared transaction` | The label reads **Blocked by prepared transaction**. Find the transaction in `pg_prepared_xacts`, then run `COMMIT PREPARED` or `ROLLBACK PREPARED` with its `gid`. |

An `active` or `idle in transaction` blocker can also hold a session-level lock. Ending its transaction doesn’t release that lock: release it in that session, or end the session:

*Image: Blocker panel for a session waiting on an advisory lock held by an idle session*

If you can’t release the lock from the application, [stop the blocker](#stop-a-problematic-query) instead.

## Stop a problematic query

Ending a session rolls back its open transaction, so be careful, especially with writes. To stop a query:

1. Click the row to open the **Details** tab.

1. Copy the **Operation ID**. It’s the backend process ID, `pid`, so consecutive queries on the same connection have the same ID.

1. Connect to your PostgreSQL instance and run one of these functions:

   ```sql
   -- Cancel the running query and keep the session
   SELECT pg_cancel_backend(<operation_id>);
   -- End the session and roll back its transaction
   SELECT pg_terminate_backend(<operation_id>);
   ```

To clear a lock pile-up, end the **Root** blocker, not the sessions queued behind it. A root blocker that’s idle in transaction runs no query to cancel, so end its session with `pg_terminate_backend()`.

## Export RTA data

You can export a snapshot of the current view to CSV. This captures queries that are still running and may never appear in QAN. For example, a long-running query that’s cancelled before it finishes never reaches QAN, because QAN only records queries that finish.

To export the current view:

1. Go to **Query Analytics > Real-time**.
1. Click **Pause**.
1. Apply any filters or sort order you want reflected in the export.
1. Click **Export**.

The export includes all records across all pages and is saved as `postgresql_rta_export_{timestamp}.csv`.

The file also includes these additional columns:

- `operation_id`: the backend process ID
- `pg_query_id`: PostgreSQL’s query identifier. A negative value starts with an apostrophe, `'`, so that spreadsheet applications don’t read it as a formula.
- `query_text_truncated`: whether the query text was cut short
- `blocking_conn_id` and `blocking_query`: the session blocking the query, when one session blocks it. For a prepared transaction, `blocking_conn_id` is `0`.
- `blocking_query_truncated`: whether the blocking query’s text was cut short

## Stop an RTA session

Each running session adds load to the monitored database and to PMM Server, so stop sessions you no longer need.

Click **All sessions** in the **Real-time** view. To stop one session, click **Stop** next to it. To stop several, select them and click **Stop selected**, or click **Stop all**.

## Known limitations

RTA for PostgreSQL has these limits:

- **You can’t manage PostgreSQL RTA with `pmm-admin`.** Start and stop sessions from the **Real-time** tab or the [Real-time Analytics API](https://percona-pmm.readme.io/reference/real-time-analytics).
- **The collect interval is fixed at 2 seconds.**
- **At most 1000 sessions are listed**, the longest-running ones first. PMM Client logs a warning when more sessions are active.
- **A finished query can stay in the view for up to about 30 seconds on an idle server.** PMM Client sends no update while nothing runs, so the last snapshot stays until the data expires.

## Troubleshooting

### Session won’t start

When a session can’t start, or stops collecting while it runs, its status shows **Error**, and the Real-time view shows the reason instead of an empty table. If other services in the view have queries, the reason shows in a banner above the live table. To fix it:

1. In the sessions list, hover over the **Error** status to see the reason. Either PMM couldn’t connect to PostgreSQL, or the server couldn’t run the RTA query.
1. Check the PMM Client version: run `pmm-admin status` on the host that monitors the service. If PMM Client is older than 3.12.0, upgrade it. A service with an older PMM Client doesn’t appear in the **Cluster/Service** drop-down.
1. Check that the service’s PostgreSQL exporter can connect, because RTA uses its credentials.
1. Check your role: only users with the **Admin** [role](https://docs.percona.com/percona-monitoring-and-management/3/admin/roles/index.md) can start or stop sessions. If you’re not an Admin, ask one to start the session.
1. Start the session again.

When the session can collect again, its status returns to **Running**.

### Other users’ sessions are missing

If the live table shows only the monitoring user’s own sessions, the monitoring user isn’t a superuser or a member of `pg_read_all_stats`. The session still starts, but a warning appears above the live table and on the session’s status in the sessions list:

*Image: Sessions list with a running PostgreSQL session and its warning in the tooltip*

To fix it:

1. Grant the monitoring user `pg_monitor` or `pg_read_all_stats`, as described in [Check the service requirements](#check-the-service-requirements).
1. Stop the RTA session and start it again.

### No queries appear

If your server is busy but the view stays empty, check that [the monitoring user can see other users’ sessions](#other-users-sessions-are-missing).

RTA sees only sessions that are running a query or holding a transaction open at the moment PMM Client collects. Idle sessions and queries that start and finish between two collections never show up. For those, use [Query Analytics](https://docs.percona.com/percona-monitoring-and-management/3/use/qan/QAN-stored-metrics.md).

### A waiting query has no Blocked by label

If a session seems to wait but has no **Blocked by** label, it isn’t waiting for another session’s lock. To find out what it waits for, check **Wait event** in its **Details** tab, for example `LWLock`, `IO` or `Client`.

### Lock details are missing for some sessions during a large pile-up

During a very large pile-up, some blocked sessions show only the root of their chain, or no blockers at all. This is expected: RTA limits the lock information it collects, and PMM Client logs a warning. All waiting sessions stay visible when **Blocked only** is on.

## Related topics

- [Real-time Query Analytics for MySQL](https://docs.percona.com/percona-monitoring-and-management/3/use/qan/QAN-realtime-analytics-mysql.md)
- [Real-time Query Analytics for MongoDB](https://docs.percona.com/percona-monitoring-and-management/3/use/qan/QAN-realtime-analytics.md)
- [Query Analytics overview](https://docs.percona.com/percona-monitoring-and-management/3/use/qan/index.md)
- [Connect PostgreSQL databases to PMM](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/postgresql.md)
- [Configuration issues](https://docs.percona.com/percona-monitoring-and-management/3/troubleshoot/config_issues.md)

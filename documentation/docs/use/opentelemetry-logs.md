# Logs and traces (OpenTelemetry)

PMM Server runs an OpenTelemetry (OTEL) Collector that receives logs, masks passwords and tokens in them, and stores them in ClickHouse. This page explains how to turn the collector on and off, how PMM limits the stored logs, and what PMM masks.

!!! warning "Technical Preview"
    Log storage is in [Technical Preview](../reference/glossary.md#technical-preview) and is subject to change. Use it for testing and feedback, not on production or business-critical systems.

PMM doesn't collect logs yet. Only a process inside PMM Server can send logs to the collector, on `127.0.0.1:4318`, so the log database stays empty until a later release. PMM doesn't store traces yet either.

## Turn log storage on or off

Log storage is on by default, on new installations and after an upgrade. The idle collector uses about 50 MB of memory. With an [external ClickHouse](../reference/third-party/clickhouse.md#prepare-the-otel-database-and-its-users), log storage stays off until you prepare the database and its users.

To turn log storage off, use one of these options:

- Set the environment variable [`PMM_ENABLE_OTEL=false`](../install-pmm/install-pmm-server/deployment-options/docker/env_var.md#feature-controls) and recreate the PMM Server container. The API can't override this variable.
- Send the settings to the [Change Settings API](https://percona-pmm.readme.io/reference/changesettings):

    ```sh
    curl -X PUT https://<pmm-server-address>/v1/server/settings \
      -H "Authorization: Bearer glsa_xxxxx" \
      -H "Content-Type: application/json" \
      -d '{"otel": {"collector_enabled": false}}'
    ```

To turn it on again, use `true` instead of `false`.

While log storage is off, PMM keeps the stored logs and doesn't delete old ones.

## Limit the stored logs

PMM Server checks the stored logs every two minutes and deletes whole days. The first two limits have environment variables too:

| Limit | Setting | Default | What happens |
|-------|---------|---------|--------------|
| Age | `logs_retention_days`, `PMM_OTEL_LOGS_RETENTION_DAYS` | 7 days | PMM deletes the days that are older. |
| Size | `max_disk_gb`, `PMM_OTEL_MAX_DISK_GB` | 100 GB | PMM deletes the oldest days until the logs fit. |
| Disk usage | `disk_pause_enabled` | On | PMM stops the collector while the disk is 80% full. |

To change the settings, use the [Change Settings API](https://percona-pmm.readme.io/reference/changesettings).

### Size limit

PMM never deletes the logs of today to stay under the size limit. If the logs of today alone are larger, PMM keeps receiving logs, and the metric `pmm_managed_otel_over_cap` is `1`.

Set `max_disk_gb` to a value that fits the volume, and leave space for metrics and Query Analytics (QAN) data.

### Disk usage limit

When a disk that stores the logs is 80% full, PMM stops the collector. The collector starts again when the usage is below 75%. In a PMM HA Cluster, it starts again only when all ClickHouse replicas answer. The limit counts all data on the disk, not only logs.

If the logs take at least half of the used space, PMM also deletes the oldest days until the usage is below 75%. It never deletes the logs of today for this.

If you set `disk_pause_enabled` to `false`, PMM doesn't check the disk, and logs can fill it.

## Check the status

To see whether PMM Server receives and stores logs, request the status as a user with the Admin role:

```sh
curl https://<pmm-server-address>/v1/otel/status -H "Authorization: Bearer glsa_xxxxx"
```

The most important fields are:

- `collector_running`: whether the collector of this PMM Server runs
- `last_error`: the most important problem, or an empty string
- `ingest_paused` and `ingest_pause_reason`: whether and why PMM stopped the collector
- `disk_bytes`: the disk space that the logs take

The reason for a pause is one of these values:

| Reason | Meaning | What to do |
|--------|---------|------------|
| `disk` | A ClickHouse disk is too full. | Free space, make the volume larger, or lower the limits. |
| `datasource_reads_logs` | The user of the Grafana ClickHouse data source can read the logs, so every user who can query this data source can too. | [Limit this user to the QAN database](../reference/third-party/clickhouse.md#restrict-the-clickhouse-data-source-to-a-read-only-user). |
| `foreign_table` | The table `logs` in ClickHouse isn't the one that PMM created. | [Use another database](../reference/third-party/clickhouse.md#prepare-the-otel-database-and-its-users). |

In a PMM HA Cluster, `collector_running` describes only the PMM Server that answers the request.

PMM Server also reports these metrics, which you can use in alert rules:

| Metric | Value |
|--------|-------|
| `pmm_managed_otel_ingest_paused` | `1` while PMM Server has stopped the collector for one of the reasons above |
| `pmm_managed_otel_over_cap` | `1` while the logs of today alone are larger than `max_disk_gb` |
| `pmm_managed_otel_cleaner_unreachable_replicas` | The number of ClickHouse replicas that didn't answer the last check |
| `pmm_managed_otel_dropped_partitions_total` | The number of days of logs that PMM Server deleted, by `reason`: `retention`, `cap` or `disk` |

In a PMM HA Cluster, only the leader sets these metrics.

## Delete all logs

To delete all stored logs, send this request as a user with the Admin role:

```sh
curl -X POST https://<pmm-server-address>/v1/otel:purge \
  -H "Authorization: Bearer glsa_xxxxx" -d '{}'
```

This doesn't change metrics or QAN data. The collector stores the logs that are still in its queue afterwards. To delete those too, turn log storage off and wait until `supervisorctl status otel-collector` shows `STOPPED` on each PMM Server, which can take up to a minute. Then purge the logs, and delete the directory `/srv/otelcol/server-queue` on each PMM Server.

## Masked secrets

The collector replaces passwords and tokens with `[REDACTED]` before it stores a log line. It looks for known forms in the text of the line, its severity and its event name, in the name and version of the scope, and in all attributes:

- **Names with a value**: `password=...`, `"token": "..."`, `api_key: ...`, `AWS_SECRET_ACCESS_KEY=...`, `--password ...`
- **Connection strings**: `postgres://user:...@host/db`, `user:...@tcp(host:3306)/db`
- **SQL statements**: `IDENTIFIED BY '...'`, `PASSWORD '...'`, `SET PASSWORD FOR ... = '...'`
- **Valkey and Redis commands**: `AUTH ...`, `requirepass ...`
- **HTTP headers and Grafana tokens**: `Authorization`, `Cookie`, `Bearer ...`, `glsa_...`

The collector also masks the whole value of an attribute whose name is a secret, such as `db.password`, `PGPASSWORD` or `private_key`.

!!! caution "Masking doesn't find every secret"
    Treat the stored logs as confidential.

The collector doesn't mask the following data:

- Passwords in free text, such as `the password is ...`
- Passwords that follow a short option, such as `mysql -p...`
- Values shorter than four characters without quotes, such as `password: abc`
- Values in SQL statements that aren't listed here, such as `INSERT INTO users VALUES (...)`
- Binary values, which PMM stores as Base64 text
- Names of attributes, and schema URLs
- Personal data, such as email addresses and card numbers

The collector can also mask too much. For example, it stores `--password is required` as `--password [REDACTED] required`.

## Delivery

The collector keeps up to 1 GB of accepted logs in a queue on disk, in `/srv/otelcol/server-queue`. The queue survives a restart of PMM Server. The collector sends the logs to ClickHouse in batches of at least 1 MB, or after 5 seconds. If ClickHouse is unavailable, the collector retries until ClickHouse accepts the logs. When the queue is full, the collector refuses new logs.

PMM starts the collector only when ClickHouse answers and its `otel_writer` user can see the logs table. PMM checks this every 30 seconds. Until then, for example after a restart of PMM Server, the collector accepts no logs, so set your OpenTelemetry clients to retry.

PMM can store a log line twice after a retry.

PMM changes or drops log lines with an unusual time:

- A line without a time gets the time when its sender read it.
- A line whose time is more than one day ahead gets the time when PMM Server received it. The original time is in the attribute `pmm.original_timestamp`.
- A line that is older than `logs_retention_days` isn't stored.

## Downgrade

You can't downgrade PMM Server. To return to an earlier version, restore a [backup](../install-pmm/install-pmm-server/deployment-options/docker/backup_container.md) that you made before the upgrade.

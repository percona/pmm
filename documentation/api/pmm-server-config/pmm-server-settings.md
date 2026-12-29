---
title: Configure PMM Server settings
slug: pmm-server-settings
category:
  uri: pmm-server-maintenance
position: 2
privacy:
  view: anyone_with_link
---

You can use the PMM Server Settings API to retrieve and update your PMM Server configuration programmatically. Use [Get settings](ref:getsettings) to check the current configuration, and [Change settings](ref:changesettings) to update it.

## Get current settings

```sh
curl -X GET https://<pmm-server-address>/v1/server/settings \
  -H "Authorization: Bearer glsa_xxxxx"
```

## Change settings

```sh
curl -X PUT https://<pmm-server-address>/v1/server/settings \
  -H "Authorization: Bearer glsa_xxxxx" \
  -H "Content-Type: application/json" \
  -d '{"data_retention": "2592000s"}'
```

## Field reference

### data_retention

Use this field to set how long PMM retains Prometheus and QAN data. You must express the value in seconds. If you use hours or minutes, the request will fail with an error.

| Format | Example | Supported |
|--------|---------|--------|
| Seconds | `2592000s` | ✔ |
| Minutes | `43200m` | ✘ |
| Hours | `720h` | ✘ |

Common values:

| Retention period | Value |
|-----------------|-------|
| 7 days | `604800s` |
| 30 days | `2592000s` |
| 90 days | `7776000s` |

### metrics_resolutions

Use this field to control how frequently PMM collects metrics. You can set high (`hr`), medium (`mr`), and low (`lr`) resolution intervals independently:

```json
{
  "metrics_resolutions": {
    "hr": "5s",
    "mr": "10s",
    "lr": "60s"
  }
}
```

### otel

Use this field to control how PMM Server stores logs and traces from OpenTelemetry (OTEL). PMM doesn't collect logs or traces yet, but the settings already apply to the collector and the database. To see the result, [check the status of log storage](ref:pmm-server-otel). Send only the fields that you want to change:

```json
{
  "otel": {
    "logs_retention_days": 14,
    "max_disk_gb": 50
  }
}
```

| Field | Default | Description |
|-------|---------|-------------|
| `collector_enabled` | `true` | Enables the OpenTelemetry Collector of PMM Server |
| `logs_retention_days` | `7` | Number of days to keep logs, from 1 to 365. PMM Server deletes older logs. |
| `traces_retention_days` | `7` | Number of days to keep traces, from 1 to 365 |
| `max_disk_gb` | `100` | Maximum size of the stored logs and traces, in GB. The minimum is 1. When they are larger, PMM Server deletes the oldest days. |
| `disk_pause_enabled` | `true` | Stops the collector when the ClickHouse disk is 80% full, until the usage is below 75% |

If you set `PMM_ENABLE_OTEL`, `PMM_OTEL_LOGS_RETENTION_DAYS` or `PMM_OTEL_MAX_DISK_GB` on PMM Server, a request that changes the matching field fails. In high availability (HA) mode, requests can't change `logs_retention_days` and `max_disk_gb`.

If PMM Server uses an external ClickHouse without its own passwords for the two log users, a request that sets `collector_enabled` to `true` fails.

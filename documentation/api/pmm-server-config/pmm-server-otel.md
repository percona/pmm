---
title: Check and delete stored logs
slug: pmm-server-otel
category:
  uri: pmm-server-maintenance
position: 5
---

PMM Server stores logs that it receives through OpenTelemetry (OTEL). Use the OpenTelemetry API to see whether this works and how much space the logs take, and to delete them. Both requests need the Admin role. This feature is in Technical Preview, and PMM doesn't collect logs yet.

To turn log storage on or off and to limit the stored logs, use the [`otel` settings](ref:pmm-server-settings).

## Get the status

```sh
curl -X GET https://<pmm-server-address>/v1/otel/status \
  -H "Authorization: Bearer glsa_xxxxx"
```

The response looks like this:

```json
{
  "collector_enabled": true,
  "collector_running": true,
  "disk_bytes": "3624",
  "last_error": "",
  "top_senders": [
    {
      "node_id": "pmm-server",
      "node_name": "pmm-server",
      "records": "120"
    }
  ],
  "datasource_reads_logs": false,
  "ingest_paused": false,
  "ingest_pause_reason": "",
  "disk_used_percent": 42
}
```

| Field | Description |
|-------|-------------|
| `collector_enabled` | Whether log storage is on in the settings |
| `collector_running` | Whether the OpenTelemetry Collector runs on the PMM Server that answers |
| `disk_bytes` | Disk space that the logs take, in bytes. In high availability (HA) mode, the space on the ClickHouse replica that stores the most. |
| `last_error` | The most important problem with receiving, storing or deleting logs, or an empty string |
| `top_senders` | Up to 5 nodes that sent the most log lines in the last hour, updated every minute |
| `datasource_reads_logs` | Whether every user who can query the ClickHouse data source in Grafana can read the logs, updated every minute |
| `ingest_paused` | Whether PMM Server stopped the collector to protect ClickHouse or the logs |
| `ingest_pause_reason` | `disk` when a ClickHouse disk is too full, `datasource_reads_logs` when the user of the Grafana data source can read the logs, `foreign_table` when the table `logs` isn't the one that PMM created |
| `disk_used_percent` | Used space of the fullest ClickHouse disk that stores logs, checked every two minutes |

## Delete all logs

This request deletes all stored logs. You can't undo it. It doesn't change metrics or Query Analytics data:

```sh
curl -X POST https://<pmm-server-address>/v1/otel:purge \
  -H "Authorization: Bearer glsa_xxxxx" \
  -H "Content-Type: application/json" \
  -d '{}'
```

Logs that are still in the queue of the collector are stored afterwards.

If the table `logs` in the configured ClickHouse database isn't the one that PMM created, PMM deletes nothing. The response is an error with the HTTP status `400`.

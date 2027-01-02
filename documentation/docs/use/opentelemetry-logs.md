# Logs and traces (OpenTelemetry)

PMM Server runs an OpenTelemetry (OTEL) Collector that receives logs, masks passwords, tokens and other secrets in them, and stores them in ClickHouse. This page explains how to turn the collector on and off, how PMM limits the stored logs, what PMM masks, and how to add your own rules.

!!! warning "Technical Preview"
    Log storage is in [Technical Preview](../reference/glossary.md#technical-preview) and is subject to change. Use it for testing and feedback, not on production or business-critical systems.

PMM doesn't collect logs yet. Only a process inside PMM Server can send logs to the collector, on `127.0.0.1:4318`, so the log database stays empty until a later release. PMM doesn't store traces yet either.

## Turn log storage on or off

Log storage is on by default, on new installations and after an upgrade. The idle collector uses about 50 MB of memory. With an external ClickHouse, [prepare the database and its users](../reference/third-party/clickhouse.md#prepare-the-otel-database-and-its-users) first. Log storage is on if the passwords of both users are set when PMM Server starts for the first time after the installation or the upgrade. Otherwise it is off: set both passwords, and then turn log storage on.

To turn log storage off, use one of these options:

- Set the environment variable [`PMM_ENABLE_OTEL=false`](../install-pmm/install-pmm-server/deployment-options/docker/env_var.md#feature-controls) and recreate the PMM Server container. The API can't override this variable.
- Send the settings to the [Change Settings API](https://percona-pmm.readme.io/reference/changesettings):

    ```sh
    curl -X PUT https://<pmm-server-address>/v1/server/settings \
      -H "Authorization: Bearer glsa_xxxxx" \
      -H "Content-Type: application/json" \
      -d '{"otel": {"collector_enabled": false}}'
    ```

To turn it on, use `true` instead of `false`. PMM Server first checks the space on the ClickHouse disks, and starts the collector within about a minute. While the [disk usage limit](#disk-usage-limit) is on, the collector doesn't start if PMM can't read the space on any disk, and the [status](#check-the-status) shows the reason.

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

If ClickHouse stores the logs on several disks, the fullest disk counts. When it is 80% full, PMM stops the collector and can delete old days from this disk, also when another disk has space. To prevent this, use disks with enough space for the logs, or set the age and size limits lower.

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
| `pmm_managed_otel_cleaner_unreachable_replicas` | The number of ClickHouse replicas that didn't answer the last check, or answered with an error. PMM goes on with the other replicas. |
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

The collector replaces passwords, tokens and other secrets with `[REDACTED]` before it stores a log line. It looks at every part of the line: the text, the attributes, the resource, the scope, the severity, the event name and the schema URLs.

!!! caution "Masking doesn't find every secret"
    Treat the stored logs as confidential.

In free text, PMM hides more or less of the line, depending on what it finds:

| What PMM finds | What it hides | Example |
|----------------|---------------|---------|
| A secret after a name or an option, such as `password=` or `--token` | Everything after the name, because nothing shows where the secret ends | `login failed for bob password=hunter2 from 10.0.0.5` becomes `login failed for bob password=[REDACTED]` |
| A complete token, such as `ghp_...`, or a match of your own pattern | Only the token or the match | `pushed with ghp_... to main` becomes `pushed with [REDACTED] to main` |

An AWS key ID is an exception: PMM hides the rest of the text too, because the secret key often comes next.

In a field with a secret name, such as the attribute `db.password`, PMM masks the whole value, also when it is a number, a list or an object. The other fields stay. PMM reads a JSON object in the text, or at the end of the text, as fields too. For example, `{"user": "bob", "password": "hunter2"}` becomes `{"user": "bob", "password": "[REDACTED]"}`.

PMM always masks the following secrets:

- **Values with a secret name**: `password=...`, `"token": "..."`, `api_key: ...`, `AWS_SECRET_ACCESS_KEY=...`, `Authorization: ...`, `Cookie: ...`
- **Tokens without a name**: AWS key IDs, private keys, JSON Web Tokens (JWT), password hashes, and the tokens of GitHub, GitLab, Slack, Grafana, Google, Stripe, npm, HashiCorp Vault and SendGrid
- **Commands**: `--password ...`, `mysql -p...`, `curl -u user:...`, `redis-cli -a ...`, `docker login -p ...`, `mysqlsh user:...@host`, `AUTH ...`, `requirepass ...`, also when the command and its arguments are in two fields, such as `"command": ["mysql"], "args": ["-p..."]`
- **SQL statements**: `IDENTIFIED BY '...'`, `PASSWORD '...'`, `SET PASSWORD ...`
- **Connection strings**: `postgres://user:...@host/db`, `user:...@tcp(host:3306)/db`, and the DSN of Percona Toolkit `h=host,u=user,p=...`

### Add your own rules

If your logs contain secrets that PMM doesn't know, such as badge numbers or the tokens of another service, add your own rules. The rules are in two lists:

| List | API field | What it holds | What PMM masks |
|------|-----------|---------------|----------------|
| **Names of fields** | `mask_names` | Names of fields, 2 to 64 letters, digits, `_`, `-` or `.`. Upper and lower case are the same. | In a field, the value. In free text, everything after the name. The name `badge_no` also applies to `user.badge_no`, but not to `badge_no2`. |
| **Patterns** | `mask_patterns` | Regular expressions in [Go syntax](https://pkg.go.dev/regexp/syntax), up to 500 characters | Only the match |

You can add up to 50 names and patterns together.

In a JSON log line, PMM compares a pattern with each value alone, without the name of its field. The pattern `"badge":[0-9]+` therefore finds nothing in `{"badge":4711}`. To mask the value of a field, add the name of the field, here `badge`, to **Names of fields**.

!!! danger "Never put a secret into a rule"
    The settings show the rules in clear text. Describe the form of a secret, such as `EMP-[0-9]{6}`, not the secret itself.

To add rules, log in as a user with the Admin role and follow these steps:
{.power-number}

1. Go to **Configuration > Settings > OTEL**.
2. In **Names of fields** and **Patterns**, enter one rule per line.
3. In **Sample text**, enter the text of a log line with a made-up secret, and select **Test rules**. PMM shows the text as it would store it, and saves nothing. For example, with the pattern `EMP-[0-9]{6}`, PMM stores `checked in EMP-123456 at gate 4` as `checked in [REDACTED] at gate 4`.
4. Check that no part of the secret is left. PMM hides only the match of a pattern, so the pattern must cover the whole secret. For example, `EMP-[0-9]{4}` leaves the last two digits of `EMP-123456`.
5. Test a few ordinary lines too. A pattern that matches too much, such as `.`, hides every line.
6. Select **Apply changes**. If PMM can't use a rule, it shows the reason under the field and saves nothing.

The collector restarts with the new rules within a minute, on every PMM Server of a PMM HA Cluster. If ClickHouse is unavailable, the collector stops and starts with the new rules when ClickHouse answers, so PMM accepts no logs with the old rules. The rules apply to the lines that it receives from then on, and don't change the stored logs. To remove those, [delete all logs](#delete-all-logs).

Your rules never change the IDs of the node, the service and the log source, or the record number in the log file. PMM needs them to find the logs.

To remove a rule, delete its line and select **Apply changes**. The built-in rules always stay.

#### Add rules with the API

To add rules with the API, send these requests as a user with the Admin role:
{.power-number}

1. Test the rules on a sample text. PMM returns the text as it would store it, and saves nothing:

    ```sh
    curl -X POST https://<pmm-server-address>/v1/otel:testMasking \
      -H "Authorization: Bearer glsa_xxxxx" \
      -H "Content-Type: application/json" \
      -d '{"text": "checked in EMP-123456", "mask_names": {"values": ["badge_no"]}, "mask_patterns": {"values": ["EMP-[0-9]{6}"]}}'
    ```

    The response is `{"text":"checked in [REDACTED]"}`.

2. Save the rules. This replaces the lists that you send, so include the rules that you want to keep:

    ```sh
    curl -X PUT https://<pmm-server-address>/v1/server/settings \
      -H "Authorization: Bearer glsa_xxxxx" \
      -H "Content-Type: application/json" \
      -d '{"otel": {"mask_names": {"values": ["badge_no"]}, "mask_patterns": {"values": ["EMP-[0-9]{6}"]}}}'
    ```

To remove your rules, send empty lists:

```sh
curl -X PUT https://<pmm-server-address>/v1/server/settings \
  -H "Authorization: Bearer glsa_xxxxx" \
  -H "Content-Type: application/json" \
  -d '{"otel": {"mask_names": {"values": []}, "mask_patterns": {"values": []}}}'
```

### What PMM doesn't mask

PMM can't recognize a secret that nothing marks. The following secrets stay readable, unless one of your rules matches them:

- Secrets in a sentence, such as `the password is ...`, or before their name, such as `... is the token`
- Secrets after a complete token or a match of your pattern, such as `hunter2` in `ghp_... hunter2`
- Secrets with only a space or a tab between the name and the value, such as `password abc`
- Values in SQL statements that aren't listed here, such as `INSERT INTO users (name, password) VALUES (...)`
- Arguments of a command in a field before the command, such as `{"args": ["-p..."], "command": "mysql"}`, if text follows the JSON object
- The `\connect user:...@host` command at the prompt of MySQL Shell
- Tokens of other services, and AWS secret keys without their name
- The later lines of a private key, if the sender makes a log line of each

The following data also stays readable:

- The names of fields
- Binary data that isn't text, which PMM stores as Base64
- Personal data, such as email addresses and card numbers

### Ordinary text that PMM masks

PMM can also mask too much. When an ordinary line looks as if it has a secret, PMM hides the end of it:

| Log line | What PMM stores |
|----------|-----------------|
| `the option --password is required` | `the option --password [REDACTED]` |
| `password=true user=bob` | `password=[REDACTED]` |
| `latency p=99,D=120ms` | `latency p=[REDACTED]` |
| `docker run --name mongo -p 27017:27017 image` | `docker run --name mongo -p [REDACTED]` |

PMM keeps `(using password: YES)` in MySQL errors.

## Delivery

The collector keeps up to 1 GB of accepted logs in a queue on disk, in `/srv/otelcol/server-queue`. The queue survives a restart of PMM Server. The collector sends the logs to ClickHouse in batches of at least 1 MB, or after 5 seconds. If ClickHouse is unavailable, the collector retries until ClickHouse accepts the logs. When the queue is full, the collector refuses new logs.

Set your OpenTelemetry clients to send many lines in one request. The collector writes each request to the disk before it accepts it, so the number of requests limits the speed, not the number of lines. On a test server, the collector kept up with 100 requests per second. With 150 requests per second, the queue grew.

PMM starts the collector only when ClickHouse answers and its `otel_writer` user can see the logs table. PMM checks this every 30 seconds. Until then, for example after a restart of PMM Server or a change of your [masking rules](#add-your-own-rules), the collector accepts no logs, so set your OpenTelemetry clients to retry.

PMM can store a log line twice after a retry.

PMM changes or drops log lines with an unusual time:

- A line without a time gets the time when its sender read it.
- A line whose time is more than one day ahead gets the time when PMM Server received it. The original time is in the attribute `pmm.original_timestamp`.
- A line that is older than `logs_retention_days` isn't stored.

## Downgrade

You can't downgrade PMM Server. To return to an earlier version, restore a [backup](../install-pmm/install-pmm-server/deployment-options/docker/backup_container.md) that you made before the upgrade.

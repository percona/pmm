> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# PMM data encryption

Percona Monitoring and Management (PMM) encrypts the credentials it stores in its internal database. These include database access credentials, TLS client certificates and keys, cloud credentials and backup location secrets. For the full list, see [What PMM encrypts](#what-pmm-encrypts).

## Default encryption

PMM automatically manages encryption using a keyset file located at `/srv/pmm-encryption.key`. PMM generates this file upon the initial launch of PMM 3 or when upgrading from the latest version of PMM 2.

PMM encrypts each value with AES-256-GCM and stores it with the `pmm1$` prefix. Each value records which key encrypted it, so PMM can still decrypt it during key rotation.

Each encrypted value is also bound to the field it is stored in. A value copied into another field, for example a password into a username, doesn’t decrypt there.

## What PMM encrypts

PMM encrypts these fields of its internal database (`pmm-managed`):

| Data                                                                                                                                                                     | Stored in                    | Encrypted fields                                                                       |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------- | -------------------------------------------------------------------------------------- |
| Service and agent credentials                                                                                                                                            | `agents`                     | `username`, `password`, `agent_password`                                               |
| Amazon RDS credentials                                                                                                                                                   | `agents.aws_options`         | `aws_access_key`, `aws_secret_key`                                                     |
| Microsoft Azure credentials                                                                                                                                              | `agents.azure_options`       | `subscription_id`, `client_id`, `client_secret`, `tenant_id`                           |
| MongoDB TLS client key                                                                                                                                                   | `agents.mongo_options`       | `tls_certificate_key`, `tls_certificate_key_file_password`                             |
| MySQL TLS client certificate and key                                                                                                                                     | `agents.mysql_options`       | `tls_cert`, `tls_key`                                                                  |
| PostgreSQL TLS client certificate and key                                                                                                                                | `agents.postgresql_options`  | `ssl_cert`, `ssl_key`                                                                  |
| Valkey TLS client certificate and key                                                                                                                                    | `agents.valkey_options`      | `ssl_cert`, `ssl_key`                                                                  |
| Backup location S3 credentials                                                                                                                                           | `backup_locations.s3_config` | `access_key`, `secret_key`                                                             |
| MongoDB users and keyfile of replica sets that [Operations for MongoDB](https://docs.percona.com/percona-monitoring-and-management/3/use/mongodb-operations.md) installs | `om_bootstrap_secrets`       | `mongodb_username`, `mongodb_password`, `key_file`, `admin_username`, `admin_password` |

Not encrypted, because they are not secret:

- CA certificates (`tls_ca`, `ssl_ca`): they only verify the database server’s certificate and are public.
- The SSH public key that can be set on AMI deployments: PMM writes it to the `authorized_keys` file, and it is public by design.
- Other settings and inventory data, such as addresses, ports, service names and labels.

Grafana stores its own secrets in its own database and encrypts them with its own key. To encrypt the PMM Client configuration file, see [Encrypt the PMM Client configuration file](https://docs.percona.com/percona-monitoring-and-management/3/admin/security/client_config_encryption.md).

## Use a custom encryption key

By default, PMM generates its own encryption key. To manage the key yourself, for example to keep it in your own secrets store, provide a custom key instead.

Set up the custom key before PMM encrypts any data, so before you start a new PMM 3 instance for the first time.

### Key format

If you provide your own key, it must be in the format PMM expects: a base64-encoded [Tink](https://developers.google.com/tink) keyset created from the `AES256GCMKeyTemplate`. A raw 32-byte value doesn’t work, so don’t create the key with a general-purpose tool such as `openssl rand`. If PMM can’t read the key file, it doesn’t start.

To get a key in the right format, generate it with the [Encryption Rotation Tool](#set-up-a-custom-key).

### Set up a custom key

To set up a custom key:

1. Generate the key with `pmm-encryption-rotation`, a tool that comes with PMM Server, so there’s nothing to install. Run it from the PMM Server Docker image:

   ```bash
   docker run --rm --entrypoint /usr/sbin/pmm-encryption-rotation percona/pmm-server:3 --generate-key > pmm-encryption.key
   ```

   This starts a temporary container, saves a new key to `pmm-encryption.key` in your current directory, and removes the container. The command doesn’t connect to any database, so you can run it before you start PMM Server.

   If PMM Server is already running, you can instead run `pmm-encryption-rotation --generate-key > pmm-encryption.key` inside its container.

1. Make the key file available inside the PMM Server container, for example on a mounted volume.

1. Set the `PMM_ENCRYPTION_KEY_PATH` environment variable to the path of the key file inside the container.

### Keep the key safe

PMM uses the custom key to encrypt and decrypt all credentials it stores. If you lose the key, PMM can’t decrypt those credentials. To avoid this:

- store the key securely and keep a backup of it outside PMM.
- in containers, set `PMM_ENCRYPTION_KEY_PATH` in the container configuration so it persists across restarts.
- test key rotation in a staging environment before you rotate the key in production.
- keep retired keys in the keyset, without `--prune`, until you have checked a rotation.
- if PMM Server doesn’t start because the key file is missing or was replaced, see [When PMM Server refuses to start](#when-pmm-server-refuses-to-start).

## HA clusters: use the same key on every node

In a [high availability (HA) cluster](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-HA-clustered.md), all PMM Server nodes share one PostgreSQL database, but each node reads the encryption key from its own local file. So every node must use the **same** key.

A node with a different key can’t decrypt the credentials that other nodes stored. PMM detects the mismatch and stops that node from starting. Otherwise, the node would send unusable credentials to PMM Clients, and monitoring would stop for those services.

The [PMM HA Helm chart](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-HA-clustered.md#manage-the-encryption-key) manages the shared key for you, including across upgrades and rescaling.

If you set up HA nodes yourself with the [HA variables](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/env_var.md#ha-variables):

1. [Generate a single key](#set-up-a-custom-key) for the whole cluster.
1. Copy the key file to `/srv/pmm-encryption.key` on every node, or to the path set in `PMM_ENCRYPTION_KEY_PATH`.
1. Back up the key file together with the rest of your cluster configuration.
1. Start the nodes.

If a node has a different key, it logs that the encryption key `cannot decrypt stored credentials` and doesn’t start. To fix it, copy the key file from a node that works to the same path on that node, then restart the node.

## Upgrade from PMM 3.11.0 or earlier

The first start after the upgrade re-encrypts every stored credential in the new format, with your existing key file. This includes the S3 credentials of backup locations and Valkey TLS certificates and keys, which earlier versions stored unencrypted.

After the upgrade, earlier PMM versions can’t read the stored credentials, so you can’t downgrade. To go back, restore the PMM data backup that you took before the upgrade.

### Prepare for the upgrade

Before you upgrade:

1. Back up the key file together with your PMM data. A database backup can’t be read without it. The key file is `/srv/pmm-encryption.key`, or the path in `PMM_ENCRYPTION_KEY_PATH`.

1. If PMM runs in [high availability mode](#ha-clusters-use-the-same-key-on-every-node), stop every node that runs the previous version before an upgraded node starts. Those nodes can’t read the re-encrypted credentials, and would send unusable credentials to PMM Clients.

   - With the PMM HA Helm chart, [stop the PMM Server pods before you run `helm upgrade`](https://docs.percona.com/percona-monitoring-and-management/3/pmm-upgrade/upgrade_helm_ha.md#prerequisites), instead of letting the chart upgrade them one at a time.
   - With nodes that you set up with the [HA variables](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/env_var.md#ha-variables), stop all PMM Server nodes, upgrade them, then start them.

1. If you rotated the key with PMM 3.9.0 or earlier, check that the previous key is still next to the key file, as `pmm-encryption_old.key` or `<name>_old.key` for a custom key path. If you deleted it or moved it to offline storage, put it back. PMM Server needs it to repair the credentials that the rotation corrupted.

### Start the upgraded PMM Server

During the first start, PMM Server saves the values it re-encrypts in a [migration backup file](#find-and-protect-the-migration-backup), exactly as they were stored. It also [repairs credentials that key rotation corrupted](#recover-from-a-corrupted-rotation) in PMM 3.9.0 and earlier, if the previous key is still next to the key file.

If PMM Server can’t decrypt the stored data, for example because the key file was replaced, it doesn’t start and changes nothing. The error lists the affected credentials. To fix this, [restore the original key file](#when-pmm-server-refuses-to-start) and restart PMM Server.

### Clean up after the upgrade

When PMM works again, check that `/srv/logs/pmm-managed.log` has no `cannot be recovered` warning. Then move the migration backup file and `pmm-encryption_old.key` to offline storage. The previous key is stored in plain text, and PMM Server reads it at every start. The values in the backup file may need that key.

### Find and protect the migration backup

PMM Server writes the backup to `pmm-encryption-migration-backup-<timestamp>-<digest>.json`, next to the key file. If that directory is read-only, for example for a key mounted from a secret, the file goes to `/srv`.

- If PMM Server can’t write the file, it refuses to start and changes nothing.
- If the first start is interrupted, the next start reuses the same file.
- Only the file’s owner can read it. It can hold secrets in plain text, so protect it like the database itself.

## When PMM Server refuses to start

PMM Server checks at every start that its encryption key is the key that the stored data was encrypted with, and that the stored credentials decrypt with it. It refuses to start, and changes nothing, in these cases:

- The key file is missing, but the database contains data encrypted with the key. PMM Server doesn’t generate a new key, because that would make the stored data unreadable.
- The key file contains a different key. The error lists the affected credentials. PMM Server detects a different key even before any credentials are stored.
- A stored credential doesn’t decrypt even though the key is right, because it is corrupted or was copied from another field. On a standalone server, it may also come from a database backup taken before the upgrade. The error lists the affected credentials.

If the key file is missing or different, restore the original key file, or point `PMM_ENCRYPTION_KEY_PATH` at it, and restart PMM Server. In [high availability mode](#ha-clusters-use-the-same-key-on-every-node), copy the key file from a node that works.

If the key file is the right one, the listed credentials themselves were changed. Restoring the key or [accepting a lost key](#recover-from-a-lost-encryption-key) doesn’t help. The PMM API isn’t available while PMM Server refuses to start, so restore the PMM data from a backup taken before they changed.

### Recover from a lost encryption key

If the original key is permanently lost, you can start a standalone PMM Server without it. You then re-enter the credentials that the lost key encrypted. This recovery isn’t available in high availability mode, because the other nodes still hold the key.

To start PMM Server without the lost key:

1. If the key file is missing, create a new key file in its place in the container that runs PMM Server:

   ```bash
   pmm-encryption-rotation --generate-key > /srv/pmm-encryption.key
   ```

   For a custom location, use the path in `PMM_ENCRYPTION_KEY_PATH`.

1. Restart PMM Server. It refuses to start, and `/srv/logs/pmm-managed.log` names the setting that accepts the loss for the current key, for example `PMM_ENCRYPTION_ACCEPT_KEY_LOSS=3749982648`.

1. Start PMM Server with that environment variable set to the value from the log. With Docker, re-create the container with the same data volume and add `-e PMM_ENCRYPTION_ACCEPT_KEY_LOSS=<ID from the log>`.

   PMM Server starts, keeps the values that it can’t decrypt in `pmm-encryption-migration-backup-<timestamp>-<digest>.json`, and logs the credentials it can’t recover, for example `agent <ID> password` or `backup location <ID> s3_config`.

1. Re-enter the credentials that the log lists:

   - `agent <ID> <field>`: re-enter the credentials of the service that the agent monitors, or remove and re-add the service. PMM Server restores the credentials for its own PostgreSQL database itself, and doesn’t list them.
   - `backup location <ID> s3_config`: go to **Backup > Storage locations**, edit the location, and enter its access key and secret key again.
   - `OM bootstrap secret <run ID> <field>`: the users and keyfile of a replica set that [Operations for MongoDB](https://docs.percona.com/percona-monitoring-and-management/3/use/mongodb-operations.md) installs. They matter only until PMM has registered the services of that replica set.

1. Remove `PMM_ENCRYPTION_ACCEPT_KEY_LOSS` from the container configuration. The setting accepts the loss only for the key that it names, so a key file that is replaced later is refused again.

If you find the lost key later, place it next to the key file as `pmm-encryption_old.key`, or `<name>_old.key` for a custom key path, and restart PMM Server. The credentials become readable again.

## Rotate the encryption key

Rotate the encryption key when it is compromised or as part of your regular security maintenance. The `pmm-encryption-rotation` tool generates a new key and re-encrypts all stored credentials with it.

The tool adds a new key to the keyset and makes it the primary key. The previous keys stay in the keyset, so all stored data stays readable during the rotation, and none of it is stored decrypted. The tool then restarts PMM Server, which re-encrypts the stored credentials with the new key.

PMM Server stops briefly during the rotation, so plan for a short gap in monitoring.

### Prepare a custom setup

Skip this section if you use the default key path and default database settings.

#### Custom key path

- Make sure `PMM_ENCRYPTION_KEY_PATH` points to the current key, so the tool adds the new key to the keyset that PMM Server uses.
- Make sure the `pmm` user, UID 1000, can write to the directory that contains the key file. Otherwise, the rotation fails with a `permission denied` error before it changes anything. Fix the permissions and run it again.

#### Custom database credentials or SSL

- Have the credentials or SSL settings for the PMM internal database ready to pass as options to the rotation tool. To list the available options, run `pmm-encryption-rotation --help`.

### Rotate the key

To rotate the key:

1. Log in to the container that runs PMM Server.

1. Run the rotation tool. If you use custom database credentials or SSL, add them as options:

   ```bash
   pmm-encryption-rotation
   ```

   Add `--prune` to remove the retired keys from the keyset, once the tool has checked that no stored data uses them.

   Pruning also removes keys that some values in the migration backup files need. While such files exist, add `--migration-backup-key-saved` as well, to confirm that you keep a copy of the current key file elsewhere. Otherwise, the tool refuses `--prune`.

1. If you installed PMM Server with the [Helm chart](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/helm/index.md#manage-the-encryption-key), restart the pod so the chart updates its backup copy of the key:

   ```bash
   kubectl delete pod pmm-0
   ```

1. Confirm that PMM is working: check that your services appear as connected in **Inventory > Services** and that metrics are visible in your dashboards.

### Rotate the key on HA nodes

Key rotation isn’t supported yet for the PMM HA Helm chart. The chart mounts the key from a read-only Kubernetes secret, which the rotation tool can’t replace.

If you set up HA nodes yourself with the [HA variables](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/env_var.md#ha-variables), all nodes must switch to the new key together. Rotate it on one node, then copy it to the others:

1. Stop PMM Server on every node except one. A node left running can’t read the values encrypted with the new key.
1. On the remaining node, [rotate the encryption key](#rotate-the-encryption-key) and add `--ha-other-nodes-stopped` to the command. Without it, the tool refuses to run in HA mode.
1. Copy the new key file from that node to every other node, using the same path.
1. Start the other nodes.

## Recover from a failed rotation

If PMM Server stops while `pmm-encryption-rotation` is running, your data remains intact. The keyset still holds the previous key, so all stored values stay readable.

To bring PMM back up and retry:

1. Restart `pmm-managed`:

   ```bash
   supervisorctl start pmm-managed
   ```

1. Run the rotation tool again.

If the tool exits with code `4`, PMM Server didn’t finish re-encrypting the stored values within the 2 minutes that the tool waits. Check `/srv/logs/pmm-managed.log` for the reason before you run the tool again, because each run adds another key to the keyset.

## Recover from a corrupted rotation

PMM versions before 3.9.1 contained a bug that corrupted certain credentials during key rotation: TLS certificates and keys and cloud credentials were encrypted more than once.

When you upgrade from such a version, PMM Server repairs these credentials automatically, with the previous key that the rotation left next to the key file.

After more than one such rotation, the key of the innermost layer is no longer available. PMM Server then logs a warning during the upgrade that names the affected agents. To fix them:

- if you have that key, place it at the `_old.key` path from the warning and restart PMM Server.
- otherwise, [re-add the affected services](https://docs.percona.com/percona-monitoring-and-management/3/troubleshoot/upgrade_issues.md#corrupted-credentials-after-encryption-key-rotation).

## Related topics

- [Encrypt the PMM Client configuration file](https://docs.percona.com/percona-monitoring-and-management/3/admin/security/client_config_encryption.md)
- [Upgrade issues](https://docs.percona.com/percona-monitoring-and-management/3/troubleshoot/upgrade_issues.md)

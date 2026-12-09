# Export PMM data with PMM Dump

PMM data dumps are compressed tarball files containing a comprehensive export of your PMM metrics and QAN data collected by PMM Server.

You can download these dataset files locally, or share them with Percona Support via an SFTP server. This enables you to share PMM data securely, which is especially useful when you need to troubleshoot PMM issues without providing access to your PMM instance.

PMM3 enables you to generate datasets straight from PMM UI. PMM 2.41 or older use the [standalone PMM Dump utility](https://docs.percona.com/pmm-dump-documentation/installation.html) instead.

## Access requirements

PMM Dump access is restricted based on user roles:

| User role | Can access PMM Dump | Can create datasets |
|-----------|---------------------|---------------------|
| Admin (with or without Grafana Admin) | Yes | Yes |
| Editor with Grafana Admin | Yes | Yes  |
| Editor without Grafana Admin | No | No |
| Viewer with Grafana Admin | Yes | Yes  |
| Viewer without Grafana Admin | No | No |

If you cannot see the **PMM Dump** option under **Help > Help Center** or receive access errors when trying to access it directly, check that your user account has the necessary permissions.

## Dump contents

The **dump.tar.gz** dump file is a .TAR archive compressed via Gzip. Here's what's inside the folders it contains:

 - **meta.json**: metadata about the data dump
 - **vm**: Victoria Metrics data chunks in native VM format, organized by timeframe
 - **ch**: Query Analytics (QAN) data stored in ClickHouse format, organized by row count
 - **log.json**: logs detailing the export and archive creation process. Passwords and credentials are automatically masked.

## Create a data dump

To create a dataset:
{.power-number}

1. From the main menu, click **Help > PMM Dump > Manage datasets**. If you don't see PMM Dump in the menu, your user account may not have sufficient permissions.
2. Click **Create dataset**.
3. Under **Services**, keep **All services** to export every monitored service, or choose **Only selected services** and pick the services to export.
4. Under **Time range**, set the start and end of the data to export. Times are in your PMM time zone, which the section names. A longer window makes a larger archive and a longer export.
5. (Optional) Under **Data to include**, turn on **Include Query Analytics (QAN)** to add QAN data to the metrics. QAN data includes query examples, which can contain data from your queries.
6. (Optional) Under **Security**, turn on **Encrypt the archive** and enter a password. PMM does not store it, and if you lose it you will need to create a new dataset. See [Encrypted dumps](#encrypted-dumps).
7. Under **Server load**, leave **Export even when PMM Server is busy** on unless you need to protect PMM Server during the export. When you turn it off, the export fails if PMM Server stays at or above 70% CPU or 80% memory for about 10 seconds, or reaches 90% CPU or memory.
8. Click **Create dataset**. The export runs in the background, and the dataset appears in the list as **Creating** until it is **Ready**. PMM Server runs one export at a time, so wait for a dataset in **Creating** to finish before you create another.

## Manage datasets

**Help > PMM Dump > Manage datasets** lists your datasets, newest first. Each row shows:

- **Status**: **Creating** (with when it started), **Ready**, or **Failed**. For a failed dataset, click **See what went wrong** to open its logs.
- **Services**: the services the dataset covers, or **All services**.
- **Data from**: the time window and its duration. Encrypted datasets are marked **Encrypted**.
- **Created**: when the dataset was created. Hover over it to see the exact time.

Click the download icon in a row to download its archive. The row menu (three dots) holds **Send to Support**, **View logs** and **Delete**. Download and Send to Support become available once a dataset is **Ready**.

To act on several datasets at once, select their rows and use **Download**, **Send to Support** or **Delete** above the table. If your browser asks, allow it to download multiple files.

Deleting a dataset removes its archive from PMM Server. Copies you already downloaded aren't affected. Deleting a dataset that is still being created doesn't stop its export.

## Encrypted dumps

Encrypt your dump when you want to protect sensitive data before sharing it externally, for example when [sending a dump file to Percona Support](#send-a-data-dump-to-percona-support).

When you encrypt a dump, PMM saves the file with an `.enc` suffix, for example `69d4df06-f87a-4cfe-aa7b-9a79d449a9b4.tar.gz.enc`. The encryption password is not stored by PMM so if you lose it, you will need to create a new dump.

PMM encrypts dump files using AES-256-CTR. To decrypt a dump, use the [pmm-dump CLI tool](https://docs.percona.com/pmm-dump-documentation/installation.html) or run the following `openssl` command:

```bash
openssl enc -d -aes-256-ctr -pbkdf2 -in dump.tar.gz.enc -out dump.tar.gz
```

When importing a non-encrypted dump, pass the `--no-encryption` flag to the pmm-dump CLI tool to skip the password prompt.


## Send a data dump to Percona Support

If you are a Percona Customer, you can securely share PMM data dumps with Percona Support via SFTP.
{.power-number}

1. From the main menu, go to :material-help-circle-outline: **Help > PMM Dump > Manage datasets**.
2. In the row of the dataset you want to send, open the row menu (three dots) and select **Send to Support**. To send several datasets, select their rows and click **Send to Support** above the table.
3. Fill in the [details of the SFTP server](https://percona.service-now.com/percona?id=kb_article_view&sysparm_article=KB0010247&sys_kb_id=bebd04da87e329504035b8c9cebb35a7&spa=1) that Percona Support gave you in your ticket: **SFTP server**, **Username**, **Password** and, optionally, **Directory**. Then click **Send**.
4. Update your Support ticket to let Percona know that you've uploaded the dataset on the SFTP server. If the dataset is encrypted, share its password in the ticket, never alongside the archive.

## Troubleshoot access issues

### PMM Dump is missing from the Help Center

Verify that your account has the Admin role or Grafana Admin privileges. Editor and Viewer roles without Grafana Admin cannot access this feature.

### A dataset fails while PMM Server is busy

If **Export even when PMM Server is busy** was off, the export stops when PMM Server stays busy, and the dataset shows as **Failed**. Its logs mention `terminated by exceeding max load`, or `terminated by exceeding critical load` when PMM Server reached 90% CPU or memory. Create the dataset again with **Export even when PMM Server is busy** turned on.

### A dataset stays in Creating

If PMM Server restarted while a dataset was being created, the dataset can stay in **Creating**. Delete it and create it again.

### Access denied messages appear

Your account lacks the permissions required for PMM Dump. Contact your administrator to request access.

### Password prompt appears when importing a non-encrypted dump

Pass the `--no-encryption` flag to the `pmm-dump` CLI tool to skip the password prompt.

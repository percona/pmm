# Export PMM data with PMM Dump

A PMM Dump dataset is a compressed archive of the metrics and Query Analytics (QAN) data that PMM Server collected.

You can download a dataset, or send it to Percona Support through SFTP. This way, Percona Support can investigate an issue without access to your PMM instance.

In PMM 3, you create datasets in PMM UI. In PMM 2.41 and earlier, use the [standalone PMM Dump utility](https://docs.percona.com/pmm-dump-documentation/installation.html).

<a id="access-requirements"></a>

## Check that you can use PMM Dump

Whether you can open PMM Dump, create datasets and download them depends on your role:

| User role | Can access PMM Dump | Can create datasets | Can download datasets |
|-----------|---------------------|---------------------|-----------------------|
| Admin, with or without Grafana Admin | Yes | Yes | Yes |
| Editor with Grafana Admin | Yes | Yes | Yes |
| Editor without Grafana Admin | No | No | No |
| Viewer with Grafana Admin | Yes | Yes | Yes |
| Viewer without Grafana Admin | No | No | No |

If you don't have access, ask your PMM administrator for the Admin role or Grafana Admin.

When [label-based access control](../admin/roles/access-control/intro.md) is on, you can download datasets only if one of your roles has no label filter, which lets you see all data. A dataset includes all the data of its services, including data that filtered roles hide. Service account tokens can't download datasets either while access control is on, because they aren't linked to a user whose roles PMM can check.

<a id="what-a-dataset-contains"></a>

## Check what a dataset contains

Before you share a dataset, check what's in it. A dataset is a `.tar.gz` archive that contains:

 - `meta.json`: metadata about the dataset, including the options it was created with. Tokens, cookies and passwords are masked.
 - `vm`: VictoriaMetrics data chunks in VictoriaMetrics native format, organized by timeframe
 - `ch`: QAN data in ClickHouse format, organized by row count
 - `log.json`: logs detailing the export and archive creation process. Passwords, including those in the ClickHouse and VictoriaMetrics addresses, are masked.

<a id="create-a-data-dump"></a>

## Create a dataset

To create a dataset:
{.power-number}

1. Go to **Help** and, on the **PMM Dump** card, click **Manage datasets**. If you don't see the card, check the [access requirements](#access-requirements).
2. Click **Create dataset**.
3. Under **Services**, keep **All services** to export every monitored service, or choose **Only selected services** and pick the services to export.
4. Under **Time range**, set the start and end of the data to export. The section shows which time zone the times use. A longer window makes a larger archive and a longer export.
5. Optional: under **Data to include**, turn on **Include Query Analytics (QAN) data** to add QAN data to the metrics. QAN data includes query examples, which can contain data from your queries.
6. Optional: to protect the data before you share it outside your organization, turn on **Encrypt the archive** under **Security** and enter a password. PMM doesn't store it, so if you lose it, you need to create the dataset again. To open it later, [decrypt the dataset](#decrypt-a-dataset).
7. Under **Server load**, leave **Export even when PMM Server is busy** on unless you need to protect PMM Server during the export. When you turn it off, the export fails if PMM Server stays at or above 70% CPU or 80% memory for about 10 seconds, or reaches 90% CPU or memory.
8. Click **Create dataset**. The export runs in the background, and the dataset appears in the list as **Creating** until it is **Ready**. PMM Server runs one export at a time, so wait for a dataset in **Creating** to finish before you create another.

<a id="manage-datasets"></a>

## Download or delete datasets

The **PMM Dump** page lists your datasets, newest first. Each row shows:

- **Status**: **Creating…** with the time it started, **Ready** or **Failed**. For a failed dataset, click **See what went wrong** to open its logs.
- **Services**: the services the dataset covers, or **All services**.
- **Data from**: the time window and its duration. Encrypted datasets are marked **Encrypted**.
- **Created**: when the dataset was created. Hover over it to see the exact time.

Click :material-download: in a row to download its archive. The :material-dots-vertical: row menu holds **Send to Support**, **View logs** and **Delete**. **Download** and **Send to Support** become available once a dataset is **Ready**.

To act on several datasets at once, select their rows and use **Download**, **Send to Support** or **Delete** above the table. If your browser asks, allow it to download multiple files.

Deleting a dataset removes its archive from PMM Server. Copies you already downloaded aren't affected. Deleting a dataset that is still being created also stops its export.

<a id="send-a-data-dump-to-percona-support"></a>

## Send a dataset to Percona Support

If you are a Percona customer, you can send datasets to Percona Support through SFTP.
{.power-number}

1. Go to :material-help-circle-outline: **Help** and, on the **PMM Dump** card, click **Manage datasets**.
2. In the row of the dataset you want to send, open the :material-dots-vertical: row menu and select **Send to Support**. To send several datasets, select their rows and click **Send to Support** above the table.
3. Fill in the [details of the SFTP server](https://percona.service-now.com/percona?id=kb_article_view&sysparm_article=KB0010247&sys_kb_id=bebd04da87e329504035b8c9cebb35a7&spa=1) that Percona Support gave you in your ticket: **SFTP server**, **Username**, **Password** and, optionally, **Directory**. Then click **Send**.
4. Update your Support ticket to let Percona know that you've uploaded the dataset on the SFTP server. If the dataset is encrypted, share its password in the ticket, never alongside the archive.

<a id="encrypted-dumps"></a>
<a id="encrypted-datasets"></a>

## Decrypt a dataset

PMM saves an encrypted dataset with an `.enc` suffix, for example `69d4df06-f87a-4cfe-aa7b-9a79d449a9b4.tar.gz.enc`. PMM encrypts it with AES-256-CTR.

To decrypt it, use the [pmm-dump CLI tool](https://docs.percona.com/pmm-dump-documentation/installation.html), or run this `openssl` command and enter the password:

```bash
openssl enc -d -aes-256-ctr -pbkdf2 -in dump.tar.gz.enc -out dump.tar.gz
```

## Troubleshoot PMM Dump

### The PMM Dump card is missing from the Help Center

Check that your account has the Admin role or Grafana Admin. Editors and Viewers without Grafana Admin can't use PMM Dump.

### A dataset fails while PMM Server is busy

If **Export even when PMM Server is busy** was off, the export stops when PMM Server stays busy, and the dataset shows as **Failed**. Its logs mention `terminated by exceeding max load`, or `terminated by exceeding critical load` when PMM Server reached 90% CPU or memory. Create the dataset again with **Export even when PMM Server is busy** turned on.

### A dataset stays in Creating

If PMM Server restarted while a dataset was being created, the dataset can stay in **Creating**. Delete it and create it again.

### Access denied messages appear

Your account doesn't have the permissions PMM Dump needs. What to do depends on what fails:

- **You can't open PMM Dump:** ask your administrator for the Admin role or for Grafana Admin.
- **You can create datasets but can't download them:** label-based access control is on and every role you have filters the data you see. Ask your administrator for a role without label filters, or ask someone who has one to download the dataset.
- **You use a service account token while label-based access control is on:** tokens can't download datasets then. Sign in as a user to download the dataset.

### Password prompt appears when importing a non-encrypted dataset

Pass the `--no-encryption` flag to the `pmm-dump` CLI tool to skip the password prompt.

### Revoke credentials from datasets created in PMM 3.11.0 or earlier

Datasets created in PMM 3.11.0 or earlier include the passwords of PMM's ClickHouse and VictoriaMetrics databases, and the login token of the user who created the dataset. Anyone who has the dataset can use them. If you shared such a dataset, revoke the credentials:
{.power-number}

1. Sign out all sessions of the user who created the dataset.
2. If the dataset was created through the API with a service account token, rotate that token.
3. If PMM Server uses an external ClickHouse or VictoriaMetrics, or runs in high availability mode, change their passwords and update PMM Server with the new ones.

## Related topics

- [Support diagnostics](../apps/support-diagnostics.md)
- [PMM Dump utility documentation](https://docs.percona.com/pmm-dump-documentation/index.html)

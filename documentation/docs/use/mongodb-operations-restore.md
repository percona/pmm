# Restore managed MongoDB clusters

!!! warning "Developer Preview"
    Operations for MongoDB is a Developer Preview feature. Use it for testing and feedback only, not in production.

Use Operations for MongoDB to bring a managed MongoDB cluster back to the state in one of its backups. This page explains what a restore replaces, how to run it, and what to do if it doesn't finish.

To take backups first, see [Back up managed MongoDB clusters](mongodb-operations-backup.md).

## What a restore replaces

A restore works on the whole cluster and replaces its current data with the backup's. You can't choose single databases or collections.

!!! danger "A restore deletes the current data"
    Everything written after the backup's restore point is lost. A restore can't be undone, and you can't cancel it after it starts.

The restore changes the cluster as follows:

- **Databases**: every database that the check lists is deleted. The ones that are also in the backup come back as they were at the restore point. The ones marked **Not in the backup** are deleted for good.
- **Users and passwords**: they become those of the backup. Users deleted since then can log in again, changed passwords are the old ones again, and users created since then are gone. Applications that stay connected during the restore can get `Unauthorized` errors until they log in again, so restart or reconnect them after the restore.
- **Roles**: they become those of the backup, with the privileges that they had then.
- **Collections of the `admin` database**: the ones that the backup doesn't have stay.

PMM brings back its own access to the cluster after the restore, so that it can go on managing and monitoring it.

## Prerequisites

To restore a backup, you need the [Admin role](../admin/roles/index.md). Other signed-in users can follow a restore: they click **Backups** in the cluster's **Backup** column, then **Show restore**. They don't see which databases, users, and applications it concerns.

Before you restore a cluster, make sure that:

- The backup is a full logical backup with the status **Done** or **Incomplete**. A restore of an incomplete backup doesn't bring back the collections that the backup lacks.
- No delete of the backup from PMM is unfinished. After such a delete, PMM doesn't know whether all files of the backup are still there, and it doesn't restore the backup.
- PMM installed Percona Backup for MongoDB (PBM) on the cluster, and every member that holds data runs the same PBM version, 2.18.0 or later. If a member runs an older one, uninstall PBM and install it again from PMM, then apply the backup settings. The settings and the backups are kept. If the PBM package was already updated on a host, only restart `pbm-agent` there.
- The storage settings are applied to PBM, and no other backup operation is open on the cluster.
- PBM doesn't report an operation that gave no sign of life. If the report names one, see [Go on after an operation that stopped](mongodb-operations-backup.md#go-on-after-an-operation-that-stopped).
- Every member is up, `pbm-agent` runs on every member that holds data, and the cluster has a primary.
- The cluster has the same feature compatibility version as when the backup was taken. If only the MongoDB major version differs, the report shows a warning and you can go on.
- PMM can block writes during the restore. This needs feature compatibility version 6.0 or later, and PMM's user on the cluster must have the right to switch the block. Without it you can still restore, but nothing stops the writes of applications. If the cluster doesn't enforce authentication, applications that log in may still write past the block.

You can restore a cluster even if **Back up this cluster** is off in its **Backup settings**.

### Prepare the applications

PMM can't stop the applications that use the cluster. Before you confirm the restore:

- Stop every application that uses the cluster, and jobs that start on a schedule. This includes applications that only read, because what they read during the restore is incomplete.
- If you still need data written after the restore point, export it. A backup that you take now also holds that data, but restoring it replaces the whole cluster again.
- Make sure that you can log in with a user and a password that existed when the backup was taken.

## Restore a backup

PMM first checks what the restore would change. The check changes nothing. To restore a backup:
{.power-number}

1. Go to **MongoDB > Operations > Fleet**, select the **Clusters** tab, and click **Backups** in the cluster's **Backup** column.
2. Open the actions menu in the backup's row and click **Restore**. If the action is disabled, hover over it to see why.
3. Read the report. It shows the time that the cluster goes back to, the databases that are deleted, the warnings, and how the cluster differs from the backup. If PMM can't block all writes, or can't tell, the warnings say so. If the backup can't be restored now, the report lists what to solve first. Solve it, then click **Check again**.
4. Click **Continue**. PMM checks every member. If the check is more than an hour old, run it again first.
5. Read the confirmation. If applications are connected, or if PMM can't tell, stop them and select the checkbox. If the cluster has a backup policy, choose whether its scheduled backups resume when the restore succeeds.
6. Type the phrase that the dialog shows, then click **Restore**. If nobody confirms within an hour, PMM cancels the restore and changes nothing.

You can close the dialog at any time after that, and PMM goes on with the restore. To open it again, open the actions menu in the cluster's **Backup** column and click **Show restore**. After the restore has ended, click **Show last restore** in the same menu. PMM shows its result until a newer restore begins. While the restore runs, the cluster shows **Restoring**, and its MongoDB monitoring is off.

Right before the restore starts, PMM checks the cluster once more. If there is a database that you didn't confirm, or something that prevents the restore, the restore fails without changing the data. PMM reads the list of databases again after it blocks writes, so that it also finds a database that an application created in the meantime. On a cluster with very many collections, this can take several minutes, and writes stay blocked while it runs.

If a member takes longer over a step than the step can need, the dialog names it and says since when. Before PMM sends the restore to PBM, each step has 10 minutes, and the ones that read what the cluster holds have 20. After that the restore fails, nothing is restored, and PMM allows writes again as described in [Write block](#write-block). After PMM has sent the restore, it waits for the member.

## Renamed and dropped collections

A collection that is renamed or dropped while a backup runs can affect a restore of that backup. PMM shows one or more of the following warnings in the report and in the confirmation:

| Warning | What to do |
|---------|------------|
| The backup may lack data of collections that were renamed while it ran | Take a new backup if the cluster still has the data. After a restore, check the documents of these collections yourself. |
| Collections can stop the restore after the current data is deleted | Choose another backup. If the restore stops, the cluster is only partly restored. |
| PMM could not tell | Treat the backup as if the warning applied, or choose another one. |

The list of backups shows only the first two warnings, not that PMM could not tell. A backup without a warning in the list can still have a risk, so click **Restore** and read the report. The check changes nothing.

To see the names of the collections, open the actions menu in the backup's row and click **Show collections at risk**. To avoid these warnings, don't rename or drop collections while a backup runs. This includes jobs that build a collection under a temporary name and then rename it.

## Documents that expire

MongoDB deletes documents automatically if their collection has a time to live (TTL) index or was created with `expireAfterSeconds`. A restore brings these documents back as they were in the backup. MongoDB then deletes the ones that expired since the backup, usually within about a minute after PMM allows writes again. If PMM can't block writes, or if the collection is in the `admin` database, MongoDB can delete them while the restore still runs. If PMM knows that the backup has such collections, the report, the confirmation, and the result name some of them.

PMM doesn't give this warning if its record of the backup is missing or lacks the indexes and options of a collection.

If you need the expired documents, prevent MongoDB from deleting them before you export them:
{.power-number}

1. Before you confirm the restore, connect to every member that holds data as a user with the `root` role who already existed when the backup was taken, and run the following command:

    ```javascript
    db.adminCommand({ setParameter: 1, ttlMonitorEnabled: false })
    ```

2. Restore the backup, then export the documents that you need.
3. Run the same command with `true` on every one of these members. After the restore, the user has the password from the backup. Until then, MongoDB deletes no expired documents on the cluster.

A restart of MongoDB also turns the deletion on again.

## Write block

PMM switches a write block on before the restore starts and off again after a restore that succeeds. The block usually starts about a minute after you confirm, because PMM checks the cluster once more first. What applications write until then can be lost or stay in the cluster, so stop them before you confirm. While the block is on, the writes that it holds back fail with the error `UserWritesBlocked`. Applications can still read, but what they read during the restore is incomplete.

The block has the following limits:

- Users who can bypass it, such as users with the `root` role, can still write. What they write during the restore can be lost or stay in the cluster.
- If the cluster's feature compatibility version is lower than 6.0, or PMM's user may not switch the block, the restore goes on without a block. The report and the confirmation say so before you start it, and also when PMM could not find out.
- If the cluster doesn't enforce authentication, the block holds back only applications that connect without logging in. Applications that log in may still write, whatever their rights, so stop them before the restore. The report and the confirmation say so, and also when PMM could not find out.
- PMM lifts only a block that it set itself.

What happens to the block after a restore fails depends on the data:

- **The restore surely never started**: PMM allows writes again by itself. It keeps the block if an earlier restore left the cluster partly restored, if an earlier abandoned restore may still run, or if the block was already kept on from an earlier restore.
- **The data may have changed**: the block stays on until a new restore succeeds or you allow writes again. The cluster shows **Write block on**.

### Allow writes again

!!! caution "Don't allow writes while a restore may still run"
    If PMM shows that the restore may still be writing, don't allow writes, neither in PMM nor with a command. Click **Resume** and wait until PMM knows how the restore ended, or restart `pbm-agent` on every member that holds data, which stops the restore.

Check the data first, because allowing writes doesn't repair it. To allow writes:
{.power-number}

1. In the cluster's **Backup** column, click **Backups**.
2. In the notice about the write block, click **Allow writes**, then confirm.

If PMM can't lift the block, connect to the primary as a user with the `root` role and run the following command. After a restore, this user has the password from the backup. PMM sees the change at its next scan:

```javascript
db.adminCommand({ setUserWriteBlockMode: 1, global: false })
```

If the cluster shows that writes are blocked, but not by PMM, PMM doesn't offer **Allow writes**. Find out whether somebody blocked them on purpose. If nobody did, run the same command.

## After the restore

When the restore is done, PMM compares collections, indexes, and the names of users and roles with the backup. It doesn't compare documents. The dialog says **The restore is done** and lists what to check.

Before you start the applications again:

- Check the users. Delete the ones that must not have access any more, and set the passwords that changed since the backup.
- Read the warnings, and check the collections and monitoring users that they name.
- Take a new backup.
- If the scheduled backups are on hold, resume them. See [After a restore](mongodb-operations-backup-schedules.md#after-a-restore).

## If a restore doesn't finish

If a restore fails, the cluster shows **Restore failed**. Open the restore to see what happened, the state of the data, and whether applications can write. The dialog offers only the actions that fit the state.

| State | What it means | What to do |
|-------|---------------|------------|
| **This restore did not change the data** | The restore stopped before it deleted anything. | Solve the problem that the dialog names, then click **Restore again**. To keep the data as it is, click **Abandon**. If you must install PBM or apply the backup settings first, also click **Abandon**, because PMM does neither while the restore is open. |
| **Partly restored: do not use this cluster** | The restore deleted data and didn't finish. | Click **Restore again**. If the dialog names a collection, or the backup has the warning that collections can stop the restore, choose another backup, because the same one can stop at the same place. |
| **PMM does not know whether the restore finished**, or **The restore may still be writing** | PMM lost sight of the restore, which can go on without it. | Bring back the hosts that are down and check that `pbm-agent` runs on every member that holds data, then click **Resume**. PMM follows the restore and doesn't send it a second time. Do this also if the dialog shows **Partly restored** as well. PMM offers **Restore again** only after it knows how the restore ended. |
| **The restore itself finished, but the work after it did not** | The data is restored, but PMM couldn't bring back its users, finish the comparison, or allow writes. | Solve the problem that the dialog names, then click **Resume** or **Compare again**. If the comparison keeps finding differences, click **Restore again**. If you accept the differences, click **Abandon**, then **Mark as repaired**. |

PBM can also hold another restore that was sent outside PMM. If the dialog names one, restart `pbm-agent` on every member that holds data. What to do next depends on your own restore:

- **It wasn't sent yet**: click **Restore again**.
- **It finished**: click **Resume**.

A restore that nobody confirmed, or that you cancelled before you confirmed it, changes nothing.

### Resume, restore again, or abandon

The actions do the following:

- **Resume** goes on where PMM stopped and never sends the restore a second time. PMM doesn't offer it for a restore that surely never started. In that state applications may have written to the cluster since, so a restore needs a new check and a new confirmation.
- **Restore again** opens the list of backups. A new check and a new confirmation follow, and the new restore replaces the failed one.
- **Abandon** ends PMM's work on the restore. It doesn't repair or undo anything, and it doesn't stop a restore that still runs. If the write block is on, choose whether applications can write again.

#### Abandon a restore that may still run

If PMM doesn't know whether a restore has ended, the restore can still run or start after you abandon it. PMM then marks the cluster as **Partly restored** or **May be partly restored** and refuses backups. After you abandon the restore:
{.power-number}

1. Restart `pbm-agent` right away on every member that holds data, also if another user than the default one runs it. This stops a restore that still runs, so the cluster can be left only partly restored.
2. If a host is down, restart `pbm-agent` there as soon as the host is back.
3. Keep the write block on until `pbm-agent` was restarted on every one of these members.
4. Restore a backup. If the report says that a restore gave no sign of life, first apply the backup settings again. See [Go on after an operation that stopped](mongodb-operations-backup.md#go-on-after-an-operation-that-stopped).

### Repair a partly restored cluster

A cluster that a restore left half done shows **Partly restored**. If PMM didn't see that data was deleted, but can't rule it out, the cluster shows **May be partly restored**. Treat both the same way. Don't use its data, and don't start the applications. PMM takes no backups of the cluster until it is repaired, so that a backup of incomplete data isn't mistaken for a good one.

To repair the cluster, restore a backup. If the last restore stopped at a collection, choose another backup. When the restore succeeds, the mark goes away.

If you repaired the data in another way, for example from an export, abandon the failed restore, click **Mark as repaired** in the cluster's list of backups, and type the phrase. PMM doesn't check the data. If the restore may still run, first restart `pbm-agent` on every member that holds data, because PMM doesn't remind you of it after you mark the cluster. If the write block is still on, also click **Allow writes**.

## Check what isn't supported yet

Restores of managed clusters have the following limitations:

- You can restore full logical backups only, not selected databases or collections.
- You can restore a backup only to the cluster that it belongs to.
- You can't restore to a point in time between two backups.
- You can't restore a cluster with more databases than PMM can read, because PMM can't say which ones the restore would delete.
- You can't cancel a restore that has started.

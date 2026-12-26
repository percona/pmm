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
- **Users and passwords**: they become those of the backup. Users deleted since then can log in again, changed passwords are the old ones again, and users created since then are gone.
- **Roles**: they become those of the backup, with the privileges that they had then.
- **Collections of the `admin` database**: the ones that the backup doesn't have stay.

PMM brings back its own access to the cluster after the restore, so that it can go on managing and monitoring it.

## Prerequisites

To restore a backup, you need the [Admin role](../admin/roles/index.md). Other signed-in users can follow a restore, but they don't see which databases, users, and applications it concerns.

Before you restore a cluster, make sure that:

- The backup is a full logical backup with the status **Done**.
- PMM installed Percona Backup for MongoDB (PBM) on the cluster, and every member that holds data runs the same PBM version, 2.18.0 or later. If a member runs an older one, uninstall PBM and install it again from PMM, then apply the backup settings. The settings and the backups are kept.
- The storage settings are applied to PBM, and no other backup operation is open on the cluster.
- Every member is up, and the cluster has a primary.
- The cluster has the same feature compatibility version as when the backup was taken.

You can restore a cluster even if **Back up this cluster** is off in its **Backup settings**.

### Prepare the applications

PMM can't stop the applications that use the cluster. Before you confirm the restore:

- Stop the applications that write to the cluster, and jobs that start on a schedule.
- If you still need data written after the restore point, export it. A backup that you take now also holds that data, but restoring it replaces the whole cluster again.
- Make sure that you can log in with a user and a password that existed when the backup was taken.

## Restore a backup

PMM first checks what the restore would change. The check changes nothing. To restore a backup:
{.power-number}

1. Go to **MongoDB > Operations > Fleet**, select the **Clusters** tab, and click **Backups** in the cluster's **Backup** column.
2. Open the actions menu in the backup's row and click **Restore**. If the action is disabled, hover over it to see why.
3. Read the report. It shows the time that the cluster goes back to, the databases that are deleted, the warnings, and how the cluster differs from the backup. If the backup can't be restored now, the report lists what to solve first. Solve it, then click **Check again**.
4. Click **Continue**. PMM checks every member. If the check is more than an hour old, run it again first.
5. Read the confirmation. If applications are connected, or if PMM can't tell, stop them and select the checkbox.
6. Type the phrase that the dialog shows, then click **Restore**. If nobody confirms within an hour, PMM cancels the restore and changes nothing.

You can close the dialog at any time after that, and PMM goes on with the restore. To open it again, open the actions menu in the cluster's **Backup** column and click **Show restore**. While the restore runs, the cluster shows **Restoring**, and its MongoDB monitoring is off.

Right before the restore starts, PMM checks the cluster once more. If there is a database that you didn't confirm, or something that prevents the restore, the restore fails without changing the data.

## Renamed and dropped collections

A collection that is renamed or dropped while a backup runs can affect a restore of that backup. PMM shows one of the following warnings in the list of backups, in the report, and in the confirmation:

| Warning | What to do |
|---------|------------|
| The backup may lack data of collections that were renamed while it ran | Take a new backup if the cluster still has the data. After a restore, check the documents of these collections yourself. |
| Collections can stop the restore after the current data is deleted | Choose another backup. If the restore stops, the cluster is only partly restored. |
| PMM could not tell | Treat the backup as if the warning applied, or choose another one. |

To see the names of the collections, open the actions menu in the backup's row and click **Show collections at risk**. To avoid these warnings, don't rename or drop collections while a backup runs. This includes jobs that build a collection under a temporary name and then rename it.

## Write block

PMM blocks the writes of applications before the restore starts and allows them again after a restore that succeeds. Applications can still read. Until then, their writes fail with the error `UserWritesBlocked`.

The block has the following limits:

- Users who can bypass it, such as users with the `root` role, can still write. What they write during the restore can be lost or stay in the cluster.
- If the cluster's MongoDB version can't block writes, the restore goes on without a block and shows a warning.
- PMM lifts only a block that it set itself.

If a restore fails after PMM blocked writes, the block stays on until a new restore succeeds or you allow writes again. The cluster shows **Writes blocked**.

### Allow writes again

Check the data first, because allowing writes doesn't repair it. To allow writes:
{.power-number}

1. In the cluster's **Backup** column, click **Backups**.
2. In the notice about blocked writes, click **Allow writes**, then confirm.

If PMM can't lift the block, connect to the primary as a user with the `root` role and run this command. PMM sees the change at its next scan:

```javascript
db.adminCommand({ setUserWriteBlockMode: 1, global: false })
```

## After the restore

When the restore is done, PMM compares collections, indexes, and the names of users and roles with the backup. It doesn't compare documents. The dialog says **The restore is done** and lists what to check.

Before you start the applications again:

- Check the users. Delete the ones that must not have access any more, and set the passwords that changed since the backup.
- Read the warnings, and check the collections and monitoring users that they name.
- Take a new backup.

## If a restore doesn't finish

If a restore fails, the cluster shows **Restore failed**. Open the restore to see what happened, the state of the data, and whether applications can write. The dialog offers only the actions that fit the state.

| State | What it means | What to do |
|-------|---------------|------------|
| **This restore did not change the data** | The restore stopped before it deleted anything. | Solve the problem that the dialog names, then click **Resume** or **Restore again**. If a new database stopped the restore, use **Restore again**, because **Resume** stops at the same database. To keep the data as it is, click **Abandon**. |
| **Partly restored: do not use this cluster** | The restore deleted data and didn't finish. | Click **Restore again** and choose this or another backup. |
| **PMM does not know whether the restore finished**, or **The restore may still be writing** | PMM lost sight of the restore, which can go on without it. | Bring back the hosts that are down, then click **Resume**. PMM follows the restore and doesn't send it a second time. |
| **The restore itself finished, but the work after it did not** | The data is restored, but PMM couldn't bring back its users, finish the comparison, or allow writes. | Solve the problem that the dialog names, then click **Resume** or **Compare again**. If the comparison keeps finding differences, click **Restore again**. |

A restore that nobody confirmed, or that you cancelled before you confirmed it, changes nothing.

### Resume, restore again, or abandon

The actions do the following:

- **Resume** goes on where PMM stopped. If the restore wasn't sent to PBM yet, PMM checks the cluster again and then starts it.
- **Restore again** opens the list of backups. A new check and a new confirmation follow, and the new restore replaces the failed one.
- **Abandon** ends PMM's work on the restore. It doesn't repair or undo anything. If writes are blocked, choose whether applications can write again.

!!! caution "Abandoning doesn't stop a restore"
    If PMM doesn't know whether a restore has ended, the restore can still run or start after you abandon it. Restart `pbm-agent` on every member before you restore again. Keep writes blocked until the next restore is done.

### Repair a partly restored cluster

A cluster that a restore left half done shows **Partly restored**. Don't use its data, and don't start the applications. PMM takes no backups of the cluster until it is repaired, so that a backup of incomplete data isn't mistaken for a good one.

To repair the cluster, restore a backup. When the restore succeeds, the mark goes away.

If you repaired the data in another way, for example from an export, abandon the failed restore, click **Mark as repaired** in the cluster's list of backups, and type the phrase. PMM doesn't check the data. If writes are still blocked, also click **Allow writes**.

## Check what isn't supported yet

Restores of managed clusters have the following limitations:

- You can restore full logical backups only, not selected databases or collections.
- You can restore a backup only to the cluster that it belongs to.
- You can't restore to a point in time between two backups.
- You can't cancel a restore that has started.

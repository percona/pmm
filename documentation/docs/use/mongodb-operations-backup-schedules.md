# Schedule backups of managed MongoDB clusters

!!! warning "Developer Preview"
    Operations for MongoDB is a Developer Preview feature. Use it for testing and feedback only, not in production.

Use a backup policy to back up managed MongoDB clusters on a schedule and to delete the backups that you no longer need. A policy has a name and one or more rules. Each rule says when PMM takes a backup and which backups it keeps. Several clusters can share one policy.

## Prerequisites

Any signed-in PMM user can see the policies and the backup schedule of each cluster. To change them, you need the [Admin role](../admin/roles/index.md).

PMM backs up a cluster on a schedule only when it can back it up on demand. See the [prerequisites of a backup](mongodb-operations-backup.md#prerequisites).

## Create a backup policy

To create a policy:
{.power-number}

1. Go to **MongoDB > Operations > Backup policies** and click **New policy**.
2. Enter a name for the policy and for its first rule.
3. In **Back up**, choose how often the rule takes a backup, then set the time and the time zone. For any other schedule, choose **Cron expression** and enter five fields: minute, hour, day of month, month, and day of week. A rule can take at most one backup an hour.
4. In **Keep**, choose **The last backups** to keep a number of backups, or **Backups for days** to keep them for a number of days.
5. In **Start at most this late, in minutes**, set how long PMM tries to start a backup that can't start on time, for example because the cluster is busy. PMM skips the backup when that time passes, or earlier if the rule is due again.
6. To take backups on more than one schedule, click **Add rule**. For example, one rule can keep 7 daily backups, and another one 4 weekly backups.
7. Under **Clusters that use this policy**, choose [which clusters PMM backs up by this policy](#choose-which-clusters-use-a-policy).
8. Click **Save**.

When the clocks change, PMM takes a backup whose time doesn't exist on that day right after the change, and one whose time comes twice only the first time. A rule that runs every hour goes on every hour.

The policy takes no backups until a cluster uses it.

## Choose which clusters use a policy

You choose the clusters when you create a policy, and you can change the choice later:
{.power-number}

1. Go to **MongoDB > Operations > Backup policies** and click **Edit** next to the policy.
2. Under **Clusters that use this policy**, choose one of these options:

    | Option | Clusters that use the policy |
    |--------|------------------------------|
    | **No clusters yet** | None. |
    | **All clusters** | Every managed cluster, including the ones you add later. |
    | **Projects** | Every managed cluster of the projects you choose, including the ones you add later. |
    | **Selected clusters** | Only the managed clusters you choose. |

3. Check what the dialog says about the choice, then click **Save**. PMM saves the policy and the choice together.

A cluster uses the policy that is set for the cluster itself. If none is set, it uses the policy of its project, and then the one for all clusters. This has the following effects:

- Only one policy can be the one for all clusters, for a project, or for a cluster. If another policy has that place, yours replaces it, and the dialog names it.
- With **All clusters** or **Projects**, a cluster or a project that has a choice of its own keeps it, also if the choice is **No scheduled backups**. The dialog lists them. To make them use this policy too, select them in the list.
- A cluster that you take off a policy goes back to the policy of its project or to the one for all clusters. The dialog says which one that is. The backups that the first policy took stay until you delete them.

PMM doesn't delete old backups of a cluster that begins to use the policy until you [allow the first deletion](#allow-the-first-deletion).

If someone else changes the policy of one of these clusters or projects while you edit, PMM doesn't save your changes and asks you to repeat them.

## Choose the policy of one cluster

To choose the policy from the cluster:
{.power-number}

1. Go to **MongoDB > Operations > Fleet** and select the **Clusters** tab.
2. In the cluster's **Backup** column, click **Backups**, then **Backup schedule**.
3. Choose the policy in **Backup policy**. The dialog shows each rule and when its next backup is due.

A policy takes no backup for a time that passed before you chose it. The same applies after a pause ends, and after a rule changes its schedule or is switched on again.

To stop the scheduled backups of one cluster for a while, turn on **Pause scheduled backups of this cluster**. PMM then also deletes no old backups of the cluster.

## Check the scheduled backups

The **History** in the **Backup schedule** dialog shows what happened at each time that a backup was due. Times are in the time zone of your browser, which the dialog names:

| Result | Meaning |
|--------|---------|
| **Done** | PMM took the backup. The list of backups shows any warnings. |
| **Running** | PMM is taking the backup. |
| **Waiting to start** | The backup can't start yet. PMM tries again until the rule's start limit passes. |
| **Skipped** | The backup didn't start in time, or a change of the schedule made it unnecessary. |
| **Missed** | PMM wasn't able to start the backup at all, for example because PMM wasn't running. |
| **Cancelled** | Someone cancelled the backup before it started. |
| **Failed** or **Abandoned** | PMM began, but didn't see a good backup. |

To see the operation of a backup, click **Show**. Only administrators have this button.

If something needs your attention, the **Backup** column on the **Clusters** tab shows it:

| Message | Meaning |
|---------|---------|
| **Backups on hold** | A restore stopped the scheduled backups. |
| **Backups paused** | Someone paused the scheduled backups of the cluster. |
| **No scheduled backups** | The cluster has a policy that can't work. The policy is off, none of its rules is on, backup is off for the cluster or for PMM, or the backup settings were never applied. |
| **Rule not read** | PMM can't read the schedule of a rule, so the rule takes no backups. Edit the rule in the policy. |
| **Schedule not read** | PMM can't read the backup schedule of the cluster. If the message stays, open the schedule, and choose the policy again or turn the pause on and off. |
| **Backups overdue** | A rule got no good backup for two due times. |
| **Scheduled backup failed**, **not good**, **skipped**, or **missed** | The last scheduled backup of a rule went wrong. **Not good** means that the backup is incomplete or that PBM shows it with an error. |
| **Old backups not deleted** | PMM failed to delete an old backup at least three times and tries again once a day, or PMM hasn't been able to delete old backups for an hour or more. The storage can fill up. |

To see the reason, point to the message. To open the backup schedule, click it.

## How PMM deletes old backups

PMM deletes a backup when its rule no longer keeps it. A rule that keeps a number of backups counts only good ones. A rule that keeps backups for days counts back from its newest good backup, not from today. The newest good backup of a rule therefore always stays, even if later backups fail. Failed and incomplete backups of a rule, and the ones of which a delete didn't finish, go once the rule has a newer good one.

A backup is good when Percona Backup for MongoDB (PBM) reports it as finished without an error and PMM read what it contains. If files disappear from the storage, PMM doesn't notice it until PBM reads the storage again. The backup then has a warning in the list of backups, and PMM doesn't restore it as long as PBM shows it with an error.

!!! caution ""
    A delete removes the backup from the storage and can't be undone.

PMM never deletes these backups by itself:

- a backup that it found in the storage
- a backup that you took on demand without a rule
- a backup of a rule that you removed, or of a policy that the cluster no longer uses
- a backup that PMM can't judge, for example because PBM shows it with an error

The **Backup schedule** dialog shows how many backups PMM can't judge. If you don't need them, delete them in the list of backups.

PMM also waits while the policy or the rule is off, while the schedule is paused or on hold, and while another backup operation runs on the cluster. An operation that stopped can hold up scheduled backups and deletions too. See [Go on after an operation that stopped](mongodb-operations-backup.md#go-on-after-an-operation-that-stopped). If something prevents the deletion for an hour, the **Backup schedule** dialog shows the reason. Resolve it, because the storage can fill up.

### Allow the first deletion

When a policy begins to apply to a cluster, the cluster can have backups that the policy doesn't keep, or that it stops keeping after the next good backup. PMM doesn't delete them until an administrator allows it. PMM asks again after a pause, a hold, or a change of the storage settings, and after a rule's schedule changed or the rule was switched on again. For a rule that keeps backups for days, it also asks when the first good backup comes after a gap that is longer than those days and in which the rule missed two or more backups in a row, or when the older backups no longer fit the cluster, for example after an upgrade of MongoDB.

To allow the deletion:
{.power-number}

1. In the cluster's **Backup** column, click **Backups**. An icon in the **Warnings** column marks the backups that wait.
2. Click **Backup schedule**, then **Allow deletion**.
3. Check how many backups PMM deletes now, how many it keeps for up to an hour because they were just checked for a restore, how many after the next good backup, and when the oldest and the newest of them were taken. Then click **Allow deletion of** with the number of backups. To delete nothing, click **Keep them**.

After you choose a policy, PMM first compares the backups of the cluster with it. Until then, the dialog says so instead of showing a number.

If you want to keep these backups, do nothing, or choose a policy that keeps more. PMM goes on deleting backups that become too old later.

## Change or delete a policy

A change of a policy applies to every cluster that uses it. If a rule keeps less after the change, PMM shows how many backups it deletes on each cluster, now and after the next good backup. To agree, click **Save and allow deletion of** with the number of backups. To go back without saving, click **Keep them**. If PMM can't check some of a cluster's backups at that moment, it saves the change and asks on that cluster later, in the same way as for [the first deletion](#allow-the-first-deletion).

If you remove a rule, PMM keeps its backups until you delete them.

You can delete a policy only when nothing uses it. To free it, edit the policy and choose **No clusters yet**. Clusters that PMM doesn't manage can use a policy too, and then PMM still refuses to delete it. The backups that the policy took stay.

## After a restore

A restore puts the scheduled backups of the cluster on hold, so that PMM doesn't replace good backups before you checked the restored data. To take scheduled backups again, open **Backup schedule** and click **Resume scheduled backups**.

If you want PMM to resume them by itself, select **Resume them when the restore succeeds** when you confirm the restore. The schedule then goes on after a restore that succeeds, and old backups age out as usual, so leave the option off if you want to check the data first.

## Next steps

- [Back up managed MongoDB clusters](mongodb-operations-backup.md)
- [Restore managed MongoDB clusters](mongodb-operations-restore.md)

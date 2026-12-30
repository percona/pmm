# Operations: writing an operation kind

This guide is for a feature epic that adds a managed-cluster operation (install, import,
sync, release, uninstall, user management, backup). The lifecycle framework in
`managed/services/om` runs the operation for you: a feature does not write driver code,
a state machine or SQL. It registers one **operation kind** - a declaration of knobs the
driver reads - and supplies a step catalogue and a check set. This document is the
contract that declaration must satisfy.

The framework ships no feature kind. The first real kind is install readiness (E0-S1);
this guide and a registered test kind (see [Worked example](#worked-example)) are what
later kinds follow.

## The model in one paragraph

A handler inserts one `checking` row and returns; it never runs checks or dispatches
work. On the HA leader, a single fenced driver (`Runner`, `operation_runner.go`) claims
non-terminal rows each tick and advances them one phase: it runs the kind's **check set**,
routes the result (block, await confirmation, or run), takes the kind's **lock set**
through the start gate, calls the kind's `onEnterRunning` hook inside the enter-running
transaction, then dispatches the kind's **steps** one at a time under a version-and-epoch
fence and records each result. Every mutation is a `version = version + 1 WHERE version =
$seen` CAS, so a second writer that saw the same version is fenced. All state is in
PostgreSQL; a failover resumes from the row.

## Register a kind

A kind is an `OperationKind` (`operation_kind.go`) added to the `OperationRegistry` the
`Service` holds (`WithOperationRegistry`). The driver looks a row's `kind` string up in
that registry; an unregistered kind is refused (`FailedPrecondition`), never run.

```go
reg.Register(om.OperationKind{
    Kind:                    "install",              // stored in om_operations.kind; negotiated with Extensions
    ConfirmsFor:             confirmsForTrigger,     // nil == never confirms
    CancellableWhileRunning: false,                  // true lets Cancel ask a running op to compensate
    Resumable:               true,                   // a failed op can Resume (same kind_version)
    AbandonOnFailure:        false,                  // true makes the driver abandon a failed op at once
    AgentNodes:              nil,                    // func(op) nodes whose pmm-agent the check needs; it fails early without one
    NonInterruptibleSteps:   map[string]bool{...},   // steps a cancel must defer past
    LockSet:                 installLocks,            // func(op) []LockResource - see Locks
    Steps:                   installSteps,            // func(op) []StepPlan - the catalogue
    Deadline:                30 * time.Minute,        // bounds queued and running waits
    ApprovalWindow:          0,                       // > 0 cancels an op left awaiting confirmation that long
    Attention:               installAttention,        // which attention reasons it is exempt from
    AuthMethods:             []string{...},           // the RPCs that start/confirm it (both-map, below)
    OnVerifyPending:         nil,                     // in-transaction hook on entering verify_pending
    OnEnterRunning:          installOnEnterRunning,   // in-transaction entry hook
    ReopenOnResume:          nil,                     // func(q, op) ([]StepKey, error): succeeded steps a resume runs again
    OnSucceeded:             installOnSucceeded,      // in-transaction success hook
    OnFailed:                nil,                     // in-transaction hook when a running op fails
    OnTerminal:              installOnTerminal,       // in-transaction non-success-terminal hook
})
```

The `kind` string is the lowercase value stored in `om_operations.kind` and negotiated
with Extensions: `install`, `import`, `sync`, `release`, `uninstall`, `settings_change`,
`pbm.install`, `pbm.uninstall`, `pbm.configure`, `backup.run`, `backup.delete`, `restore.check`,
`restore.run`, `cluster.allow_writes`.
It is **not** the API method name that starts it (`TriggerHostBootstrap`, `StartImport`,
`StartSync`, ...); a ticket that says "`StartSync`" means the API method for kind `sync`.

## The driver and its seams

The driver (`Runner`) depends on three injected interfaces (`deps.go`), so a feature
plugs its real implementations in without touching the loop; tests use fakes:

| Seam | Supplies | Filled by |
|------|----------|-----------|
| `CheckProvider.CheckInputs(ctx, op, kind)` | the kind's `CheckSet`, the current facts and their ages | E0-T4 (scans / health projection) |
| `StepExecutorProvider.Executor(op, kind)` | the `StepExecutor` that runs steps on the host | E0-T3 (run contract) |
| `ScanRequester.RequestScan(opID, profile, key)` | a scan request for a stale or over-age report | E0-T4 |

A feature kind never calls these directly. It declares the facts (in its `CheckSet`) and
the steps (in `Steps`); the provider the running server wires in produces the values. A
step whose effect is a fresh reading may still request a scan through a dependency of its
own executor, as the backup-agent kinds' `refresh_backup_state` step does.

## Check sets and stale reports

A `CheckSet` (`operation_checkset.go`) is the kind's declared `Facts` and blocking
`Rules`. Each `CheckFact` names a fact, its `MaxAge`, and whether it is `Secret`. A
`BlockingRule` reads a `CheckContext` (the cluster id and the non-secret fact values) and
returns a `RuleResult` that either passes or names what it blocks (`Blocked`, `Reason`,
`Path`).

- `report_digest` is computed by pmm-managed over exactly the declared **non-secret** fact
  values (`computeReportDigest`). A secret-typed fact that appears in the facts map is
  **rejected**, so it can never enter the digest, the report, or a log.
- `Digested` names facts the digest also covers **per subject, unaggregated**, though none
  must be present: a change to one between the review and the confirm makes the confirm
  stale. A `Digested` name the set declares secret is rejected like a secret fact.
- The driver reads facts from the fact source **before** the lock transaction, computes the
  digest, and inside the start-gate transaction recomputes and compares. A digest mismatch
  or an over-age fact issues a scan request through `ScanRequester` and returns the
  operation to `checking` (`CheckRescanRequested`); E0-T4 fulfils the request, a fake
  records it in tests. This ticket writes no scan row.
- The running server paces these requests: one per report every 30 s at most. When the run
  recorded under the report's key has ended, in any status, and the driver still asks, it asks
  again at once under a key of its own, `<report key>/<unix seconds>`, since om_inventory never
  runs a key's scan again: a member that comes back is read, and facts that aged out after a
  successful scan are read afresh.
- Any return to `checking` stamps `rescan_requested_at`, so the operation is judged on a
  reading collected after it. A stale confirm also drops the reviewed digest, so the rules
  judge the new facts: a change they accept awaits confirmation again under a fresh digest,
  and one they block fails the operation.
- A blocking rule fails the operation with its `Reason` as `error_code` and its `Path`, when
  set, as `error_fields.path`.

The first real check set, install readiness, is E0-S1.

A kind may record its operation with `rescan_requested_at` set, as the backup-agent kinds
(`pbm.install`, `pbm.uninstall`, `pbm.configure`, `backup.run`, `backup.delete`, `restore.check`, `restore.run`) do: the driver then judges the check
only on a reading collected after that time, so a new operation never passes or fails on
facts an earlier check read, and each fact's `MaxAge` at Confirm counts from that reading.
A repeated trigger that returns the open operation leaves it as it stands, with no new
request.

## The start gate

Every edge into `running` (from `checking`, `queued`, `awaiting_confirmation`) goes
through the one `startGate` (`operation_startgate.go`), in one transaction, in this order:

1. **Opening CAS** - `SET version = version + 1 WHERE status = <from> AND version = $seen`,
   and for a confirm **also** `AND report_digest = $seen AND params_revision = $seen`. This
   single bump claims the attempt; it does not yet set the final status.
2. **Acquire the lock set** via `om_acquire_locks` (the gate is the only caller).
3. **Attention gate** - a local read of active `om_attention` under the held locks (below).
4. **Recheck** under the locks - re-read base state and re-run the blocking rules against
   the pre-transaction facts snapshot; a confirm binds the sealed `params` revision and does
   **not** re-read live settings.
5. Set `running` and commit.

Two failures are distinct, and a feature author must understand both:

- **Opening CAS matches zero rows** (`StartRejected`) - the caller's reviewed view is stale
  or a second writer advanced the row. **Nothing changes**; the revision stays valid, so a
  fresh confirm against the current view still works.
- **Stale input under the locks** (`StartStaleInput`) - the CAS passed but the re-read shows
  the world moved. The same transaction **releases the locks it took**, returns the operation
  to `checking`, and **invalidates the revision** (bumps `params_revision`) so a replay of
  the old confirm cannot apply; it does not roll back.

A lock conflict (`om_acquire_locks` raises) aborts the transaction and a follow-up sets
`queued` (`StartQueued`); the attention gate blocking returns the op to `checking`
(`StartBlockedAttention`). `ResumeOperation` is the exception to the gate: same
`kind_version`, it keeps its existing locks, re-acquires nothing, and takes no new plan
snapshot.

## Locks

Acquire **only** through `om_acquire_locks`, and only in the start-gate transaction - never
a bare `SELECT ... FOR UPDATE` (it races the `om_locks_check` trigger). A kind's `LockSet`
returns `[]LockResource{{Kind, ID, Mode}}` with `Mode` `OmLockExclusive` or `OmLockShared`.
Mutating kinds take **exclusive** locks; **which** resources is kind-specific:

| Kind | Locks |
|------|-------|
| `install` | the **nodes** (no cluster or members exist yet; members are written at success) |
| `import` | preallocated **member** rows (the sealed plan carries the cluster and member UUIDs) |
| `sync` / `release` / `uninstall` | the **cluster + its existing members** |
| a member Sync *adds* | the **cluster (exclusive) + the target node** - no member lock (the row does not exist yet; it is inserted under the cluster lock) |
| `pbm.install` / `pbm.uninstall` / `pbm.configure` / `backup.run` / `backup.delete` / `restore.check` | the cluster's **`pbm_op`** resource only: they work through the backup agent and do not change MongoDB |
| `restore.run` | the **cluster** and its **`pbm_op`** resource, both exclusive: nothing else may touch the cluster while its data is replaced |
| `cluster.allow_writes` | none, as a failed restore holds the cluster's locks: its trigger locks the restore's row instead |

**Release matrix:** the generic lifecycle releases locks on `succeeded`, `cancelled`,
`rolled_back` and `abandoned`. An operation that failed while running **keeps** its locks until it
is resumed, which does not re-acquire them, or abandoned. The driver abandons the failed operations
of a kind with `AbandonOnFailure` itself, in the tick that fails them.

For a writer that is not an operation (a PMM backup job), use the **external hold API**
(`AcquireExternalHold` / `HeartbeatExternalHold` / `ReleaseExternalHold`,
`operation_external.go`): it inserts a row directly as `external` and takes the locks
idempotently (keyed by the job id). The driver never claims an `external` row.

## Confirmation

When a kind confirms (`ConfirmsFor` returns true for the trigger), the plan the confirm binds
is the `params` revision already sealed on the operation - sealed at the trigger, or, for a
kind that discovers its plan from the check facts, by its `SealPlan` hook during checking (see
below). At report time the driver seals only the reviewed `report_digest`, not `params`.
`ConfirmOperation` carries the reviewed `version`, `report_digest` **and** `params_revision`;
the opening CAS checks all three under `status = 'awaiting_confirmation'`, so the confirm binds
the reviewed plan and a plan that changed after review fails the CAS.

### Sealing a plan discovered during checking

Most kinds seal their whole plan at the trigger. A kind whose plan is not known until the
check facts arrive - import discovers a replica set's members by scanning its seed - sets the
optional `SealPlan` hook. The driver calls it each checking tick, before judging readiness:
returning `Changed` writes the kind's rewritten `params` and bumps `params_revision` (leaving
the operation checking so the next tick scans the newly sealed subjects); returning `Pending`
rescans, because the facts to seal from are not present yet; returning neither falls through to
readiness. `Pending` takes precedence over `Changed`, and `Params` is read only when `Changed`.
`SealPlan` **must reach a fixpoint** - once the plan is sealed for a fact set it returns
`Changed` false - or `params_revision` bumps every tick, the operation never converges, and
every bump invalidates a confirm the operator raised.

### A plan that follows PMM's records

A `release` seals its plan at the trigger and works out again which members hold a typed storage
key, as a `pbm.configure` can end while the release waits. Two optional hooks do that:

- **`Replan`** runs on each checking tick, after `SealPlan` and before readiness is judged. It
  returns the current plan, which bumps `params_revision`, or nil when it stays as it is.
- **`PlanStale`** runs under the locks as the operation starts. When it returns true the operation
  goes back to `checking` with its confirmation void, and is reviewed again with the new plan.

## Hooks

Five in-transaction hooks (`OperationHook`, `operation_kind.go`), `BeforeResolve` and `ReopenOnResume` let a
kind act without patching the driver. Each **must be idempotent** (recovery re-runs
transactions):

- **`OnVerifyPending`** runs in the transaction that moves the operation to `verify_pending`.

- **`BeforeLocks`** runs in the same transaction as `OnEnterRunning`, before the locks are taken, behind a savepoint: when the
  gate returns the operation to `checking`, what the hook did is undone. `restore.run` takes over from a failed
  restore here.

- **`OnEnterRunning`** runs inside the enter-running (start-gate) transaction, after the
  locks are taken, before any step. A create-kind writes its cluster/replica-set/member
  rows, the initial `pending` secrets and `planned` owned items here. The hook does **not**
  acquire locks (the gate already did). A hook that refuses the start returns a gRPC
  `status` error: the transaction rolls back, and a confirm answers with that error.
  Release and uninstall refuse here while backup-agent work is open on the cluster, and
  uninstall also while PMM's backup-agent items are live on a managed cluster. Release,
  uninstall, `pbm.uninstall` and `pbm.configure` restart their deadline here, since a confirm
  can come long after the trigger stamped it. `pbm.configure` also writes the settings it
  proposes here, refusing when the configuration they give differs from the one it sealed
  (see below).
- **`ReopenOnResume`** runs in the transaction that resumes a failed operation and names
  steps to run again. For each one whose newest attempt succeeded, the driver adds
  `attempt + 1` as `planned` under the current leader epoch and dispatches it under the fence
  like any step; the succeeded attempt keeps its record. A planned attempt stamped by an
  earlier leader is left `planned` and the next attempt goes out instead. A `planned` attempt
  holds no cancel back.
- **`BeforeResolve`** runs at the start of the transaction of a person's resume, abandon or cancel, before the
  operation moves. A gRPC `status` error refuses the action and is its answer. `restore.run` locks the cluster's
  row here, and refuses a resume of a restore that never started, that ended or whose write block is being lifted. Of the abandons, only one that
  would keep the block is refused while a lift is open, by `OnTerminal`.
- **`OnSucceeded`** runs in the transaction that moves the operation to `succeeded`.
- **`OnFailed`** runs in the transaction that moves a running operation to `failed`, by a step or by its deadline. A
  resume can still take that back.
- **`OnTerminal`** runs on every non-success terminal - `cancelled` (including the
  administrator-secret expiry cancel), `rolled_back` and `abandoned` (a `failed` operation
  keeps everything until it is resumed or abandoned) - so a kind can compensate:
  delete its own secrets and **soft-delete** the rows it created (stamp `removed_at` on the
  cluster **and** its replica sets and members, set `status = removed`; never `DELETE`).

### `pbm.configure`: a settings change applied by an operation

A cluster-scope `UpdateBackupStorage`, and `ConfigurePbm`, record a `pbm.configure` instead of
writing the cluster's settings. The trigger seals the proposed change (keys sent with it wait
in a `pending` secret the operation holds) and the configuration it gives: the rendered
document, which never holds a storage key, the id of the typed key the members get
(`key_ref`), its version and its observable digest. The plan (`GetBackupConfigurePlan`) is
computed when read and shows key states, never key values. When the key is the one PMM applied
before, its `impact` names the hosts that get it again, by the last scan and PMM's records, and
those where only the step can tell; with the key in place everywhere it says nothing of keys.

Storage keys typed in PMM are not offered yet: the settings refuse them unless
`PMM_DEV_OM_BACKUP_TYPED_KEYS` is set, which is for development only. What follows about them
describes the code behind it.

- **Confirm** (`OnEnterRunning`) re-renders from the settings with the proposal applied and
  refuses with a `FailedPrecondition` when the version differs, leaving the operation awaiting
  confirmation; otherwise it writes the proposal as one `settings_change` by the operation and
  promotes the pending keys, in the start gate's transaction.
- **The PBM release**: `pbmOldestRestorable` is the oldest release PMM restores with. An install's
  default and the import report's recommendation are that constant, and `InstallPbm` refuses an
  older release. An install recorded for an older one fails with `pbm_version_too_old`, in its
  readiness check or before the next member step it would send, and never changes its release; a
  new install brings the members it left to the default. That covers a host that may still be
  installing because the answer to a send was lost: the step is refused, not sent again, and the
  items recorded before the send make the member the new install's. A step known to be accepted is
  followed to its end, and an install whose members are all installed finishes on its release.
  Backups and configures work from `pbmOldestConfigured` on, by the release of the cluster's last
  install. A cluster on 2.17 gets 2.18.0 by an uninstall, an install and a configure, in that order;
  the backup settings and the backups are kept, and `RunBackup` refuses until the configure succeeds.
- **The approval window**: the kind sets `ApprovalWindow` to 24 hours. Reaching
  `awaiting_confirmation` stamps `deadline_at` that far ahead; a Confirm after it is refused,
  and the runner cancels the operation (`cancelled_by = approval_window`), so `OnTerminal`
  deletes the keys it held. A configure that fails in checking keeps its keys, since
  `Resume` returns it to checking, until it has been failed that long; then the runner
  cancels it too. A configure a stale confirm returns to checking gets the kind's
  `Deadline` again, not the approval window.
- **A fresh check**: the trigger records the configure with `rescan_requested_at` set, so the
  check is judged only on a scan requested after the configure began, never on member facts
  an earlier check read; a resume and a return to `checking` do the same. The facts' 5-minute
  limit at Confirm then counts from that scan.
- **The readiness check** blocks a member without a running agent PMM installed at its
  release (`pbm_agent_missing`; `pbm_version_mismatch`, whose error names every such member
  and its version through `versions`), and one whose directory
  `/etc/pbm-agent` is not a directory root owns that only root can write, with or without a
  file in it, or whose storage key file `storage.env` there is a link or not a regular file,
  is not owned by root, or is open to its group or others (`pbm_key_file_too_open`, naming the
  member through the error's `path`). A missing directory, a root-only directory with no
  file, a state the member could not read, or a member reporting no file state, passes. A member
  that is to get a typed key also needs systemd 247 or newer (`systemd_too_old`), and one whose
  version PMM could not read is refused as well (`systemd_unknown`).
- **Steps**: `pbm_verify`, then for a filesystem storage `pbm_fs_check`, then
  `pbm_storage_key` on each member when the plan has one, the primary last, then
  `pbm_config_apply` through one member (secondaries first, rotating on
  `target_unavailable`), then `refresh_backup_state`, which waits until a
  fresh read shows PBM settled on the configuration: no resync running, every agent ok with
  no storage error (an arbiter, which PBM lists as an agent that is never ok, does not
  count), the storage initialized, and the reported configuration reducing to the sealed
  observable digest. The reading must come through the member the apply ran on, or the last
  member whose key changed when nothing was applied. A
  member the ended scan did not read does not hold the configure back: the refresh succeeds
  naming it, and a later scan reads it. Any scan that ended before PBM settled, in any
  status, is followed by another, at most every 30 s. A read that cannot tell whether PBM
  initialized the storage (`pbm.cluster.storage_not_initialized` null) neither settles the
  refresh nor starts or ends a storage error.
- **A member that is down** holds the refresh back, also one that has no service in PMM: PBM lists its
  agent as not ok while the member is in the replica set, and PMM cannot tell a host that is gone from
  one that still works with the replaced key. The refresh keeps those hosts on its step. It fails with
  `agents_not_ok`, naming them, when its 10 minutes end. Once the agent runs again, or the member has
  left the replica set and `pbm status`, a resume scans afresh and succeeds.
- **What it waits for**: `GetOperation` returns `waiting_detail`: while `checking`, for every kind in
  `pbmAgentKinds`, the text of `members_unread` below; while a configure's refresh waits, the hosts of
  `agents_not_ok`. A release whose check takes longer than a minute says that no data-bearing member
  has answered, that one that holds the storage key has not, that the scans cannot be read, or that
  PMM still works out the steps. It names no host, as the text speaks of a storage key; an
  administrator reads the holders that have not answered as `unread_hosts` in the release report,
  once any member of the cluster has answered, or when there is only one holder. Nothing is read from
  PMM Extensions during a check's first minute. When a read fails, the last text and the last
  `unread_hosts` stand for 30 seconds. A check that runs out of time (`operation_timed_out`) stores what
  it last waited for, a release's without a host, and `error_detail` says it. The release report works
  out `unread_hosts` for such a check too, and for a release cancelled after a minute of checking: the
  holders that had not answered. As nothing ran, its `failed_hosts` holds only a host the check names, or every
  holder when none of their pmm-agents is connected (`no_agent_connected`).
- **The storage key on the members** (`pbm_storage_key`): a typed key reaches PBM through
  pbm-agent's environment on each member, never through PBM's configuration. The trigger seals
  what the operation does (`planStorageKeys`):

  | Change | Storage key step | `pbm_config_apply` |
  |--------|------------------|--------------------|
  | a first typed key, or another storage with one | `put` | yes |
  | another typed key for the storage PBM has | `put` with `check` | no |
  | typed keys to the hosts' own keys or a role, same storage | `remove` with `check` | no |
  | typed keys to a filesystem, or to another storage with the hosts' own keys | `remove` | yes |
  | nothing, applied again | `put` of the same key | yes |

  The apply is left out only when PMM applied the configuration last without keys in it, nothing
  since may have changed it, the last read shows it, that read names no running or stalled
  operation and no storage PBM may not have initialized. An apply has PBM read the storage
  again, which clears its records of logical restores; without one that read would never end an
  operation that stalled. With `check`, pbm-agent proves its access to the storage as it starts.
  Before any step is sent PMM reads the key by the id that was confirmed, under its scope's lock,
  and never takes the scope's current key instead (`key_ref_missing`). A key that a
  configuration PMM sent to PBM ever held is refused, also after PBM was uninstalled, as
  it was in the cluster's database.
- **Where a typed key is** (`pbm_storage_key_items.go`): `om_owned_items` of the purpose
  `pbm_storage_key` name, per member, the id of the key found in place, the keys of the steps sent
  since (`pending`), the key pbm-agent was last proven to run with (`proven_ref`), and in the item
  `previous` the keys a host may still keep beside it. They are written before a step is sent.
  - A result counts only when it is complete and names a key PMM sent; anything else leaves the
    items as they were planned. A step writes them only while it is the newest attempt and in
    flight under the epoch it was read with (`inLiveStep`).
  - A step that failed with a new key in place moves the keys it followed into `previous`. The item
    closes once a key is stored or removed, or the replaced one is back.
  - Only a step on the host or a later scan of it closes an item, for that host in every cluster.
    The end of a release, the uninstall of the cluster and an abandoned operation leave them open,
    and a member that moved to another node keeps the items of the former one. While one of its own is
    open, the cluster cannot be uninstalled before PBM is, unless its key is confirmed as replaced.
  - The step is told the proven key (`expected_ref`), which is what it may put back, only when that
    key was proven for the same storage.
- **What the scans add** (`pbm_storage_key_state.go`): the managed scan names the key files on a
  host, the id they name and the id pbm-agent runs with.
  - A scan counts for a host once it is later than PMM's last record of it. To close a record it
    must be later by twice the step's time limit, as the PMM Extensions server dates it when it
    starts, and no operation that may change the keys may run on a cluster with a member or a record
    there. A list the scan could not tell closes nothing, and neither does one without the files while
    pbm-agent runs with a key or the scan could not tell which one it runs with.
  - A scan that much later than the removal opens the record of a key PMM sent to the host again, as a
    step that was thought lost can still end. That holds for a day after the removal. A key PMM did not
    send is the host's own.
  - One tick of the scan scheduler compares at most 20 members, one after the other over the ticks.
  - A scan also settles which of the keys that were sent is in place. A step writes the key before
    its id, so a key sent after the one named may be there too and stays in the record.
  - A live record of a key other than the applied one, on a member a configure reaches, makes the
    configure state `pending_apply` (`storage_change_unfinished`), which refuses a backup and a
    restore. An applied state names `storage_key_missing` or `storage_key_not_running` and stays
    `applied`, as one member's key does not tell whether backups fail. What is not known adds no
    reason. A member whose MongoDB service left PMM counts in neither, as no configure has a step for
    it; `ListStorageKeys` still names its host.
  - That PBM's configuration holds a key is `keys_in_pbm_config` of `ListStorageKeys`, for admins only.
- **`clean_up_storage_keys`** makes `ConfigurePbm` record a configure of `pbm_verify`,
  `pbm_storage_key` with `tidy` on each member that has a replaced key, and `refresh_backup_state`.
  It is refused while the settings are not applied, as applying them removes the replaced key too.
- **Which keys can be revoked** (`pbm_storage_key_notices.go`): `ListStorageKeys`, for admins, names
  each key that is or may be on hosts beyond its use, with its clusters and hosts.
  - `REVOKE` needs every cluster that got the key to be proven on another one: each data-bearing
    member stores the new key and runs with it, no replaced key is left and no record names the old
    one. A host PMM cannot tell keeps the key at `DO_NOT_REVOKE`, with since when.
  - One key at the storage provider can have several ids, as each time it is typed PMM stores it under
    a new one. When a configure that sends a key to hosts is confirmed, PMM keeps the access key id
    alone, encrypted, and the endpoint of the storage in `om_storage_key_ids`
    (`pbm_storage_key_ids.go`), so that it can compare the key after it deleted it. The same access
    key id at the same endpoint is the same key; at another or an unknown endpoint it may be, as a
    storage server gives out ids of its own. The storage that a key had before in the settings is
    not compared.
  - A replaced key that PMM still has or that may be on a host under another id is `DO_NOT_REVOKE`,
    with `same_key_in_use` and those clusters; it has no notice when each cluster that got it is to
    use it under another id. While another key may be the same one, also because an access key id is
    missing or cannot be read, the key is `CANNOT_TELL` in place of `REVOKE`. The
    unanswered ids of one key that PMM says the same of share one notice.
  - The access key id is treated as a credential: it is in no response, log or error. It is deleted
    once no record of a host names the key and a person said that it is replaced, or once PMM deleted
    a key that no step sent.
  - `KEPT` is a key that a release left on purpose, with who confirmed that release. One that is a
    host's replaced key is `DO_NOT_REVOKE`.
  - A member whose scan cannot be read is not known; it does not fail the list. `only_unmanaged`
    judges managed clusters by PMM's records alone; it also names a key of an unmanaged cluster that
    no host has any more, as no cluster's settings show it, unless another id of the key that has no
    answer tells where it is. It reads the scans of the managed clusters that got the key, under any
    id, before it says `REVOKE` or `CANNOT_TELL`.
  - `ConfirmStorageKeyReplaced` records that a person replaced the key at the storage provider. It
    is refused for a key PMM still has, one a managed cluster has applied, and while a configure is
    open on a managed cluster that got it, each under any id of the key, and counts for all its ids.
    Another id of the key is still compared with an answered one that a host may have.
    With `secret_changed` it is for the named id alone: the provider changed the secret and kept the
    access key id, so the key in use is another one. That is refused when the provider is AWS, which
    never changes the secret of a key, or when PMM does not know the provider.
    The records stay open, and a managed cluster can then be uninstalled with them.
- **The shared-directory check** (`pbm_fs_check`) proves the backup agents of the sealed
  members, hidden and delayed ones included and arbiters never, see one directory and can
  each write in what the others create there: the directory the settings set, which the
  trigger seals, not PBM's own path under it, which PBM creates. PBM creates its directories
  writable by their owner alone, so agents the storage sees as different users cannot share
  them; the check makes such directories and writes in them instead of comparing user ids,
  which the server of a network mount may map. om_backup runs each step as the user and
  groups pbm-agent's unit sets, in the host's view of the file system, once it has proved
  that pbm-agent's service sees the same directory at the path. A service that sees another
  one there or none (PrivateTmp, a bind mount), a link on the path that cannot be read or
  followed, a unit setting the check cannot reproduce, or a unit or user that cannot be
  looked up fails `agent_context_unsupported`; a pbm-agent not running as its service sets,
  as when its users, groups, umask or capabilities changed without a restart, fails
  `agent_not_running`, and one that restarts during the step `storage_check_failed`.
- **Who the check reaches**: the trigger refuses a filesystem storage while any monitored
  data-bearing member has no PBM installed by PMM, naming each, as no step could reach its
  agent. If that server has left the replica set, removing its service from PMM clears the
  member's service and it drops out of the configure; otherwise uninstalling PBM from the
  cluster through PMM, removing any pbm-agent there that PMM did not install, and installing
  PBM again reaches it. A member without a monitored service is not sealed; the agent list
  of `pbm_verify` judges it. The check step fails before sending anything with
  `storage_members_unchecked` on a sealed member it cannot step, and with
  `storage_directory_not_sealed` when the stored configure holds no directory. For a
  filesystem storage `pbm_verify` also fails with `storage_members_unchecked`, naming the
  agents, when PBM's agent list for the replica set holds an agent no older than the
  operation that matches neither a stepped member nor a known arbiter, names compared
  ignoring case. A member matches by the name the replica set uses for it, which its
  exporter's metrics give, host and port; a member stored with a port matches on both. Only
  members of a cluster PMM installed, stored without a port and named as om_bootstrap named
  them, fall back to the host alone, ignoring IPv6 brackets. A known arbiter matches by its
  stored host and port, or by host alone when stored without a port, as discovery stores an
  arbiter, so an agent on an arbiter's host counts as the arbiter's. A known limit follows: a
  data-bearing member PMM does not monitor, on the same host as an arbiter, goes unchecked.
  On a cluster PMM did not install, an agent it cannot match while a data member's name is
  unknown fails `storage_agent_unmatched` instead, after the step read again through its
  reads, as the metrics may arrive. An agent that starts after that read is not seen. An
  arbiter PMM does not know as one, or stores under another name than the replica set uses,
  blocks the configure, never passes it.
- **How the check runs**: one run step drives three om_backup host steps. The writer is the
  member the apply would choose when the check begins: the member an earlier apply dispatch
  may have reached, else the first member other than the primary, the primary last. The
  apply chooses again when it runs, so it can start on another member. The writer is the
  check's member number 0, every other member has a number from 1. The writer makes a
  directory of its own and a marker (`pbm_fs_check_write`); once it succeeds every other
  member at once makes a directory of its own, looks for the marker and writes in the
  writer's directory (`pbm_fs_check_read`); once the write and every read sent have ended,
  the writer writes in the directory of each member whose read succeeded, named by number in
  `peers`, and removes everything it can (`pbm_fs_check_cleanup`). Testing both directions
  against the writer covers every pair of members, as an agent that can write in another's
  directory is the same user to the storage or a privileged one. The cleanup is sent once
  om_backup accepted the write, whatever its outcome, and a refused write gets none. Its
  outcome counts: `storage_owner_mismatch` fails the reads of the members its result names,
  and any other failure fails the writer when the write and every read succeeded. After a
  failure, and before an attempt starts again, each member whose read was sent gets a last
  cleanup without `peers`, and so does the writer, but only when its own cleanup was sent and
  failed, since in a sticky directory only the owner can remove a file; those never change
  the verdict, and only then does the step end. A member whose pmm-agent is not connected is retried for
  `pbmRefusalWindow` (3 min, started again after a gap over 1 min) before it fails with
  `target_unavailable`; any other refusal fails it at once. Any write or read that is not ok
  fails the step, and the text names every member that failed, members that failed alike
  together; the code is their shared reason, else `storage_check_mixed`. An error sending or
  reading one member's step does not hold up the others: each advances, what was submitted
  is recorded, then the errors return together. Each attempt draws a new `check_id` and
  `token` and records them on the step before its first dispatch, so a lost dispatch, a
  restart or a new leader sends the same request again. An attempt whose only failures are
  steps om_backup accepted and then lost (`no_outcome`, `step_lost`), as when a pmm-agent
  stops while one runs, starts again with new ids after its cleanups, until
  `pbmRefusalWindow` after the first lost step was sent; a late script of the old attempt
  knows only the old names. A lost step whose member's cleanup then found no connected
  pmm-agent fails with `target_unavailable`. A storage that does not answer fails
  `storage_check_timed_out` and is not repeated. A resume repeats `pbm_verify` and the check
  before an apply runs again, so the check follows a fresh read of PBM's agents: a failed
  step gets a new attempt, a succeeded one is reopened, and an attempt the deadline sweep
  left running sends no more reads, is cleaned up, then starts again with new ids. A new
  attempt of the step, which a resume starts, first sends the last cleanups that failed in
  the attempt before it once more, with the old ids and keys of their own, as a storage that
  did not answer kept its files: best effort, 5 s for all, no outcome read. What a failed
  cleanup left waits for the sweep when the check started again inside the step, after lost
  steps or after the deadline sweep, when its attempt is older than the previous one (a
  resume while the storage was still away), and when the operation was abandoned. A sealed
  member that left normally fails `pbm_verify` first, its agent no longer reporting
  from the replica set. A file or directory of the check can stay behind only when a cleanup failed
  or the operation ended mid-check; every step of a later check that succeeds removes up to
  20 of those older than 60 min that its user may remove, and PBM ignores them.
- **What the check does not see**: the owner of the directories already in the storage. After
  the pbm-agent users were aligned, one an earlier user created, such as the cluster's own,
  can still refuse the new user, so the check passes and a backup fails; the text of
  `storage_owner_mismatch` therefore also says to give those directories to the user.
- **What Resume can fix** in these failures: `storage_agent_unmatched` passes on a resume
  once the exporter names every data member, and every failed write or read of
  `pbm_fs_check` (`storage_not_shared` and the others) or its writer's cleanup passes once
  the storage is fixed, as the resume repeats `pbm_verify` and the check.
  `storage_members_unchecked`, from either step, and `storage_directory_not_sealed` are
  abandon only: the sealed members and directory do not change on a resume, and an agent
  stopped after the operation began keeps a record younger than the operation, which fails a
  resumed `pbm_verify` with `agent_stale`. Abandon the operation, fix the cluster, and
  configure PBM again.
- **The apply renders the document at dispatch**, under the lock of the scope the storage
  resolves from (the cluster's when it sets its own storage), resolving the storage once, and
  fails with `settings_changed` when the settings no longer give the sealed version. The
  trigger and Confirm also lock; the plan, the stale check and the configure state read
  without a lock. The document travels only in the host step's `secret`, as the typed key does
  in the storage key step's, and every error, observed or submitted, is scrubbed of the step's
  secrets in their literal, JSON-escaped and base64 forms. When PMM can no longer read the keys
  of a step in flight, an error is replaced by a fixed text.
- **An apply ends with a storage resync**, PBM's own or one the host step forces when PBM
  sent none. `resync_refused` (refused for a reason other than busy) and `resync_unknown`
  (whether one was sent could not be read) fail the step although PBM took the configuration;
  Resume applies it again, which is safe. A member without mongosh blocks it (`no_mongosh`).
- **One member applies**: the apply records the member each dispatch goes to on the step
  before sending it. Before any dispatch is accepted, only `target_unavailable` rotates;
  afterwards, and after a dispatch whose outcome was lost, the apply stays on that member,
  across Resume too. When that member's pmm-agent stays disconnected the step blocks with
  `target_unavailable`, naming the member: start its pmm-agent and resume, or abandon the
  operation and configure PBM again.
- **A storage error must last**: the refresh fails with `storage_unreachable` only when an
  agent reports a storage error, or PBM reports its storage not initialized, on reads
  spanning `pbmStorageCheckWait`, timed from the later of the apply and the step's own start.
  The text for a storage PBM could not initialize speaks of the directory for filesystem
  storage and of the bucket otherwise.
  A read without the error clears it. Resume after it reopens the apply (`ReopenOnResume`),
  and for a filesystem storage `pbm_verify` and the shared-directory check before it: a new attempt applies the configuration again,
  on the same member, then the refresh runs again, so PBM reads the fixed storage afresh.
- **Success** records the configuration in the accepted state's `backup.config`: the
  document's non-secret keys and the typed key's id, never a key. After a change of the key
  alone, `applied_at` stays, and old backups are not judged again. **`OnTerminal`** deletes the
  keys still pending. The accepted state drops `backup.config` when PMM stops owning the
  backup agent.
- **What PBM has** is known only from a configure that succeeded. One that failed later and was
  abandoned may have changed PBM, so until the next success the state is `pending_apply`, `RunBackup`
  refuses, and the plan returns `current_unknown` with every key as newly set, and as removed each key
  that the last applied configuration or one PBM may have holds and the new one lacks. It counts by the
  rule that keeps its storage path reserved (`configureMayHaveReached`), unless it applied the same
  version.
- **The configure state** (`PbmSummary.configure`): `checking`, `awaiting_approval` and
  `applying` while an operation is open, `failed` when the last one failed, `applied` when
  the settings give what PMM last applied, `pending_apply` when they give something else or
  when PMM does not know what PBM has, and `cannot_apply` when they give nothing PMM can
  render. A `reason` code and a `detail` text say why:

  | State | Reasons |
  |-------|---------|
  | `checking` | `members_unread`, from 1 min after the check began, resumed or returned to `checking`: members with no check reading since then and within 5 min; while none of several members has a reading since, which a scan that read nobody leaves too, only that no data-bearing member has answered; the only member is named |
  | `applying` | `agents_not_ok`: hosts whose backup agents were not ok in the last read PBM answered, once it has waited 1 min |
  | `applied` | `members_unread`: members the configure could not read and no scan has read since; `storage_key_missing`, `storage_key_not_running` |
  | `pending_apply` | `config_unknown`: a configure since the last succeeded one may have reached PBM and never succeeded, with other settings than the applied ones; `storage_change_unfinished`; `storage_key_replaced`: the applied key is not in PMM any more |
  | `cannot_apply` | `storage_not_set`, `credentials_not_set`, `typed_keys_closed`, `not_managed`, `storage_invalid`, `not_renderable`, `storage_path_shared` |
  | `failed`, readiness check | `agent_cannot_elevate`, `agent_sudo_limited`, `agent_no_new_privileges`, `pbm_agent_missing`, `pbm_version_mismatch`, `pbm_key_file_too_open`, `systemd_too_old`, `systemd_unknown` |
  | `failed`, `pbm_verify` | `agents_not_ready`, `agent_stale`, `agent_unconnected`, `agent_version`, `agents_missing`, `storage_members_unchecked`, `storage_agent_unmatched`, `no_connection`, `no_tmpfs`, `no_mongosh`, `agents_unread`, `privilege`, `no_agent_connected`, `no_outcome`, `invalid_result`, `step_lost` |
  | `failed`, `pbm_storage_key` | `storage_key_refused`, `storage_unreachable`, `storage_key_overridden`, `storage_key_leftover`, `put_back_failed`, `write_failed`, `systemd_too_old`, `pbm_busy`, `restore_waiting`, `agent_not_restarted`, `step_running`, `superseded`, `key_ref_missing`, `storage_key_invalid`, `typed_keys_closed`, `no_credentials`, `no_connection`, `no_tmpfs`, `no_mongosh`, `privilege`, `target_unavailable`, `no_outcome`, `invalid_result`, `step_lost` |
  | `failed`, `pbm_config_apply` | `pbm_busy`, `config_refused`, `masked_value`, `resync_refused`, `resync_unknown`, `settings_changed`, `storage_path_shared`, `typed_keys_closed`, `no_connection`, `no_tmpfs`, `no_mongosh`, `privilege`, `target_unavailable`, `no_agent_connected`, `no_outcome`, `invalid_result`, `step_lost` |
  | `failed`, `pbm_fs_check` | `agent_not_running`, `agent_context_unsupported`, `storage_dir_missing`, `storage_dir_not_writable`, `storage_marker_exists`, `storage_not_shared`, `storage_not_readable`, `storage_owner_mismatch`, `storage_check_timed_out`, `storage_check_failed`, `storage_check_mixed`, `storage_members_unchecked`, `storage_directory_not_sealed`, `no_tmpfs`, `privilege`, `target_unavailable`, `no_outcome`, `invalid_result`, `step_lost` |
  | `failed`, `refresh_backup_state` | `storage_unreachable`, `resync_not_finished`, `config_not_applied`, `agents_not_ok`, `state_not_refreshed` |
  | `failed`, otherwise | `operation_timed_out`; `failed` or `blocked` when PMM has no text for the failed step's reason |

### `pbm.uninstall`: the backup agent leaves

The steps are `pbm_records_check`, `pbm_uninstall` per member, `pbm_records_clean`,
`drop_pbm_user` and `refresh_backup_state`.

- The two records steps send `clean_pbm_records` with PMM's automation user, the primary first
  and then any member with an executor, also one PMM did not install PBM on. The check only reads,
  and stops an uninstall while PBM is at work (`pbm_busy`), before anything is removed. The clean
  step removes every storage and encryption key from PBM's records in the cluster's database, a
  person's own included, which the confirmation says. A key that is left fails it (`secrets_left`).
  Its answer counts only with each of the three collections in it. PMM Extensions that does not know
  the step ends it at once (`extensions_too_old`).
- The storage key typed for the cluster itself is deleted with the agent's user. Its storage
  settings stay, and so does a key of the project or of all clusters.

### `release`: the cluster is handed back

- `GetReleasePlan` names the hosts that hold a typed storage key: every live `om_owned_items` row of
  the cluster, the rows any cluster left on a host its members run on, whatever a member's role, and
  what the last scan found. A key that another managed cluster uses on the host is not this one's. A
  scan older than the last removal on its host does not count, and a removal on a host without a row
  records one. A plan needs each member's last scan, also when the cluster never had a key, so it
  fails when a scan cannot be read.
- The scope it names is the widest of the keys' and unspecified when PMM does not know that of one of
  them: a row keeps the scope and the project of its key, which outlive the key in PMM, and a key
  that only a scan saw has neither.
- `keep_storage_key` false, the default, sends `pbm_storage_key` with `remove` to each of them, one
  at a time, the primary last. pbm-agent restarts there, MongoDB does not. A member PMM cannot
  reach stops the release in its check, and so does a host no member runs on any more
  (`storage_key_host_gone`); a release that keeps the key is the way out.
- `storage_key_check` then fails the release while a record of a key is left. It runs before
  `drop_automation_user`, as a cluster whose user is gone can only be handed back.
- A removal that ends `agent_not_restarted` with `no_key_files` deleted the files, so the host no longer
  counts, but the release still fails, as pbm-agent does not run there. Without it the key may still be
  there, whatever else the step says, and the record stays open.
- `keep_storage_key` true sends `tidy`, which removes only what a replaced key left. It never stops
  the release: a call of PMM Extensions that keeps failing for 2 minutes ends the step too.
- `GetReleaseReport`, for admins, names the hosts the key was removed from, those the release could not
  remove it from and those PMM could not clean up. The operation's own error, which viewers read, names
  no host.
- The choice is fixed when the release is triggered: a second trigger with the other one is refused.

### `backup.run`: a logical backup

`RunBackup` and the clock of the backup policies record a `backup.run`, one PBM operation per cluster
being open at a time (`pbmKinds`). It needs no confirmation. The trigger refuses while the backup settings are not
applied, and when a fresh cluster read shows PBM busy or its storage unusable.

- **Steps**: `backup_preflight` reads `pbm status` and fails when PBM cannot take a backup now;
  `backup_start` starts it; `backup_observe` reads it until PBM ends it, every 15 s for 2 min,
  every minute to 30 min, then every 5 min; `backup_manifest` records its namespaces and
  indexes; `refresh_backup_state` brings the cluster's summary up to date and never fails. The
  other steps read through a secondary first and rotate over the members.
- **The start is not idempotent.** The step stores that it sends before it does, and a send with no
  answer is repeated under its key to the same member. One that never left PMM is no send. An
  outcome that does not prove that PBM started nothing makes the start *lost*, and so does any
  failure of a start sent more than once. A lost start is never sent under another key; the step
  looks for its backup in `pbm status`:
  - When PBM gave a name, only the backup of that name counts.
  - Otherwise the step adopts the one full logical backup whose name, its start time, falls within
    the time the host ran the command, as PMM Extensions reports it. Without that time, when it is
    longer than PMM waited for the start plus 2 min, or when the backup may hold some namespaces
    only, it adopts nothing and fails with `start_ambiguous`, naming up to five candidates; the way
    out is to abandon it.
  - A backup that the preflight listed, that another operation took, that PMM deleted or that it
    knew before the send never counts. The same holds for the name a start reports, which must
    also be of the time the host ran it, or within 2 min of the send when that is unknown.
  - None within 4 min fails with the reason the start itself ended with, or `backup_not_started`.
  - A resume of a lost start looks once more before it starts a new backup.
- **The watch** outlasts reads that fail: it fails on them after five in a row over 10 min, and is
  blocked only once every member is. `pbm describe-backup` never shows that the agent running the
  backup died, so once the backup is 2 min old each read is followed by a `pbm status`; three of
  those in a row over at least 5 min that show the backup stalled fail with `backup_stalled` and
  mark the record `failed`, so it can be deleted.
- **A dead backup holds up nothing.** PBM goes on naming it as running; the trigger, the preflight
  and the check before a delete do not take it for a busy PBM, and `PbmSummary.running` leaves it out.
- **Another stalled operation.** PMM Extensions gives the running operation `stalled` when its agents gave
  no sign of life for more than 30 s, in the scan's facts and in the result of the status step. That is no
  proof of death: a frozen agent may go on later, and a live operation can look stalled for a few seconds
  after a long time without a primary. Without the field the operation counts as running.
  - A stalled `delete` that PMM can have sent itself (`ownStalledDelete`) holds up nothing, as the record of
    its backup has `delete_sent`. It counts as PMM's until `backup_delete_verify` sees, a minute or more after the
    send, that PBM names no operation (`delete_over`), or until PMM sees a finished backup that began later, a
    later finished restore, a later configure that applied PBM's configuration or a later delete that succeeded,
    as each of them drops the dead lock. Until then, a delete by hand that stalls too cannot be told apart from it.
  - A stalled `restore` does not hold up a restore check or a restore when it is the last one that PMM sent
    and it ended as `lost` or `failed` after every agent that may have run it was restarted
    (`ownDeadRestore`); an agent of another user, which PMM does not restart, rules that out. The same holds
    for one that ended as `not_started` and left its lock. The check compares the backup, which PBM does not
    name while the restore is `starting` or has no record, and the restore compares the lock's id before it
    sends, with the id that PMM kept when PBM has no record or command of it any more. The next restore
    replaces the lock. It goes on holding up backups and deletes, as the cluster can be partly restored.
  - The clock and its clean-up follow the same rule. A scheduled backup waits and names the operation, and the
    clean-up records that it is refused.
  - Every other stalled operation goes on holding up backups, deletes and restores, as nothing would show what
    it left once the next operation has dropped its lock. The reasons are `pbm_resync_stalled`,
    `pbm_delete_stalled`, `pbm_restore_stalled` and `pbm_operation_stalled`.
  - After a stalled `resync` or `delete`, the way out is to apply the backup settings again: a configure does
    not wait for either, and an apply of unchanged settings sends a `resync` too. The lock of another stalled
    `restore` or of an unknown operation never goes by itself either: a person looks at the cluster and at
    `pbm-agent` on its members, and applies the settings again once nothing runs any more.
- **Records**: the start writes the backup to `om_backups`, claiming the record a scan made
  first, and fixes the storage path in the accepted state (`backup.prefix`) in one transaction.
  Each read updates the record; sizes and the last write only once the backup is done.
- **Deadline** 6 h, for a backup that PBM reports as running all that time. PBM goes on with a
  backup PMM stops watching: a resume watches it again, an abandon releases `pbm_op` and keeps the
  record. A running backup cannot be cancelled.

| Failed in | Reasons |
|-----------|---------|
| readiness check | those of `pbm.configure` |
| `backup_preflight` | `not_configured`, `pbm_busy`, the four reasons of a stalled operation, `storage_error`, `storage_not_initialized`, `agents_not_ready` |
| `backup_start` | `storage_path_shared`, `pbm_busy`, `backup_refused`, `not_configured`, `backup_not_started`, `start_ambiguous` |
| `backup_observe` | `backup_failed`, `backup_cancelled`, `backup_stalled`, `backup_missing`, `not_configured` |
| `backup_manifest` | `manifest_unreadable`, `namespaces_missing`, `backup_missing`, `not_configured` |
| any step | `pbm_unread`, `no_connection`, `no_tmpfs`, `no_mongosh`, `privilege`, `no_agent_connected`, `no_outcome`, `invalid_result`, `step_lost`, `dispatch_refused` |

The operation returns the reason as `failure_reason`; `operation_timed_out` stands for the deadline.
In the other steps a read fails its step only after five failed reads in a row, or on a reason that
reading again does not change.

**The number at the end of a read's key** (`readBackup`) goes up after every host step that ended, and after every one PMM Extensions
refused: they keep the kind, the member and the parameters of a key they refused, and answer another step under it with a conflict. A send
without an answer keeps its number, so that its submission is found again. A conflict counts as a failed read with the reason
`dispatch_refused`, and the next read has the next number. That is safe for these steps alone, as they may run twice. PMM Extensions store a
row for every key, so once no member had a connected pmm-agent, the next try comes after 15 s.

**A conflict does not prove that nothing was sent**: PMM Extensions also answer one when their database fails after they queued the step. The
start of a backup or of a restore, a delete, the check of a shared directory, and the steps that install PBM or apply its configuration are
therefore tried again under the same number, for 3 minutes, as a new leader may be taking over. Then PMM looks in PBM for the backup or the
restore, and reads whether the backup is gone; the others end with `dispatch_refused`, and an apply stays on its member after a resume. A
resume has new keys, and sends a backup only once it found none; a restore that may have been sent is never sent by a resume. Conflicts end
every step this way but one: the watch of a running restore reads on until the restore's deadline.

### `refresh_backup_state`, the last step

After an install, an uninstall or a configure this step waits for a new reading and fails without one. As the last step of a
`backup.run`, a `backup.delete` and a `restore.run` it only brings the cluster's summary up to date (its backups, the last one,
what runs, point-in-time recovery), as the work before it is done:

- It scans the cluster's backup state alone, through the member that read it last, else a secondary, so one host is read once
  per operation and no member is scanned.
- It never fails. A call that fails is made again for a minute (`pbmSummaryRefreshWait`), the scan request under the same key.
  The step ends without a reading, and logs why, after that minute, when the scan failed, and when the scan could not read PBM
  (`unreadable`). Its result then has the reason `state_not_refreshed`.
- It clears the operation's deadline, as it ends by itself, so one that took nearly all its time does not run out of it here.
- An operation that began before its kind had this step gets it too, since the runner takes the steps from the kind.

A backup, delete or restore that fails or runs out of time does not get there. After one of these, or a refresh without a reading,
the scan scheduler reads the cluster's backup state with its next scan instead of up to five minutes later
(`pbmWorkEndedUnread`), as PBM lists a failed backup too.

### `backup.delete`: remove one backup

`DeleteBackup` takes PMM's id of the backup and records a `backup.delete` that holds the record
(`delete_operation_id`), so scans leave the record alone. It refuses:

- a running, a missing and an incremental backup: PBM deletes an incremental backup together with
  every backup that builds on it;
- a backup that no scan has listed since PMM last changed PBM's configuration, as PBM may now work
  on another storage; the next scan settles it;
- a backup PMM did not take while the storage path overlaps another cluster's (see below), as PMM
  cannot tell whose it is; the pbm CLI can delete it.

The steps:

- **`backup_delete_check`** reads `pbm status` and passes only a backup of a type that stands alone.
  A backup shown as stalled passes once that has held as long as the watch asks for, since a slow
  agent may still write to it. It fails with `backup_missing`, `backup_type_changed`, `newer_backup_gone`,
  `pbm_busy`, a reason of a stalled operation or `not_configured`. A resume
  that sends the delete again checks again; a backup an earlier send may have removed passes.
- **`backup_delete`** goes to one member of the cluster that owns the record, checked with the
  record under the cluster's lock in the transaction that stores the send. It fails only when
  nothing was deleted: PBM refused (`backup_running`, `pitr_base`, `delete_refused`,
  `not_configured`), or no send got as far as PBM (`pbm_busy`, `backup_record_changed`,
  `backup_kept`, `storage_path_shared`, a host that cannot run it). The second group fails the step only while
  no earlier send of the attempt may have reached PBM. A send repeated under its own key gets the
  host step of the lost one, whose outcome then covers both; `send_lost` stores a loss under an
  earlier key, for a member that was then not connected. A send that never left PMM, or that PMM
  refused itself, counts for nothing. A step no member can take blocks all the same and sends the
  delete again on Resume. Any other end passes to the next step. When the check found the backup
  gone after an earlier attempt's send, the step passes without a send.
- **`backup_delete_verify`** reads `pbm status` until PBM no longer lists the backup and runs no
  delete, as one delete by hand removes several backups. It fails with `delete_not_done` once three
  reads in a row over at least 5 min show the backup and no operation, as when the storage refused the
  delete, so the cluster is free again before a due backup has to start. After 10 min it fails with
  `delete_not_done` in any case, or, when only the wait for a delete is over, with `delete_still_running`; a
  resume checks the backup and sends the delete again only if PBM still lists it. It does not
  wait for its own delete once that stalled, and notes that as `stalled_delete`. It notes `delete_over`
  once PBM names no operation. The list of a stalled `resync` proves nothing, so the step fails with
  `pbm_resync_stalled` after the 10 min. The step reads only
  through members that are still the cluster's and fails with `backup_record_changed` when none is
  left, which does not say whether the backup is gone: after an abandon, the next scan shows
  whether PBM still lists it.
- **`refresh_backup_state`** brings the cluster's summary up to date and never fails.
- `OnSucceeded` marks the record deleted; `OnTerminal` frees it. These and `OnFailed` give the record the
  warning `delete_sent` when a send may have reached PBM, that is unless PMM Extensions reported that the
  host step deleted nothing. The list of backups does not say whether files of such a backup are gone, or
  whether the storage refused to delete any, so PMM does not restore it, and nothing takes the warning
  off: also after PBM has read the storage again, an agent that was only frozen may go on with the delete.
  Deleting the backup again is the only way out. A backup of which nothing was sent stays as good as it was.

### `restore.check`: what a restore would change

`CheckRestore` takes PMM's id of a backup and records a `restore.check`, which reads PBM and the
cluster and changes nothing on either. `GetRestoreCheck` returns its report, to admins only: it names
users, databases and clients. Nothing here restores.

The trigger refuses, the first that holds: backup settings that are not applied; a backup that is not
finished, not logical or selective; a found backup while the storage path overlaps another cluster's;
another open operation. What PBM the agents run is left to the check, which reads it itself: a scan
may have read it before a member was repaired. A backup the last scan did not find is refused with the
time of that scan.
It also refuses a cluster whose backup agent is not PMM's, but not while `backup.allowed` or
`backup.enabled` is off: a restore stays possible when backup is switched off.

- **`restore_inventory`** reads the namespaces, users, roles, clients and members through the primary,
  the last known primary's host first. A member that knows no primary may be cut off from the others,
  or was asked while the primary changed, so another member is asked before that counts.
- **`restore_write_block`** asks a member whether PMM's user may block writes, as `restore_guard_on` does before it blocks them,
  and as PMM's automation user when the backup agent's user cannot log in. It reads nothing without a reading of the cluster or
  below feature compatibility version 6.0. It never fails for an answer it does not get, as from a PMM Extensions that refuses
  the request.
- **`restore_preflight`** reads `pbm status` and, when PBM lists the backup, `pbm describe-backup`, with
  the names of its namespaces when PMM has no manifest of it. PBM answers through the primary, so the
  step reads nothing when `restore_inventory` found none, and the report says `no_primary`.
- **`restore_compare`** runs in pmm-managed and writes the report.

**What it finds is an answer, not a failure.** A step fails only when it could not read. Everything
else is a finding with a code, a text and whether it blocks a restore:

| | Codes |
|-|-------|
| Blocking | `not_configured`, `pbm_busy`, `pbm_resync_stalled`, `pbm_delete_stalled`, `pbm_restore_stalled`, `pbm_operation_stalled`, `storage_error`, `storage_not_initialized`, `agents_not_ready`, `pbm_agent_outdated`, `pbm_too_old`, `pbm_version_unknown`, `pbm_versions_differ`, `backup_gone`, `backup_incompatible`, `backup_in_error`, `backup_not_restorable`, `backup_type_unsupported`, `replica_set_missing`, `fcv_differs`, `fcv_changing`, `no_primary`, `member_down`, `storage_differs`, `cluster_databases_cut`, `reading_incomplete` |
| Warning | `storage_unchecked`, `versions_unknown`, `mongodb_major_differs`, `selective_unknown`, `namespaces_missing`, `ddl_during_backup`, `ddl_unknown`, `namespaces_at_risk`, `restore_may_stop`, `renames_unknown`, `restore_may_stop_unknown`, `structure_changes_after`, `structure_changes_unknown`, `account_changes_after`, `account_changes_unknown`, `cluster_changed_during_read`, `no_manifest`, `truncated`, `clients_connected`, `clients_unknown`, `write_block_unavailable`, `write_block_partial`, `write_block_unknown`, `restores_nothing_newer`, `documents_expire` |

- **Versions.** Another feature compatibility version blocks: PBM would restore and only mark it, PMM
  does not. Another major version only warns, unless PMM does not know whether both sides are at the
  same compatibility version. Data-bearing members that run more than one PBM release block
  (`pbm_versions_differ`); an unknown release is no difference but `pbm_version_unknown`.
- **The write block** needs feature compatibility version 6.0 and a right of the user that PMM logs in as. The check says
  `write_block_unavailable` when one is missing, and `write_block_unknown` when it could not read it. Where the cluster does not
  enforce authentication, a client that logs in may write past the block: `write_block_partial`, or `write_block_unknown` when
  PMM Extensions could not read, or did not say, whether it does. `RunRestore` seals the finding, and `GetRestore` repeats it among the notices to
  confirm. None is there when PMM can block writes.
- **Documents that expire** give `documents_expire` when the manifest lists an index or a collection with `expireAfterSeconds`. The
  write block holds the TTL monitor back, except in `admin`, and the first pass after the block deletes what expired since the
  backup. Without a block, that happens already during the restore. PMM does not switch the TTL monitor.
  `RunRestore` seals the finding as a notice to confirm, and `restore_verify` leaves it as a warning. Where the manifest has no
  options and indexes, PMM cannot tell and says nothing of it.
- **The storage** PBM uses, as the last managed scan read it, is compared with the applied one, since
  PBM restores from its own. A reading older than the settings, or stale, gives `storage_unchecked`,
  whose text says which it is; `storage_read_at` says when the reading was made.
- **The databases** must all be listed, as a restore deletes every one. A list that PMM Extensions cut, or that is shorter than the
  count of the databases, blocks (`cluster_databases_cut`).
- **A member whose pmm-agent is away** cannot be scanned, so the readiness check would wait for it until
  the deadline. It fails instead once a data-bearing member's pmm-agent is not connected for one minute
  (`AgentNodes`): `no_agent_connected` when none is, else `target_unavailable`, which names the member.
- **A failed check ends by itself** (`AbandonOnFailure`): it holds no lock, leaves no row and is not
  resumable. The operation is then `abandoned` and still returns why as `failure_reason` and
  `error_detail`.
- **`om_restore_checks`** holds the report. Until it is made, the row holds what the steps read; the
  step results, which viewers can read, name nothing of the cluster. The row has no foreign key to
  the backup, so a check never stops a scan from forgetting one. A new check replaces the finished
  ones of its backup; reports go with a backup that is deleted or forgotten, and with a cluster that
  is released or uninstalled.

`compareWithBackup` (`restore_compare.go`) is a pure function of the backup's manifest and the
inventory. A name counts as missing on one side only when that side's list is complete. Its `result`
tells a difference from something that was not compared:

| Result | Meaning |
|--------|---------|
| `DIFFERS` | something a restore changes differs |
| `INCOMPLETE` | nothing compared differs, but a part of the backup or the cluster was not known (`not_compared` with `unknown`) |
| `MATCHES_COMPARED` | nothing that PMM compares differs; `not_compared` names what it never compares |

No result says that everything matches: of users and roles PMM compares only the names, so
`account_details` is always in `not_compared`. Passwords, the roles of users and the privileges of
roles are not compared, and a restore brings back those of the backup. PMM never compares the
documents of a validator, a partial filter, a collation and a view, only that they exist (and a
partial filter's fields). Of the other options that PMM Extensions names but does not describe whole
(`other_options`: a capped collection's size, validation levels, text index weights and the like) it
compares which ones are set, not their values.

A manifest from before users and roles were recorded is a part that is not known, and so is one with
`ddl_during_backup`.

A restore replays the changes made while the backup ran. So a namespace created then belongs to the
backup, though of it only the name is known (`some_options_and_indexes`), and one dropped or renamed
away then does not. One of which the host step cannot tell is never a difference and is named in
`namespaces_unsettled`, a part that is not known.

The host step gives no such lists when it could not read the changes, when a list was cut, or when
it does not know whether the backup is selective, and older manifests have none. The namespaces in
the backup's files are then compared as they are, and `namespaces_during_unknown` says that this is
a part that is not known, so the result is never `MATCHES_COMPARED`. An extra namespace of the
cluster may then be one that the backup brings back. Names read from the cluster after the backup
need no lists.

Of a collection that is renamed while a backup runs, the backup may lack data. The host step names such collections in
`namespaces_at_risk`, and in `restore_may_stop` the renamed or dropped ones that can make a restore fail after the current data is
deleted. The manifest keeps both, each for itself, and null, as in older manifests, means not known. A later read that cannot tell keeps what an
earlier one found. The check and the notices of `GetRestore` name them and refuse nothing; a list that is not known
gives `renames_unknown` or `restore_may_stop_unknown`, and a backup without a manifest gives both. Neither is a warning of the backup. Viewers see only the backup's warning codes; `GetBackupRisks` gives the names to admins.

A restore keeps the collections of the `admin` database that the backup lacks (`namespaces_kept`),
so they do not count for the result. An index key whose field order the host step cannot tell
(`index_key_order`) is not known either.

The manifest is read right after the backup ended, so it can show a later state than the backup
holds. The host step counts the changes of collections and indexes, and of users and roles, between
the backup's last write and that reading. They are log entries, not commands, and one in the same
second as the last write counts too, so only zero says that nothing changed.

When PMM Extensions could not read the backup's files, as with storage keys that only the members
hold, the manifest has the names of the cluster instead. They count as the backup's when no
collection or index changed since the backup's last write or while it ran, the backup is known not
to be selective and the list is not cut, and `names_from_cluster` in `not_compared` says that they
were not read from the files, which may lack some; else `backup_not_read` is a part that is not
known.

A count above 0 (`structure_changes_after`, `account_changes_after`) or one that is not known
(`structure_changes_unknown`, `account_changes_unknown`) is a warning and a part that is not known.
It stays in `not_compared` beside a `DIFFERS`, where a difference of that kind may come from the
manifest.

A client without a user is a connection that is not logged in, which every driver keeps beside the
others. A `pbm` command that someone runs by hand and that waits, such as `pbm backup --wait`, can
show as a client with the application `sdk`. `last_write` unset does not mean that there was no
write.

| Failed in | Reasons |
|-----------|---------|
| readiness check | those of `pbm.configure`, `no_agent_connected`, `target_unavailable` |
| `restore_inventory` | `inventory_unreadable`, `inventory_timed_out` |
| any step that reads | those of any step of `backup.run` |

### `restore.run`: replace a cluster's data with a backup's

`RunRestore` takes PMM's id of a backup and a finished `restore.check` of it, at most an hour old and without a
blocking finding, and is admin-only. The databases that the check showed as dropped are sealed in the plan. The
operation is confirmed with the phrase `RESTORE <cluster name> <first 8 characters of its id>`, within an hour, and
has 24 hours from then. `backup.allowed` and `backup.enabled` do not matter. `GetRestore`, admin-only too, shows
what it drops, how it stands and what it found; what viewers read of the operation names no database, user or client.

| `state` | Meaning |
|---------|---------|
| `planned` | not sent to PBM |
| `sending` | perhaps sent, and not confirmed |
| `running` | started: PBM has a record of it |
| `done` | finished by PBM |
| `failed` | ended by PBM with an error |
| `lost` | stopped without an end, and surely over |
| `unfenced` | stopped without an end, and may go on, as an agent could not be restarted |
| `not_started` | surely not started |
| `unknown` | PMM cannot tell whether it started or still will |

`om_restores` holds one row per restore: its `state`, PBM's name for it, the monitoring agents it turned off, and what
the steps keep between their runs. Every run of a step stores its progress and its reference in one write before its
result, in a transaction that checks the leader epoch, so a pmm-managed that stops at any point goes on where it was. Code: `restore_run.go`, `restore_run_steps.go`, `restore_state.go` (the
rules, as pure functions) and `restore_monitoring.go`.

- **`restore_inventory`**, **`restore_preflight`**, **`restore_ready`** repeat the check on live readings. A finding that
  blocks, or a database that is not in the plan, ends the restore before it changes anything. `restore_start` compares the
  databases once more.
- **`restore_guard_on`** tries the login of every monitoring user (`user_login`), then blocks the writes of applications and turns off the monitoring agents that log in to MongoDB. The repeated checks come first, so writes
  are still taken for about a minute after the confirmation; the dialog says so. The row
  in `om_write_blocks` is committed before the block is switched on. A block that is on without a row is someone else's
  and stays; where MongoDB cannot block writes, the restore goes on with a warning, as it does with a
  block past which a client that logs in may write, by what the switch itself says of authentication. A switch
  without a good answer may have worked, so its failure says that writes may be blocked, and the row stays until a lift.
- **The time before the send.** Each of the steps up to here has 10 minutes with all its repeats, and `restore_inventory` and
  `restore_start` until it sends have 20, as both read the inventory (`restore_begin.go`), because a member that froze can leave a
  host step without an answer for an hour. Then PMM looks once more for the answer to the host step in flight and takes one that is there. A step that still has not
  ended fails the restore with `not_ready_in_time`, restores nothing, and names the member whose answer is overdue: by a minute more
  than PMM Extensions lets such a host step run, or once its pmm-agent has not been connected for a minute. A switch of the write
  block that has no answer by then counts as one that may have worked: its row stays for the same 20 minutes, and PMM lifts the
  block by itself. No such limit holds from the send on. `GetRestore` gives that member in `unanswered_host` and since when in
  `unanswered_since` while any step waits. A step for a user goes to the primary alone, so that member stays named while PMM looks for the
  primary through the others, and the text of `restore_guard_on` or `restore_users` names it when the step fails.
- **`restore_start`** first reads the inventory again. Writes are blocked by then; where PMM cannot block them, this is as late as
  the list can be read. A database that is not in the plan ends the restore with `databases_changed` before anything is sent, and the
  restore's own report names it. A list that is cut, or shorter than the count of the databases, ends it with `cluster_databases_cut`,
  which also blocks in the check: PMM cannot say which databases the restore would delete. A list that PMM asked for 15 minutes or more before the send is read again, as after an outage of
  PMM, and so is the list before each new try. The reading can take up to 9 minutes on a cluster with very many collections, as it also
  reads every collection's indexes; writes stay blocked meanwhile. A database that is created after that reading is not found. That
  takes a user who can bypass the block, a cluster without one, a person who lifts the block after the reading, or a late switch off. The
  list can be about 20 minutes old when the host sends: 15 until PMM submits the start, and 5 until the host refuses.
  Then the step sends the restore. The state `sending` is committed first, and one idempotency key covers the
  send, so it leaves PMM once. A start can reach its host many minutes late, so the last reading before it runs on the same
  host, the primary's, and returns that host's time; five minutes after it the host refuses to send (`start_too_late`,
  after which PMM reads and sends anew, three times at most). The host's answer is not a start: only PBM's record of the
  restore is. A lost or unconfirmed answer is looked up among PBM's commands and never sent again, and so is a refusal
  when the start left PMM more than once. It counts as not started only when a reading that began ten minutes after the
  host's time was read shows no new command, record or lock; otherwise it is `start_unknown`. When no record shows up within two minutes, PMM
  deletes its command, then restarts every backup agent, then looks once more: only then has the restore surely not started.
  A restore lock then leaves it `start_unknown`, unless it is that of an earlier restore that is over or what an agent left that
  ended before PBM had a record (`diedUnrecorded`). The latter has the id of PMM's command, which PMM keeps while it waits for the
  record. Its node is a member that PMM restarted, its heartbeat is over 30 seconds old and the same as before the restarts, and
  no member runs an agent of another user. PBM writes the record before it drops anything, so nothing was changed. The lock holds
  up backups until the next restore or until the backup settings are applied again, which `error_detail` says. A resume of a
  `start_unknown` goes the same way.
- **`restore_observe`** reads the record every 15 seconds. Ages compare with MongoDB's cluster time only. A primary that
  cannot be read says nothing of the restore. After 30 seconds without a heartbeat the restore is `silent`; after 300, in three
  readings in a row, the agent that held its lock is restarted, and only then is the restore `lost`. When that restart is not
  possible, the restore is `unfenced`: it may go on, and a resume tries again. A restore whose record is gone, as after a resync by hand,
  ends with `restore_record_gone` after three such readings without a live lock and the same restart; as nothing tells how it ended,
  the cluster counts as partly restored. `restore_incomplete` is raised
  as soon as the record says that data was dropped.
- **`restore_users`** brings back PMM's automation user, whose password went back to the backup's. A monitoring user who can
  still log in stays as it is, and one who no longer can is written again only when the login worked before the restore. The
  others are named in the warning `monitoring_user_left_out`. Only an answer of the primary counts, and one for the very user
  that was asked for; a login that could not be tried says nothing and is tried again. The restore's row keeps the ids of the
  agents, whose users `GetRestore` names. While the cluster is only partly restored, a new restore takes over who could log in
  before the one that left it so. When PMM has more than one password for a user, it tries each and brings back the one that worked. One
  taken over from an earlier restore wins over the backup's password, which that restore may have made work again.
  - The password written is the one PMM has then, so one changed in PMM while the restore ran becomes the user's.
  - A user that somebody removed from MongoDB on purpose, while the restore ran or after an earlier one that failed, comes back
    as long as PMM still monitors with it.
  - A try that fails leaves a failed login in MongoDB's log and may set off alerts on logins.
- **`restore_verify`** compares the cluster with the manifest, without PMM's own users. A difference fails the restore, unless
  the manifest may not be what the backup holds in just that kind. `structure_changes_after` and `_unknown` explain extra
  namespaces, options and indexes; `account_changes_after` and `_unknown` explain users and roles; `ddl_during_backup` and
  `ddl_unknown` explain options and indexes, and extra namespaces only together with `namespaces_during_unknown`, which explains
  nothing by itself. None of them explains a namespace that the backup holds and the cluster lacks: a restore brings back all of
  the backup, whatever changed later. `backup_not_read` explains everything, as the names are not the backup's then. When every
  difference is explained, the restore succeeds with the warning `comparison_uncertain`, which counts them. When the manifest has
  names in `namespaces_at_risk`, the warning `data_not_confirmed` names them, however well the names of the cluster match; when
  the list is not known, the warning is `renames_unknown`.
- **`restore_guard_off`** turns monitoring on and lifts the block if it is PMM's.
- **`refresh_backup_state`** brings the cluster's summary up to date and never fails. It is the last step, so the block does not
  last longer for it.

The warning `clients_during_restore` and the clients that `GetRestore` returns leave out a client without a user while PMM's
block was on for the whole restore, as such a client cannot write then and PBM's own connections can be among them. When there was
no block, or the row or the block itself was gone before PMM lifted it, every client counts. PMM Extensions leaves out PBM and
the monitoring that logs in as `pmm`. An imported cluster can have another monitoring user, so pmm-managed also leaves out, here
and in the check, a client that has both the name and the user of a monitoring agent of the cluster's services. An application
that logs in as that user under another name counts.

**Commands that wait.** PBM keeps the commands it was sent, and an agent takes one that is at most a minute older than its own
process. A resync, which every `pbm_config_apply` causes, deletes the records of restores and leaves their commands. So
`om_restore_commands` keeps, per cluster and beyond the operation, the ids of the commands that a reading showed with a
record; they are settled, and are passed to each step that refuses because of waiting commands. An id is dropped once its command
is gone from PBM. A command without a record that is not among them is settled only when every member's agent started later.
Otherwise the restore ends with `restore_waiting`. A member that cannot be read counts as one that may take any command; when
only such members keep the commands from being settled, the error names them and says how writes stand and how to go on.

**After a failure** the operation keeps its locks and the write block. A resume looks for one that may have been sent,
watches one that may still run, and repeats only what comes after one that is done; it never sends a restore again, also when the failure came
while the start was on its way. One that is
`failed` or `lost` cannot be resumed, and neither can one that surely never started (`planned`, `not_started`): PMM lifts its block
by itself, so applications may have written since, and only a new check and a new confirmation show what a restore would drop now. A
running restore goes on after a restart of pmm-managed whatever its state. It cannot be cancelled once it began. `AbandonOperation` ends it, and the operation keeps its `failure_reason` and `error_detail`. With `allow_writes` true it
opens a `cluster.allow_writes` that nobody has to confirm; with false the block stays until somebody allows writes. Unset, it lifts
the block only when the cluster's data surely did not change: the restore ended without dropping any, or never started, no
earlier one left the cluster partly restored, no abandoned one may still write, and the block was not kept before. The answer
says which: `allow_writes_operation_id` or `write_block_kept`. An abandon of a restore that may
still run or start (`sending`, `running`, `unfenced`, `unknown`) raises `restore_incomplete` in the same transaction, also when PMM
saw no data dropped. The scan scheduler turns monitoring on again however the restore ended, and opens the same lift for a restore that was not started, under the same conditions.

`GetRestore` says what is left to do: `can_resume`, by the rules that `ResumeOperation` refuses with, `can_restore_again`, and
`write_block`, which is `UNKNOWN` for a block that PMM was to switch on and never saw on. For a failed restore with PMM's block,
`abandon_allows_writes` says what an abandon without `allow_writes` does, decided by the same function (`writeBlockStays`), and
`write_block_stays_reason` why the block would stay: `data_may_have_changed`, `earlier_restore_may_run` or `block_kept` (by a
person, or since an earlier restore). A lift ends that the block was kept, so the next restore starts without it.
A restore that ended stays readable until its cluster is released or uninstalled. The last one is the newest `restore.run` with a
`started_at` in `ListOperations`, as one that was cancelled before it began changed nothing.

**Restore again.** A failed restore whose state says that it neither runs nor can start any more does not refuse a new
`restore.check` or `restore.run`, of the same backup or another. It keeps its locks meanwhile, so such a check takes none. When the
new restore starts, one transaction (`restore_again.go`) closes the failed one as `abandoned` with `superseded_by`, without its
`OnTerminal`, and gives its locks, its write block and the monitoring it turned off to the new one. Until then a resume and an abandon of
the failed one are refused while the check or the new restore is open. A block that was kept, or that a replaced restore left on
after it can have changed data, stays kept for the new one: if that one fails too, only a person lifts it. A restore that
succeeds lifts it. A failed restore that may still write (`sending`, `running`, `unfenced`, `unknown`) refuses both the check
and the new restore: resume it, or abandon it, first. `pbm.install`, `pbm.uninstall` and
`pbm.configure` stay refused while any restore is open, so a failure that they solve says to abandon the restore first. A check warns of an abandoned one of these states with
`earlier_restore_unsettled` until a later restore is done.

| Failed in | Reasons |
|-----------|---------|
| any step before the send | `not_ready_in_time` |
| `restore_ready` | `restore_not_ready`, `databases_changed` |
| `restore_guard_on`, `restore_guard_off` | those of `allow_writes` |
| `restore_start` | `backup_doubtful`, `databases_changed`, `cluster_databases_cut`, `inventory_unreadable`, `inventory_timed_out`, `restore_waiting`, `pbm_busy`, `pbm_resync_stalled`, `pbm_delete_stalled`, `pbm_restore_stalled`, `not_primary`, `agent_not_ready`, `restore_refused` and the other reasons of a send that did not happen; `restore_not_started`, `start_ambiguous`, `start_unknown` |
| `restore_observe` | `restore_failed`, `restore_lost`, `restore_record_gone`, `restore_waiting`, `pbm_busy` |
| `restore_users` | `users_not_restored` |
| `restore_verify` | `restore_check_failed` |

### `cluster.allow_writes` and a partly restored cluster

`om_write_blocks` holds a row for each cluster on which PMM itself blocks the writes of applications for a
restore, written before the block goes on. Without a row PMM never lifts a block: it is someone else's.

- **`cluster.allow_writes`** (`write_block.go`) lifts the block in one step, `allow_writes`, as the backup agent's
  user, or as PMM's automation user when that one cannot. It takes its plan from the operation the row names.
  It is refused while anything but a failed `restore.run` works on the cluster, and one is open at a time. One that a person
  starts confirms, and is cancelled after an hour without a confirmation. A failed one ends by itself.
- **`writes_blocked`** is raised when a restore fails with a block that PMM saw on (`on_since`), and by a scan that reads the
  block as on while no restore runs. A restore that starts or is resumed clears it. A scan
  that began after PMM last changed the block and reads it as off removes the row, as a person can lift it with
  `db.adminCommand({ setUserWriteBlockMode: 1, global: false })`. Of a block that PMM meant to switch on and never saw on
  (`on_since` unset), only a scan or a lift from 20 minutes after the last step of its restore ended removes the
  row, as the switch can reach the host late. PMM sends a switch without an answer again, so several can be on their way, and
  a block that is on does not say that all of them arrived. After one without an answer the row stays after a lift too, with
  `on_since` unset, for those 20 minutes. A block that a switch puts on later still has no row then: a
  member that froze right before the switch and goes on after PMM gave up and the 20 minutes are over can cause that. PMM takes such a
  block for somebody else's and does not lift it, `AllowWrites` refuses, and an admin lifts it with the command. In the same
  way a late switch off, one of a lift that got no answer, can end the block of a later restore. Later restores keep that time, and only a switch of their own without an
  answer sets a later one. When every switch was answered, the row goes with the lift. A mode that was not read
  removes nothing, and raises `writes_blocked` for a block PMM saw on.
- **`PbmSummary.writes_blocked_elsewhere`** is true for a block that is on without a row, by the latest scan while that is not stale.
  A scan that began before the last `restore.run` or `cluster.allow_writes` ended says nothing, as it may have read PMM's own block, and
  neither does one while such an operation runs. The page then gives the command.
- **`restore_incomplete`** marks a cluster that a restore left half done, or may have: when a restore that may still run or start was
  abandoned before PMM saw it drop data, `PbmSummary.partly_restored_uncertain` is true, until a later one drops data. `backup.run` is refused meanwhile, and a
  backup that a scan finds and that started meanwhile gets the warning `cluster_partly_restored`. A later restore
  that succeeds clears it, or `MarkClusterRepaired` with the phrase `REPAIRED <cluster name> <first 8 characters of
  the failed restore's id>`, which `PbmSummary.mark_repaired_phrase` gives and which records a
  `cluster.mark_repaired` operation that has succeeded; no kind is registered for it, as nothing runs.
- Release, uninstall and `pbm.uninstall` are refused while the row is there.

| Failed in | Reasons |
|-----------|---------|
| `allow_writes` | `write_block_unavailable`, `write_block_failed`, `login_failed`, `cluster_unreadable`, `no_primary` and those of any step that reads |

### One storage path per cluster

PBM treats every backup at its storage path as its cluster's, so two clusters must not share one
(`backup_location.go`). A configure, at its trigger, its confirmation and its apply, and a backup
before its start refuse with `storage_path_shared` a path that equals, contains or lies inside
another cluster's. An advisory lock serializes the checks. Two S3 addresses can lead to one store, so
buckets are compared by name alone.

- **Another cluster's paths** are all it ever had applied and those of its configures that are open or
  may have reached PBM, as backups made there, by PMM or by hand, stay. Clusters that are removed or
  released count. A path applied by mistake therefore stays reserved for that cluster for good. The
  apply step stores `may_have_reached` before it sends. A send that PMM Extensions refused, or that
  never left PMM, does not count; one whose answer was lost does (`send_lost`), a timeout included,
  whatever later sends, the step or the operation end with. Only `may_have_reached` keeps the apply
  on its member, and a target that is not connected clears it, so that another member can take the
  apply.
- **The cluster's own path** is the current one and those of configures since that are open or may have
  reached PBM. Of two clusters that already share a path, the one that moves away can work again;
  the other stays refused until its own path changes too, as the first one's backups are still there.
- **Not seen**: a directory reached through a symlink or two mounts, one store under two bucket names,
  and the storage of a PBM that PMM did not configure.
- `PbmSummary` gives a text that names no other cluster, as viewers read it.

### Backup policies

A policy is a named set of rules (`backup_policy.go`). A rule says when to back up, what to keep and how
late a backup may start. Clusters take a policy through the `backup.policy` setting, resolved cluster,
project, global; `none` at a lower scope switches an inherited policy off. `backup.schedules_paused`
pauses at a scope. Both are written at once, without an operation, as no host learns of them. Every role
reads policies, admins change them.

- **Ids stay.** An update sends all rules: one with its id is changed, one without is new, one left out is
  removed. A removed rule and a deleted policy keep their rows, so that a backup can still name its rule. A
  removed id is never accepted again.
- **Versions.** An update names the version it was based on, and an older one is refused with `Aborted`.
- **`schedule_since`** is where the schedule of a rule starts to count: when the rule was made, when its cron
  or time zone last changed, or when the rule or its policy was last switched on. A time before it is not due.
- **Due times** (package `duetime`) come from a five-field cron expression read in an IANA time zone, and
  at most once an hour. When the clocks change, the cron library would skip a 02:30 run on one night and
  repeat it on the other, so `Next` reads the expression as wall times and maps each one itself: a time the
  clock skips is due right after the gap, and one that comes twice is due the first time. Only a rule due in
  all 24 hours of the day runs in both passes of a repeated hour, so that it runs every real hour. Two due
  times are never closer than an hour, which leaves one interval of 90 minutes where the clocks move by 30.
  The time zone data is the image's own `tzdata`.
- **Scopes** (`backup_policy_scopes.go`). A create or an update can also say which scopes begin or stop using
  the policy, in the same transaction; `ListBackupPolicies` returns what every scope sets. Each change names
  the scope's setting it is based on (`previous`); a stale one, or one of a scope that is gone, is refused
  with `Aborted`. A request without `scopes` changes no setting. The schedules are brought up to date once,
  when all scopes are written, so a cluster that gets the same policy from another scope goes on without a new
  `active_since`.
- **Deleting a policy** is refused while a scope names it; settings of removed clusters do not count. An
  assignment share-locks the policy's row until it commits (`Check` of the key), a delete locks it for
  update and then counts, so one of the two always sees the other.

**Lock order** of everything that writes settings: the row of the project or cluster, then the advisory lock
of the settings scope (cluster, project, global), then the policy's row, then the settings rows. A settings
write of several scopes takes all rows, then all advisory locks (`LockOmSettingWrites`), before the policy. A
write takes the cluster's row first because a release holds it while it deletes the cluster's settings.

### Scheduled backups

The clock (`backup_clock.go`) runs on the leader every 30 s. A pass that fails leaves its work to the next
one. Only the order in which it tries the clusters is kept in memory, so a restart changes no answer.

- **`om_backup_schedules`** has a row for each rule that takes backups on a cluster, with `active_since`.
  A time before it is not due, so a policy that is assigned, a pause that ends, backup that is switched
  on or settings that are applied for the first time never start a backup for a time that has passed. The
  row is written in the transaction of the change: by the registry's `OnChange` for settings, by a policy
  update, and by `pbm.configure`. Each pass does the same for changes with no such writer, such as a
  cluster that joins a project; those count from that pass.
- **`om_backup_schedule_runs`** has one row for each due time, unique per cluster and rule. A backup may
  start until `start_by`: the rule's start limit, or its next due time if that is sooner. A PMM that was
  down starts a backup that is still within it, and records one `missed` run for all earlier ones.
- **Starting** goes through the same checks as `RunBackup`, and the operation and the run's `started`
  commit together. That transaction compares the due time with the schedule once more, and `start_by` with
  the time then. A pass tries one run per cluster, the one of the rule that is due less often first, and
  starts at most five. The cluster that was not tried for the longest time goes first. The pass stops after
  a minute, when this PMM no longer leads, and when PMM Extensions does not answer for a cluster.
- **A failed `backup.run` or `backup.delete`** can be resumed until the next backup is due. The clock then
  abandons it in the transaction that records the new backup, so it stays open while that one cannot
  start. One that reached `backup_start` or `backup_delete` may still run in PBM, so it is abandoned only
  after a read that shows PBM idle since. Any other open operation makes the run wait.
- **A second try.** When the operation fails before `backup_start`, the run waits again after 30 min, as
  long as it may still start; also when the backup of another rule ended the failed operation. The run is
  `started` again, and no other backup starts for it, when a person resumes or abandons that operation.
- **Old runs** go after 90 days. The newest one of a rule on a cluster stays while neither is removed.
- A rule whose expression or time zone cannot be read takes no backups, shows its error in
  `GetBackupSchedule`, counts in `unreadable_rules` of the summary and is logged once; the other rules go on.

`GetBackupSchedule` returns the first of these that holds:

| `BACKUP_SCHEDULE_STATE_` | Meaning |
|--------------------------|---------|
| `NO_POLICY` | no policy applies to the cluster |
| `POLICY_OFF` | the policy is switched off |
| `NO_RULE_ON` | every rule of the policy is switched off |
| `BACKUP_OFF` | `backup.enabled` is off for the cluster, or `backup.allowed` for this PMM |
| `PAUSED` | the scheduled backups of the cluster are paused |
| `NOT_CONFIGURED` | backup settings were never applied to PBM on the cluster |
| `HELD` | a restore put the scheduled backups on hold |
| `ACTIVE` | the policy's rules take backups when they are due |

A cluster whose policy or pause cannot be read, or whose policy does not exist, has no state: no rule applies
to it, `GetBackupSchedule` fails and its summary has no schedule. The other clusters go on.

What became of a due time (`ListScheduledBackups`):

| `state` | Meaning |
|---------|---------|
| `waiting` | the clock tries to start it; `reason` says why the last try did not |
| `started` | `operation_id` is its latest operation |
| `skipped` | it could not start in time, or its schedule was switched off or changed first |
| `missed` | the clock did not try in time |

| `reason` | Meaning |
|----------|---------|
| `not_ready` | the cluster or PBM refused; `detail` is the text of the refusal |
| `unavailable` | PMM Extensions did not answer |
| `out_of_time` | the pass ended during the try |
| `pbm_not_read` | a failed operation reached PBM, and PMM has not seen PBM idle since |
| `error` | PMM failed; its log says why |
| `attempt_failed` | the operation failed before the backup began |
| `schedule_off`, `schedule_changed` | the rule no longer applies, or counts from a later time |
| `schedule_held` | a restore put the scheduled backups on hold while the backup waited |
| `not_tried` | the start limit passed while the clock did not run, during the first try, or before a pass got to the cluster |

**Hold.** A `restore.run` that starts puts the cluster's scheduled backups on hold in the same transaction
(`om_backup_holds`): no rule applies, so nothing starts and nothing is deleted. The person who confirms the
restore says with `resume_backup_schedules` whether they go on when it succeeds, and the choice is stored in
the transaction that starts or queues the restore, so a confirmation that is refused chooses nothing;
without that, and after a restore that failed, they stay on hold until an admin calls
`ResumeBackupSchedules`, which is refused while a restore is open and while the cluster is partly restored.
A restore of a cluster without a policy leaves no hold, and one that failed keeps it until the cluster is
marked as repaired or the restore is abandoned with the cluster not partly restored. The rules count from
the end of the hold. A release and an uninstall remove it.

**Problems.** `GetBackupSchedule` per rule, and `ListClusterPbmSummaries` per cluster, compute on each read:

- `last_problem`: the newest due time that ended, when its backup was skipped or missed for a reason other
  than its schedule, its operation failed, was cancelled or was abandoned, or its operation succeeded but
  the backup lacks namespaces or PBM shows it with an error. A good backup of the rule taken since clears
  it.
- `overdue`: no good backup of the rule started since the second latest due time, also when no run failed.
  The latest does not count while its backup may still start or is being taken, and none does from before
  the last configure of PBM that succeeded.
- `cleanup_stopped_since`, in the summary: as below.

They are not attention findings, so they hold up no other operation.

### Deleting old backups

After it started what is due, a pass of the clock deletes backups that no rule keeps (`backup_cleanup.go`).

- **What goes.** A rule keeps its newest good backups by number, or those that started at most a number of
  days before its newest good one, so the newest good one always stays. Good is `done`, for PBM too, with a
  manifest and without `namespaces_missing`, `incompatible`, `cluster_partly_restored` or `delete_sent`. A
  failed, cancelled or incomplete backup, or one with `delete_sent`, goes once the rule has a newer good one, any other finished one when a
  good one of its age would. One that PMM saw first after the newer ones stays, as clocks may be wrong.
- **What stays as it is.** A `stalled` backup, as PBM may still be taking it, and a finished one that PBM
  shows with an error, as its files may be back at the next read: neither is counted or deleted. A backup
  without a rule, or of a rule that does not apply to the cluster now.
- **The first choice.** When a rule begins to apply to a cluster (an assignment, the end of a pause or a hold,
  a change of its schedule), after each configure of PBM, and when a rule that keeps days gets a good backup after
  a gap longer than these days with two or more due times missed, a person decides. The gap begins at the last good
  backup or, when none is good any more (as after an upgrade), at the oldest one that may go, but not before the
  last first choice, as what was there then has been asked about. The clock deletes nothing
  then; it marks (`cleanup_unconfirmed`) what the rule would not keep if every backup that may be good were
  good and another one were taken now, so also what the next good backup lets go. It stores that it did
  (`om_backup_schedules.judged_at`), so a restart marks nothing again; a configure and a change of the
  schedule reset that. A marked backup counts for nobody until `ConfirmBackupDeletions` names it, in a
  digest of exactly the ones that go, or until the rule keeps it again. `GetBackupSchedule` has their number
  and digest, when the oldest and the newest began, and how many go at once (`unconfirmed_now`), except for an
  hour the ones that were just checked for a restore (`unconfirmed_checked`). `comparing` says that a rule has
  no mark yet, so that the number can still change. What ages out later goes without a question.
  Two cases follow from counting the gap from the last first choice. When backups failed before that choice and go on failing after it,
  only the time after it counts: if that is not longer than the days the rule keeps, the backups that the choice left unmarked can go
  without a question. And when a person confirms a shorter retention while backups fail for long, the next good backup asks again.
- **What PMM cannot judge.** The first choice also marks missing backups, the ones that PBM shows with an
  error and stalled ones, so that they do not go unasked once they are back. Nobody is asked about them before
  that: `unjudged_backups` counts them without the missing ones, and only a person deletes them.
- **When.** PBM must be idle in a complete read, taken after its last configure and not stale, that lists
  the backup and the newer ones it goes for. Nothing is deleted while a backup of the cluster waits to
  start, while the cluster is partly restored, has another open operation or shares its storage path with
  another cluster, nor within an hour of a restore check of the backup.
- **How.** One `backup.delete` per cluster, the oldest backup first, and at most five in a pass, with the
  trigger `policy`. The choice is made again in the transaction that records the operation and in the one
  that records the send, which ends with `backup_kept` when the backup is to stay by then. The check on the
  host ends with `newer_backup_gone` unless PBM lists as done the newer backups the choice relied on. The
  step stops like the start of backups does.
- **Failures.** The clock abandons its failed delete at the next pass in which PMM has seen PBM idle since,
  so it does not hold up other work, and tries again an hour after the last try. A backup with three failed
  deletes counts in `undeletable_backups` of `GetBackupSchedule` while its rule does not keep it, and is tried
  once a day, after the others. `ListBackups` has the number of tries and why the last one failed. A refusal
  is stored with its reason (`om_backup_cleanup_stops`) until a delete begins or nothing is to be deleted, so a
  pass that did not try leaves it; one that lasts an hour is logged once and shown in
  `cleanup_stopped_since` and `cleanup_stopped_detail`, which name no other cluster.

`UpdateBackupPolicy` finds, for each rule that keeps less than before, the backups that go because of it on
every managed cluster the policy applies to, and refuses the change unless `confirmed_digest` names them. It
assumes what the first choice does, so these are the ones that go now or after the next good backup, without
those that the old rule deletes already or that wait for `ConfirmBackupDeletions`.
`PreviewBackupPolicyUpdate` makes the change, counts and rolls back. Where a finished backup of such a rule
is missing, shown with an error or not seen since PBM was configured, the first choice is made again instead.

**Locks**: a cluster's row comes before the advisory lock of the schedules and that before the schedules'
rows, and the writer of a change takes the schedules last.

### Backup records and scans

The scan scheduler's leader brings `om_backups` in line with each new cluster read
(`backup_reconcile.go`): it inserts the backups PMM does not know as `found`, updates the others,
and marks `missing` those a complete read no longer lists. A read is complete when it is not cut
and PBM is not reading its storage anew; one no newer than the record was last seen, or than two
minutes after PMM learned of the backup, marks nothing.

One member reads the state for the cluster every five minutes (`choosePbmReader`), and also when a backup-agent operation ends (see
[`refresh_backup_state`](#refresh_backup_state-the-last-step)). It stays the reader while its reads work. The
next member that answered the last scan takes over when a read failed, when the reader missed the last scan that others answered,
or when it brought no read although a member has answered since. While no member answers, the reader stays.

- A record a delete holds is left alone, and the backup an open `backup.run` watches only gets its
  `last_seen_at`; once that operation has failed, scans update the record.
- A scan never moves a `done` record to `failed`: PBM shows a finished backup in error when it no
  longer fits the cluster. `pbm_status` keeps PBM's own word.
- A name that is no time between 2015 and a day from now is skipped, and a size, time or version no
  backup can have is left out until a read gives a usable one.
- A deleted record that a complete read made over 2 min after the delete still lists is shown again.
- A backup PMM does not know is recorded only once its name is at most 5 min ahead of PMM's clock.
- Found records are dropped once missing for 30 days, and beyond the newest 2000 of a cluster; one that
  a delete holds or that has `delete_sent` stays and does not count, as it would come back without the warning.

| `status` | Meaning |
|----------|---------|
| `running` | PBM is taking the backup |
| `done`, `failed`, `cancelled` | how it ended; `failed` with the warning `stalled` may not have ended |
| `missing` | PBM no longer lists it |
| `deleted` | PMM deleted it; `ListBackups` leaves it out |

`origin` is `on_demand` for a backup a person started, `scheduled` for one the clock started and `found`
for one a scan found. `rule_id` is the policy rule whose retention a backup is kept by; `RunBackup` takes
a rule of the cluster's policy for a backup by hand.

PBM shows a backup as stalled when it has not heard from its agent for over 30 s. That does not prove
that the backup ended, so its record is `failed` with the warning `stalled`, and a reader must not
call it failed. The next read that shows the backup otherwise, or no longer lists it, takes the
warning off. `DeleteBackup` accepts such a record, and its check waits as described above.

A backup whose manifest proves that it lacks a namespace gets `namespaces_missing`, which outlives the
operation and the scans and is never taken off, as a finished backup cannot gain a namespace.
Abandoning is the way out: a resume can pass only because the cluster has changed or the read
compares nothing.

The warnings PMM gives a record itself; the lists of `om_backup` cannot set them:

| Warning | Meaning |
|---------|---------|
| `stalled` | PBM has lost sight of the backup's agent and may still be running the backup |
| `start_adopted` | the start was not confirmed, and PMM took the backup from PBM's list |
| `selective` | the backup holds some namespaces only |
| `incompatible` | the backup is complete, but PBM says it does not fit the cluster as it is now |
| `pbm_error` | the backup finished, but PBM shows it with an error, for example because files of it are missing; goes once PBM shows it as done |
| `namespaces_missing` | the backup lacks a namespace that existed when it ended |
| `delete_sent` | a delete of the backup may have reached PBM and did not succeed, so PMM does not know whether all of its files are there |
| `cluster_partly_restored` | the backup was taken outside PMM while the cluster was only partly restored |

A scan that overlaps a backup or a delete reports it as running until the next scan. `read_at` is when
the scan began; it may read PBM minutes later. `PbmSummary` leaves out a running backup that PMM's
record shows as ended, or deleted, as seen after `read_at`, since a backup never runs again. PBM names
no backup for a running delete, so one is left out only when PMM deleted a backup after `read_at` that
the same scan still listed: PBM drops a backup from its list before it ends the delete, and the scan
reads the list after what runs. A delete stays while the list was not read or was cut, and so does an
entry that PBM may still run: a stalled, missing or running record, a backup PBM did not name and any
other operation. The backup's own preflight reads PBM again before anything starts.

The warnings that come with a manifest:

| Warning | Meaning |
|---------|---------|
| `ddl_during_backup` | a collection was dropped or renamed, or its options or indexes were changed, while the backup ran, so it may not restore as recorded |
| `ddl_unknown` | the oplog was not read back to the backup's start, so such a change may be unseen |
| `namespaces_at_risk` | collections were renamed while the backup ran, so it may lack data of them; PMM sets it from the manifest's list |
| `restore_may_stop` | collections were renamed or dropped while the backup ran, so a restore can fail after the current data is deleted; PMM sets it from the manifest's list |
| `namespaces_from_live_read` | the namespaces were read from the cluster, not from the backup |
| `namespaces_truncated` | a member has too many namespaces to read, so some are not listed or have no type and indexes |
| `manifest_truncated` | the namespaces were too many to record with their options and indexes |

### Contracts the schema does not enforce

A feature author must uphold these; no constraint will catch a violation:

- The plan the driver acts on is the immutable `params` revision bound to the operation,
  **never** `report`.
- Confirmation re-reads base state and the named rows by their live unique key under the
  lock; an owned item a create expects to be **absent** is one of those keys.
- Drafts are never live rows.
- A password is write-ahead to a `pending` secret (encrypted via E0-T1's helper), never
  inlined into `params`, `report`, a step `result`, or a log.

## Steps and result mapping

`Steps` returns the catalogue as `[]StepPlan{{Phase, Step, TargetKind, TargetID}}`. A step
is done when its newest attempt succeeded. The driver dispatches the next step that is not
done under the fence, runs it through the
`StepExecutor`, and maps the typed result (`operation_step.go`) onto the step status:

| `StepResultKind` | step status | meaning |
|------------------|-------------|---------|
| `StepResultOk` | `succeeded` | effect done |
| `StepResultFailed` | `failed` | effect may have occurred; the proof probe decides retryability |
| `StepResultBlocked` | `failed` (false postcondition) | a host-side precondition was not met; operation becomes resumable `failed`, records `operation_failed` |
| `StepResultTimedOut` / `StepResultUnknown` | `unknown` | inconclusive; re-probed, resolved to `succeeded` or `failed` |

There is no `blocked` step status. A new `attempt + 1` is opened **only** after a committed
`failed` whose proof shows no effect, or as `planned` when a resume reopens a succeeded step
(`ReopenOnResume`). Recovery of a committed-`dispatching` step **re-sends
the same idempotency key** and reuses that attempt's pending secret; it never opens
`attempt + 1`.

## Concurrency and fencing (what you rely on)

- **CAS on every mutation.** Zero rows updated means stop (invariant C6).
- **Leader epoch.** The dispatch transaction binds both `om_operations.version` and the live
  `om_leader_lease` epoch (`EXISTS (SELECT 1 FROM om_leader_lease WHERE epoch = $cached)`) and
  holds the lease row `FOR SHARE`. A deposed leader is fenced. The guarantee is
  **at-least-once with one logical effect** (reconciled by the idempotency key, the proof
  probe, and Extensions' lower-epoch refusal), not a single asserted invocation.
- **A step's epoch** is the epoch of the leader that dispatched it, with one exception: a
  resume, and every dispatch, stamp the operation's in-flight steps with the current leader
  epoch in the same transaction. Those dispatches raise the run's epoch in Extensions, so a
  step re-sent under its old epoch would be refused on every tick; stamping at dispatch, under
  the lease held `FOR SHARE`, covers a leader change during a resume or between a resume and
  its first dispatch. The epoch only rises, and only while the step is in flight;
  a driver holding an older epoch than a step's does not re-probe it. This touches every kind
  that re-sends a step under its stored epoch: `uninstall`, `pbm.install`, `pbm.uninstall`,
  `pbm.configure`, `backup.run`, `backup.delete`, `restore.check` and `restore.run`.

Leadership itself is the existing HA leader check (the `Runner`'s `WithLeader` gate); the
lease row is only the fencing epoch the winner advances.

## Auth: default-deny across both maps

Operations methods are fail-closed. Among them only `ListOperations` and `GetOperation` are
viewer-readable; `Confirm`, `Cancel`, `Resume`, `Abandon`, and **every operation
trigger/create** require admin. Register a kind's start/confirm methods in **both** auth
maps in `managed/services/grafana/auth_server.go`:

- the gRPC `rules` map (`/om.v1.OmService/<Method>: admin`), and
- the HTTP `methodRules` map (`POST /v1/om/<route>: admin`).

A method present in one map but not the other, or newly added without an entry, must be
admin-only. A test enumerates every Operations RPC/route and **fails if any is
unclassified**. (The settings methods and the global "unclassified defaults to admin" test
are E0-T1's.)

## No secret in observable rows or logs

The secret value and any plain (unkeyed) hash of it appear in none of `params`, `report`,
`report_digest`, a step `result`, `error_code` / `error_fields`, `om_attention` detail or
evidence, or any history API response. Convert a host/Extensions error to a stable code plus
allowlisted structured fields at ingress, and apply the same at every sink, in logs and in
telemetry. `GetOperation`'s report is **redacted for viewers** (admin sees detail). An
operation's `error_detail` is pmm-managed's own text for the code its failed step stored,
for what a check that ran out of time last waited for, or for the refresh step a backup-agent
operation timed out in, naming at most member
hosts, a backup agent's host:port or agent counts, and no text from PMM Extensions reaches
it; the member's host is its own field, `error_member_host`.

## Step guards (measured, from E0-SP1)

A step catalogue declares each step's privilege, guards and proof of effect. The guards
below are the ones live runs surfaced; a stop/start kind must carry them:

- **Stop guard.** Block a member stop unless the unit's `TimeoutStopSec` exceeds mongod's
  clean-shutdown quiesce plus a margin (~15 s on 8.0 for a data-bearing member, ~0.9 s for an
  arbiter); otherwise the stop ends in SIGKILL. Find the unit from mongod's PID.
- **Unclean stop is `Failed` with postcondition "member down" true** - recovery routes it to
  **attention, not a retry** (retry is only `failed` + a false postcondition).
- **A `shutdown` refused because no secondary has caught up is `Blocked`, never retried with
  `force`** (forcing can roll back writes the old primary alone held).
- **A stop while a running PBM op holds the exclusive lock is `Blocked`.** Continuous PITR
  capture does **not** block a generic stop (PBM tolerates a member leaving during capture);
  only `UninstallCluster` handles PITR, in its own check (E0-S6). Re-read the PBM-state fact
  host-side immediately before the stop; the stored fact is a pre-transaction snapshot.
- **Destroy-intent exception (uninstall).** A step tearing a member down declares its
  postcondition as merely "mongod is down" and is exempt from the stop guard: a SIGKILL is
  acceptable, an unclean stop satisfies the postcondition, and a `supervised` member is
  handled by disabling its unit first (or removing the binary after the stop).
- **Arbiters:** any local user can stop an arbiter with an unauthenticated `shutdown`, so an
  arbiter found down is **not** evidence of a PMM step; start one only through its unit.

### Privilege-capability mapping

Map a step's privilege to the measured capability facts (E0-T3/E0-T4): member stop/start
needs `host.unit_control`, install needs `host.package_install`, adding a member needs
`member.keyfile_readable`. A failed mapping disables the capability and names the blocker
(`NoNewPrivileges` first).

## Worked example

The registered **test kind** in the om package's tests is a minimal, complete kind: a
cluster-exclusive `LockSet`, a one-step `Steps` catalogue, no confirmation. It is what the
end-to-end and two-driver tests drive through stale confirm, lock conflict, in-flight
re-send, resume-keeps-locks, abandon-releases-locks, and no-secret-in-history. Copy its
shape, then replace the lock set, steps, check set and hooks with your feature's.

## Each story's duty

Each feature story that adds a kind:

1. registers the kind and its auth-map entries (both maps),
2. ships its check set (declared facts and ages), step catalogue (privilege, guards, proof),
   lock set, hooks, settings sections, secret purposes, owned-item kinds and accepted-state
   paths, and
3. adds its **how-to-test** to the API reference.

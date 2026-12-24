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
    OnTerminal:              installOnTerminal,       // in-transaction non-success-terminal hook
})
```

The `kind` string is the lowercase value stored in `om_operations.kind` and negotiated
with Extensions: `install`, `import`, `sync`, `release`, `uninstall`, `settings_change`,
`pbm.install`, `pbm.uninstall`, `pbm.configure`.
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
(`pbm.install`, `pbm.uninstall`, `pbm.configure`) do: the driver then judges the check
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
| `pbm.install` / `pbm.uninstall` / `pbm.configure` | the cluster's **`pbm_op`** resource only: they change the backup agent, not MongoDB |

**Release matrix:** the generic lifecycle releases locks on `succeeded`, `cancelled`,
`rolled_back`, `abandoned`, and on `failed` **when the kind does not resume**. A resumable
`failed` **keeps** its locks; `ResumeOperation` does not re-acquire.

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

## Hooks

Four in-transaction hooks (`OperationHook`, `operation_kind.go`) and `ReopenOnResume` let a
kind act without patching the driver. Each **must be idempotent** (recovery re-runs
transactions):

- **`OnVerifyPending`** runs in the transaction that moves the operation to `verify_pending`.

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
- **`OnSucceeded`** runs in the transaction that moves the operation to `succeeded`.
- **`OnTerminal`** runs on every non-success terminal - `cancelled` (including the
  administrator-secret expiry cancel), `rolled_back`, `abandoned`, and a **non-resumable**
  `failed` (a resumable `failed` keeps everything for `Resume`) - so a kind can compensate:
  delete its own secrets and **soft-delete** the rows it created (stamp `removed_at` on the
  cluster **and** its replica sets and members, set `status = removed`; never `DELETE`).

### `pbm.configure`: a settings change applied by an operation

A cluster-scope `UpdateBackupStorage`, and `ConfigurePbm`, record a `pbm.configure` instead of
writing the cluster's settings. The trigger seals the proposed change (keys sent with it wait
in a `pending` secret the operation holds) and the configuration it gives: the rendered
document with keys named by secret id, its version and its observable digest. The plan
(`GetBackupConfigurePlan`) is computed when read and shows key states, never key values.

- **Confirm** (`OnEnterRunning`) re-renders from the settings with the proposal applied and
  refuses with a `FailedPrecondition` when the version differs, leaving the operation awaiting
  confirmation; otherwise it writes the proposal as one `settings_change` by the operation and
  promotes the pending keys, in the start gate's transaction.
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
  release (`pbm_agent_missing`, `pbm_version_mismatch`), and one whose directory
  `/etc/pbm-agent` is not a directory root owns that only root can write, with or without a
  file in it, or whose storage key file `storage.env` there is a link or not a regular file,
  is not owned by root, or is open to its group or others (`pbm_key_file_too_open`, naming the
  member through the error's `path`). A missing directory, a root-only directory with no
  file, a state the member could not read, or a member reporting no file state, passes.
- **Steps**: `pbm_verify`, then `pbm_config_apply` through one member (secondaries
  first, rotating on `target_unavailable`), then `refresh_backup_state`, which waits until a
  fresh read shows PBM settled on the configuration: no resync running, every agent ok with
  no storage error (an arbiter, which PBM lists as an agent that is never ok, does not
  count), the storage initialized, and the reported configuration reducing to the sealed
  observable digest. The reading must come through the member the apply ran on. A
  member the ended scan did not read does not hold the configure back: the refresh succeeds
  naming it, and a later scan reads it. Any scan that ended before PBM settled, in any
  status, is followed by another, at most every 30 s. A read that cannot tell whether PBM
  initialized the storage (`pbm.cluster.storage_not_initialized` null) neither settles the
  refresh nor starts or ends a storage error.
- **The apply fills the document at dispatch**, under the lock of the scope the storage
  resolves from (the cluster's when it sets its own storage), resolving the storage once, and
  fails with `settings_changed` when the settings no longer give the sealed version. The
  trigger and Confirm also lock; the plan, the stale check and the configure state read
  without a lock. The filled document travels only in the host step's `secret`, and every
  error, observed or submitted, is scrubbed of the keys in their literal and JSON-escaped
  forms.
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
  A read without the error clears it. Resume after it reopens the apply (`ReopenOnResume`):
  a new attempt applies the configuration again, on the same member, then the refresh runs
  again, so PBM reads the fixed storage afresh.
- **Success** records the configuration in the accepted state's `backup.config`: the
  document's non-secret keys and the secret ids, never a key. **`OnTerminal`** deletes the
  keys still pending. The accepted state drops `backup.config` when PMM stops owning the
  backup agent.
- **The configure state** (`PbmSummary.configure`): `checking`, `awaiting_approval` and
  `applying` while an operation is open, `failed` when the last one failed, `applied` when
  the settings give what PMM last applied, `pending_apply` when they give something else,
  and `cannot_apply` when they give nothing PMM can render. A `reason` code and a `detail`
  text say why:

  | State | Reasons |
  |-------|---------|
  | `checking` | `members_unread`: members with no check reading since the check began, resumed or returned to `checking`, within 5 min, once a check scan begun since has ended; with none read for 2 min, those members whether or not a scan ended |
  | `applied` | `members_unread`: members the configure could not read and no scan has read since |
  | `cannot_apply` | `storage_not_set`, `credentials_not_set`, `typed_keys_closed`, `not_managed`, `storage_invalid`, `not_renderable` |
  | `failed`, readiness check | `agent_cannot_elevate`, `agent_sudo_limited`, `agent_no_new_privileges`, `pbm_agent_missing`, `pbm_version_mismatch`, `pbm_key_file_too_open` |
  | `failed`, `pbm_verify` | `agents_not_ready`, `agent_stale`, `agent_unconnected`, `agent_version`, `agents_missing`, `no_connection`, `no_tmpfs`, `no_mongosh`, `agents_unread`, `privilege`, `no_agent_connected`, `no_outcome`, `invalid_result`, `step_lost` |
  | `failed`, `pbm_config_apply` | `pbm_busy`, `config_refused`, `masked_value`, `resync_refused`, `resync_unknown`, `settings_changed`, `typed_keys_closed`, `no_connection`, `no_tmpfs`, `no_mongosh`, `privilege`, `target_unavailable`, `no_agent_connected`, `no_outcome`, `invalid_result`, `step_lost` |
  | `failed`, `refresh_backup_state` | `storage_unreachable`, `resync_not_finished`, `config_not_applied`, `state_not_refreshed` |
  | `failed`, otherwise | `operation_timed_out`; `failed` or `blocked` when PMM has no text for the failed step's reason |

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
  that re-sends a step under its stored epoch: `uninstall`, `pbm.install`, `pbm.uninstall` and
  `pbm.configure`.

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
or for the refresh step a backup-agent operation timed out in, naming at most member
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

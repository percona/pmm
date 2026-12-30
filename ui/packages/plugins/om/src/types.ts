/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

/**
 * Wire types for OM's read API, served by pmm-managed at `/v1/om`.
 *
 * Hand-written rather than generated: OM is not in PMM's checked-in OpenAPI client
 * yet, so this file is the frontend's copy of the document contract. The authority is
 * `api/om/v1/om.proto`; regenerate from it once OM joins the `SPECS` list in
 * `api/Makefile`.
 */

/** Health verdicts the worker derives. `unknown` is the common case, not an edge. */
/**
 * Whether the exporter reached the service on this run.
 *
 * These are proto enum names, not prose: the gateway serialises `om.v1.ServiceStatus`
 * by name, so the wire carries `SERVICE_STATUS_UP`. Verbose, and the price of the
 * server rejecting a value it does not know rather than passing a typo through.
 */
export type OmServiceStatus =
  | 'SERVICE_STATUS_UNSPECIFIED'
  | 'SERVICE_STATUS_UP'
  | 'SERVICE_STATUS_DOWN';

/** What the process is in its cluster. */
export type OmProcessRole =
  | 'PROCESS_ROLE_UNSPECIFIED'
  | 'PROCESS_ROLE_MONGOD'
  | 'PROCESS_ROLE_MONGOS'
  | 'PROCESS_ROLE_CONFIGSVR'
  | 'PROCESS_ROLE_SHARDSVR'
  | 'PROCESS_ROLE_ARBITER';

/** How a host was matched to the executor client its probe ran on. */
export type OmExecutorResolution =
  | 'EXECUTOR_RESOLUTION_UNSPECIFIED'
  | 'EXECUTOR_RESOLUTION_NAME'
  | 'EXECUTOR_RESOLUTION_ADDRESS'
  | 'EXECUTOR_RESOLUTION_ORPHANED';

/**
 * How a configuration field may be overridden.
 *
 * `NESTED_ONLY` is the one to be careful with: the parent object refuses a whole-object
 * write while its children accept one, so a form must not read it as read-only.
 */
export type OmSettingReload =
  | 'SETTING_RELOAD_UNSPECIFIED'
  | 'SETTING_RELOAD_HOT'
  | 'SETTING_RELOAD_NESTED_ONLY'
  | 'SETTING_RELOAD_NOT_OVERRIDABLE';

/**
 * Why a field is null. The worker exports these as constants precisely because
 * the frontend matches on them.
 */
export type OmUnavailableReason =
  | 'service_not_observed'
  | 'metric_not_collected'
  | 'no_version_catalog'
  | 'not_applicable'
  | 'not_managed'
  | 'not_in_inventory'
  | 'probe_never_succeeded'
  | 'inventory_unavailable'
  | 'inventory_pending'
  | 'backup_unavailable'
  | 'backup_pending';

/**
 * One monitored MongoDB service.
 *
 * Two conventions for "no value" the table depends on, and they differ on purpose:
 *
 * - `cpu_usage_percent` / `connections_free_percent` are **-1 when not measured**, never
 *   absent and never 0 — zero CPU is a real reading, so the numeric sentinel is what
 *   keeps "idle" and "unknown" apart in a numeric column.
 * - `replication_lag_seconds` / `oplog_window_seconds` are **absent when they do not
 *   apply** — a router and a standalone have no replica-set oplog. That is a different
 *   statement from -1's "we could not measure it".
 *
 * The optional fields are `optional` scalars in `om.proto`, and protojson omits an unset
 * one rather than emitting null, so they arrive as a missing key. They are typed
 * `?: T | null` because `null` is still worth tolerating and every reader here already
 * uses `== null`, which catches both.
 */
export interface OmService {
  service_name: string;
  host?: string | null;
  endpoint?: string | null;
  service_id?: string | null;
  service_type?: string | null;
  version?: string | null;
  vendor?: string | null;
  edition?: string | null;
  replication_set?: string | null;
  state?: string | null;
  status: OmServiceStatus;
  cpu_usage_percent: number;
  connections_free_percent: number;
  process_role: OmProcessRole;
  replication_lag_seconds?: number | null;
  oplog_window_seconds?: number | null;

  /**
   * Probe-only, and null wherever PMM Extensions' `om_inventory` app has not run.
   *
   * `installed_version` is the binary on disk, which is not necessarily the server
   * that is running: divergence from `version` is the upgraded-but-not-restarted
   * case, and no metric anywhere carries it.
   */
  installed_version?: string | null;
  config_path?: string | null;
  argv?: string | null;
  /** When the newest live field on this row was observed; absent when none is. */
  observed_at?: string | null;
  /**
   * When a down service was last seen up, from metrics. Absent while it is up, and on
   * a down one not up at any point in the last {@link METRICS_LOOKBACK}.
   */
  last_up_at?: string | null;
}

/**
 * What buildDocument inferred about one grouped service inventory's shape.
 *
 * Inferred, not reconstructed -- this reads what is already in the group (a mongos
 * present, or more than one replication_set label sharing a cluster label) rather than
 * walking a replica set's own config for a member list. `UNSPECIFIED` does not occur on a
 * built document; only an empty/never-collected one omits the field.
 */
export type OmClusterType =
  | 'CLUSTER_TYPE_UNSPECIFIED'
  | 'CLUSTER_TYPE_REPLICA_SET'
  | 'CLUSTER_TYPE_SHARDED'
  | 'CLUSTER_TYPE_STANDALONE';

/** One grouped service inventory: every service sharing one (environment, cluster) or
 * (environment, replication_set) label, not a reconstructed replica-set or
 * sharded-cluster topology. `name` is null when its services carry no label.
 */
export interface OmCluster {
  name?: string | null;
  services: OmService[];
  /**
   * Opaque, server-issued, stable across a rename of `name`. Use this for row identity
   * and cache keys -- never `name`, which two clusters can share (a sandbox's second
   * generation reusing a label is not hypothetical here) and which is null for an
   * unlabelled group besides.
   */
  id: string;
  type: OmClusterType;
  /** Whether Operations manages this cluster (an installed or adopted cluster), vs monitored only. */
  managed: boolean;
  /** The managed cluster's id (`om_clusters.id`), set only when `managed`; keys a managed-cluster read like the backup summary, never the observational `id`. */
  om_cluster_id?: string | null;
  /** The id of the project the managed cluster belongs to; unset for a monitored cluster. */
  project_id?: string | null;
}

/** One monitoring environment. `env_name` is null when unset. */
export interface OmEnvironment {
  env_name?: string | null;
  clusters: OmCluster[];
}

/** Fleet-level counts, computed by the worker so the UI never re-derives them. */
export interface OmTopologySummary {
  environments: number;
  clusters: number;
  total_services: number;
  up_services: number;
  down_services: number;
  process_role_counts: Partial<Record<OmProcessRole, number>>;
}

/** Provenance every snapshot-backed response repeats. */
export interface OmTopologySnapshotEnvelope {
  /** Absent until pmm-managed's first collection. */
  generated_at?: string;
  observed_at?: string | null;
  stale: boolean;
  schema_version: number;
  run_id: string;
}

/** The whole estate, as one document. */
export interface OmTopologyResponse {
  snapshot: OmTopologySnapshotEnvelope;
  origin_node?: string | null;
  source_queries: string[];
  summary: OmTopologySummary;
  environments: OmEnvironment[];
}

/**
 * One service flattened out of the tree, carrying the two grouping keys.
 *
 * The table renders a flat list so it can sort and filter across the whole estate;
 * the nesting is preserved as columns rather than as rows.
 */
export interface OmServiceRow extends OmService {
  env_name?: string | null;
  cluster_name?: string | null;
  /** The cluster's opaque, server-issued id -- see OmCluster.id. Group on this,
   * not `cluster_name`, which two clusters can share or both lack. */
  cluster_id: string;
}

/**
 * One cluster rolled up out of its services, carrying its environment.
 *
 * The overview answers "what is out there, and is any of it unhappy" one level above
 * the service table: a row per cluster, grouped by environment. Everything here is
 * derived from the same document the topology table renders, so the two can never
 * disagree -- there is no second endpoint and no second snapshot.
 */
/**
 * A cluster's state, read off its members' statuses.
 *
 * `unknown` is a cluster with no members in the snapshot, or with members whose status
 * was not reported and none down: it is not healthy, and calling it so would be a
 * claim the snapshot does not make.
 */
export type OmClusterHealth = 'healthy' | 'degraded' | 'down' | 'unknown';

/** One replica set's running versions, for reading version drift. */
export interface OmVersionSet {
  replication_set: string;
  versions: string[];
}

export interface OmClusterRow {
  env_name?: string | null;
  cluster_name?: string | null;
  /** Opaque, server-issued row identity -- see OmCluster.id. Use this, not
   * `cluster_name`, for table row identity and cache keys. */
  id: string;
  /** The cluster's own services, so unfolding a row needs no second lookup. */
  services: OmService[];
  total_services: number;
  up_services: number;
  down_services: number;
  health: OmClusterHealth;
  by_process_role: Partial<Record<OmProcessRole, number>>;
  /** Replica-set member states, counted. Empty for routers and standalones. */
  by_state: Record<string, number>;
  type: OmClusterType;
  /** Whether Operations manages this cluster (installed or adopted), vs monitored only. */
  managed: boolean;
  /** The managed cluster's id (`om_clusters.id`), set only when `managed`; keys managed-cluster reads like the backup summary, never the topology-snapshot `id`. */
  om_cluster_id?: string;
  /** The id of the project the managed cluster belongs to; unset for a monitored cluster. */
  project_id?: string;
  /** Distinct running versions, oldest first. */
  versions: string[];
  /** Each replica set's distinct versions among its data-bearing members. */
  version_sets: OmVersionSet[];
  /** Whether any replica set runs more than one version: the "Mixed" case. */
  version_drift: boolean;
  /** The oldest member `observed_at`, so one stale member shows; null when none has one. */
  last_seen_at: string | null;
  /** The busiest member's CPU, and the tightest member's free connections; null when
   * no member measures them. */
  max_cpu_percent: number | null;
  min_connections_free_percent: number | null;
  /**
   * The worst lag in the cluster, and the tightest oplog window.
   *
   * Both are null when no service in the cluster reports one -- a sharded cluster's
   * routers have neither, and an unobserved cluster has nothing at all.
   */
  max_replication_lag_seconds?: number | null;
  min_oplog_window_seconds?: number | null;
}

/**
 * One environment and everything under it, ready to render as its own table.
 *
 * The overview gives each environment a table of its own rather than one table with
 * environment group rows: environments are what estates are actually divided by, and
 * a per-environment table keeps that division visible even when one of them is long
 * enough to scroll past.
 */
export interface OmEnvironmentSection {
  env_name?: string | null;
  clusters: OmClusterRow[];
  total_services: number;
  up_services: number;
  down_services: number;
}

export type OmTopologyRunStatus =
  | 'RUN_STATUS_UNSPECIFIED'
  | 'RUN_STATUS_RUNNING'
  | 'RUN_STATUS_SUCCESS'
  | 'RUN_STATUS_PARTIAL'
  | 'RUN_STATUS_FAILED'
  /**
   * Refused before doing any work, because another refresh already held its hosts.
   *
   * Not a failure and not a success: it did nothing, deliberately. Recorded rather
   * than skipped silently so a ten-minute schedule cannot look like it fired and
   * found nothing.
   */
  | 'RUN_STATUS_SKIPPED';

/**
 * What one run mapped and probed.
 *
 * `resolved_services` versus `successful_probes` is the diagnostic pair: resolved says
 * the executor mapping worked, successful says the node answered.
 */
export interface OmTopologyRunCounts {
  total_services: number;
  resolved_services: number;
  orphaned_services: number;
  successful_probes: number;
}

export interface OmTopologyRunError {
  scope: string;
  service_name?: string | null;
  code: string;
  message: string;
}

export interface OmTopologyRun {
  run_id: string;
  status: OmTopologyRunStatus;
  start_time: string;
  end_time?: string | null;
  counts: OmTopologyRunCounts;
  errors: OmTopologyRunError[];
}

export interface OmTopologyRunAccepted {
  run_id: string;
  status: OmTopologyRunStatus;
  start_time: string;
}

/*
 * ---------------------------------------------------------------------------
 * The inventory: OM's estate, served by pmm-managed at /v1/om/inventory
 * ---------------------------------------------------------------------------
 *
 * A different source from everything above. The topology document is PMM's own
 * derivation from its inventory and VictoriaMetrics, rebuilt per request in about a
 * tenth of a second and never touching a host. The estate is what PMM Extensions' probe found by
 * running a payload on the hosts themselves, upserted row by row, and it answers for a
 * service or a host whether or not the last sweep reached it.
 *
 * Hand-kept against `api/om/v1/om.proto`, like the rest of this file: PMM's plugin
 * generates no client. The gateway runs `UseProtoNames` + `EmitUnpopulated`, so the
 * wire is snake_case with nulls spelled out.
 */

/**
 * Why nothing can run on a host, in the three ways it can be true.
 *
 * A single "can I dispatch here" boolean collapses three problems that need three
 * different people: a machine that was never onboarded, one whose agent is stopped,
 * and one that is up with a broken driver. `registered` is what separates the first
 * from the other two.
 */
export interface OmInventoryExecutor {
  registered: boolean;
  reachable: boolean;
  driver_healthy: boolean;
  /** The backend's own reason, when the driver is the problem. */
  detail?: string | null;
}

/**
 * A mongod running on a host that PMM has no service for.
 *
 * Arbiters that were not added to PMM, mostly, which nothing else in OM reports at
 * all. Also what stands in the way of installing anything over a port already in use.
 */
export interface OmUnregisteredMongod {
  port?: number | null;
  config_path?: string | null;
  argv?: string | null;
  program?: string | null;
  pid?: number | null;
}

/**
 * How current a row is, and how it is failing.
 *
 * On hosts and services alike, because the estate is upserted rather than rebuilt: a
 * row keeps what it last reported, so every attribute is only meaningful beside the
 * time it was collected. `failing_since` is the *first* failure after the last
 * success, which is what makes "failing for three days" expressible rather than only
 * "failed a minute ago".
 */
export interface OmInventoryFreshness {
  first_seen_at?: string | null;
  last_attempt_at?: string | null;
  /** Null means it has never answered, which is not the same as answering nothing. */
  last_success_at?: string | null;
  /** Null means it is not failing. */
  failing_since?: string | null;
  consecutive_failures: number;
  last_error?: string | null;
  /**
   * What kind of failure `last_error` is, as a stable code.
   *
   * Typed as a plain string rather than {@link OmScanErrorCode}: the server can add a
   * code before this page learns it, and an older server sends none at all. Read it
   * through `scanErrorCode`, which folds both cases into `unknown`.
   */
  last_error_code?: string | null;
  /**
   * The scan run that produced `last_error`. Absent on servers that predate it, in
   * which case nothing links to the run.
   */
  last_run_id?: string | null;
}

/**
 * The kinds of scan failure PMM Extensions tells apart, as `last_error_code` carries
 * them. `unknown` is both the server's own catch-all and what any code this list does
 * not know reads as. What each one means to a reader is `SCAN_ERROR_KIND`.
 */
export type OmScanErrorCode =
  | 'dispatch_rejected'
  | 'not_started'
  | 'timed_out'
  | 'blocked'
  | 'environment_setup_failed'
  | 'scan_crashed'
  | 'scan_lost'
  | 'no_output'
  | 'database_unreachable'
  | 'database_auth_failed'
  | 'database_error'
  | 'unknown';

/**
 * One MongoDB service OM has probed, or tried to.
 *
 * The named fields are the ones a table sorts by; `observed` carries the whole
 * document besides. The split is deliberate and is why a new probe attribute reaches
 * this page without a proto change: it appears in `observed` the day it is collected,
 * and is promoted to a field of its own only when something wants to sort by it.
 */
export interface OmInventoryService {
  service_id: string;
  node_id: string;
  name?: string | null;
  port?: number | null;
  role?: string | null;
  /**
   * What the package database on the host says.
   *
   * Not the same as the snapshot's `version`, which is what the running process
   * reports over the wire. They disagree exactly when a package has been upgraded and
   * the process not restarted, which is a state OM exists to find - so the two are
   * never merged into one column.
   */
  installed_version?: string | null;
  running_version?: string | null;
  config_path?: string | null;
  argv?: string | null;
  probe_status?: string | null;
  server_running?: boolean | null;
  uptime_seconds?: number | null;
  replication_set?: string | null;
  observed: Record<string, unknown>;
  freshness: OmInventoryFreshness;

  /**
   * The managed cluster this service is a member of, as PMM's cluster id. Unset for a
   * service OM does not manage as part of a cluster. This is `om_clusters.id`, not the
   * observational topology-snapshot id - use it, never that, to key a cluster operation.
   */
  om_cluster_id?: string | null;
  /** The owning cluster's origin. Unset when `om_cluster_id` is. */
  cluster_origin?: OmClusterOrigin | null;
  /** The owning cluster's kind. Unset when `om_cluster_id` is. */
  cluster_kind?: OmManagedClusterKind | null;
  /**
   * The owning cluster's status. Unset when `om_cluster_id` is. The node view offers Release
   * only on a `managed` cluster and Import only on a `monitored` one, so it never offers what
   * the backend would refuse.
   */
  cluster_status?: OmManagedClusterStatus | null;
  /** The id of the project the owning managed cluster belongs to; unset when `om_cluster_id` is. */
  project_id?: string | null;
}

/** How a managed cluster came to be: PMM installed it, or PMM adopted an existing one. */
export type OmClusterOrigin = 'installed' | 'imported';

/**
 * A managed cluster's topology kind. Not {@link OmClusterType}, which is the
 * observational snapshot's derivation; this is the managed record's own `kind`.
 */
export type OmManagedClusterKind = 'replica_set' | 'sharded';

/** A managed cluster's lifecycle status, as the managed record's own `status`. */
export type OmManagedClusterStatus =
  | 'installing'
  | 'importing'
  | 'monitored'
  | 'managed'
  | 'removing'
  | 'removed';

/**
 * One host OM keeps a row for, whether or not a database runs on it.
 *
 * A host with no service is the point rather than an edge case: it is where a database
 * can be installed, and it has no service to be discovered through.
 */
export interface OmInventoryHost {
  node_id: string;
  name: string;
  address?: string | null;
  /** The executor client serving it, or null when none matched. */
  executor_host?: string | null;
  os?: string | null;
  kernel?: string | null;
  executor: OmInventoryExecutor;
  unregistered_mongods: OmUnregisteredMongod[];
  observed: Record<string, unknown>;
  freshness: OmInventoryFreshness;
  /** The services on it. Empty is a meaningful answer, not a gap. */
  services: OmInventoryService[];
  pmm_agent_connected: boolean;
  /** True while a managed cluster on this node is being uninstalled, for the whole teardown. */
  uninstalling: boolean;
  automation_eligible: boolean;
  /** Every unmet condition behind `automation_eligible: false`. Empty when true. */
  automation_blocked_reasons: string[];
  /**
   * Whether the block is a property of this node rather than a fault on it.
   *
   * The PMM Server's own node, and a node that already runs MongoDB, are working
   * exactly as intended - painting them as needing attention is a false alarm on
   * the first screen with real data. An unreachable agent is the opposite.
   */
  automation_blocked_by_design: boolean;
  /**
   * Whether this is the node PMM Server itself runs on.
   *
   * Operations offers no automation action on it, Forget included: forgetting it
   * would clear Operations' record of the machine PMM runs on, the next scan would
   * put it straight back, and in between the fleet would be wrong.
   *
   * Its own field rather than read off `automation_blocked_by_design`, which a
   * registered replica-set member sets too - and Forget is reasonable on one of those.
   * Named as PMM's own inventory API names the same fact.
   */
  is_pmm_server_node: boolean;
  /**
   * The MongoDB versions Operations installs onto this node's OS release, as
   * major.minor and oldest first. Empty when it installs none there.
   */
  supported_mongodb_versions: string[];
  /** How this node's pmm-agent can become root; absent when the scan did not measure it. */
  agent_elevation?: OmAgentElevation | null;
  /** The OS user this node's pmm-agent runs as, when measured. */
  agent_user?: string | null;
}

/** Whether a host can fetch packages, and why not when it cannot. */
export interface OmRepoReachability {
  url?: string | null;
  reachable: boolean;
  status_code?: number | null;
  latency_ms?: number | null;
  /** Null is "direct", stated rather than omitted: a failure needs the context. */
  proxy?: string | null;
  error?: string | null;
}

/** The three answers to "is there a database on this host". */
export type OmHostDatabaseState =
  | 'has_service'
  | 'unregistered_only'
  | 'installable';

/**
 * One row of the Hosts table: a host with what the page derives from it.
 *
 * The derived fields exist because the page's headline question - which hosts have no
 * database - cannot be answered from `services.length` alone. PMM's inventory cannot
 * tell a bare pmm-client host from an arbiter, so a host with no service may still be
 * running a mongod that was never added to PMM.
 */
export interface OmHostRow extends OmInventoryHost {
  database_state: OmHostDatabaseState;
  service_count: number;
  repo: OmRepoReachability | null;
}

/**
 * One row of the Services table: the snapshot's view joined to the estate's.
 *
 * The join is free, which is the payoff of keying the estate on PMM's own service id:
 * there is no matching function and nothing to get wrong. `inventory` is null for a
 * service OM has no row for yet - a service PMM registered since the last sweep.
 */
export interface OmServiceInventoryRow extends OmServiceRow {
  inventory: OmInventoryService | null;
}

/** A refresh accepted by the app, from `POST /v1/om/inventory/runs`. */
export interface OmInventoryRunAccepted {
  run_id: string;
  /** Always `RUN_STATUS_RUNNING`: the refresh is accepted, not finished. */
  status: OmTopologyRunStatus;
  start_time?: string | null;
  /** The hosts it will cover. Empty means the whole estate. */
  scope: string[];
}

/**
 * One host's replica-set election settings, for
 * `TriggerHostBootstrapRequest.member_configs` - keyed by node id there, one
 * entry per host that needs something other than MongoDB's own defaults
 * (priority 1, votes on, not hidden, no delay).
 */
export interface OmBootstrapMemberConfig {
  priority: number;
  votes: boolean;
  hidden: boolean;
  delay_secs: number;
}

/**
 * A bootstrap run accepted by the app, from
 * `POST /v1/om/inventory/hosts:bootstrap`.
 */
export interface OmHostBootstrapAccepted {
  /** The install operation's id - pass to `useOmOperation` to watch its progress. */
  operation_id: string;
  /** The password PMM generated for a named administrator, present only when none was typed; shown once. */
  generated_admin_password?: string;
}

/** One step's progress - a host's own, one of its rollback steps, or a run's own. */
export type OmBootstrapStepStatus =
  | 'pending'
  | 'running'
  | 'succeeded'
  | 'failed'
  | 'skipped';

/**
 * One step, wherever it appears - a host's `steps`, its `rollback_steps`, or a
 * run's own `run_steps`. One shape for all three, matching om_bootstrap's own
 * StepRecord (see its doc comment): none of the three contexts needs a field
 * the others don't.
 */
export interface OmBootstrapStep {
  name: string;
  status: OmBootstrapStepStatus;
  detail?: string | null;
  attempt_count: number;
}

/** One host's progress within a bootstrap run. */
export interface OmBootstrapHost {
  /**
   * The executor hostname PMM Extensions ran this host's steps on - not a node id,
   * whatever the proto comment says: pmm-managed hands PMM Extensions executor hosts
   * (TriggerHostBootstrap) and joins them back that way for confirm_monitoring.
   */
  host: string;
  /** This host's own install steps, in the order they run. */
  steps: OmBootstrapStep[];
  /**
   * This host's teardown steps, planned up front alongside `steps`. Every
   * entry stays `pending` unless the run actually rolls this host back - see
   * `isHostRollingBack` in `api.ts`.
   */
  rollback_steps: OmBootstrapStep[];
  /**
   * This host's post-install steps, dispatched only once every run-level step
   * has succeeded - e.g. enabling MongoDB authorization once the run's own
   * create_pmm_monitoring_user step has created the first user.
   */
  finalize_steps: OmBootstrapStep[];
}

/** A bootstrap run's overall lifecycle state, from om_bootstrap's own BootstrapRunStatus. */
export type OmBootstrapRunStatus =
  | 'running'
  | 'succeeded'
  | 'failed'
  | 'rolled_back';

/**
 * One bootstrap run, in full, from `GET /v1/om/inventory/bootstrap-runs/{run_id}`.
 *
 * Reconciled against its in-flight dispatches as of the call that fetched it -
 * polling this is enough to see a step's real outcome, not a stale snapshot.
 */
export interface OmGetBootstrapRunResponse {
  run_id: string;
  status: OmBootstrapRunStatus;
  hosts: OmBootstrapHost[];
  run_steps: OmBootstrapStep[];
  error?: string | null;
  replica_set_name: string;
  mongodb_version: string;
  started_at: string;
  finished_at?: string | null;
  environment?: string | null;
  cluster?: string | null;
  /**
   * Whether an operator has asked this run to stop - see `useCancelBootstrapRun`.
   * Once set, PMM's own stepper rolls back every host, the same as a step that
   * exhausted its retries, so a reader can show a run as "aborting" rather than
   * simply "running" while that rollback is still in flight.
   */
  cancel_requested: boolean;
}

/** The bootstrap run history, from `GET /v1/om/inventory/bootstrap-runs`. */
export interface OmListBootstrapRunsResponse {
  runs: OmGetBootstrapRunResponse[];
}

/**
 * The run's state as of recording a cancellation request, from
 * `POST /v1/om/inventory/bootstrap-runs/{id}:cancel`.
 */
export interface OmCancelBootstrapRunResponse {
  run: OmGetBootstrapRunResponse;
}

/**
 * What one refresh reached.
 *
 * Hosts and services, because a refresh attempts both. Counting only services makes a
 * host-only refresh read as "0 of 0", which is what a run that did nothing also looks
 * like - on the one kind of host OM most exists to describe.
 *
 * The `total`/`probeable` pair and the `resolved`/`answered` pair say the same kind of
 * thing one level apart: the first of each is what enumeration found, the second is
 * what could actually be reached. A single "failed" count would hide the difference
 * between a broken mapping and broken executors.
 */
export interface OmInventoryRunCounts {
  total_services: number;
  resolved_services: number;
  orphaned_services: number;
  answered_services: number;
  total_hosts: number;
  probeable_hosts: number;
  answered_hosts: number;
  /**
   * Hosts whose scan has come back, answered or not, counted up while the run is
   * going.
   */
  finished_hosts: number;
}

/** One refresh of the estate. */
export interface OmInventoryRun {
  run_id: string;
  status: OmTopologyRunStatus;
  start_time: string;
  /** Null while it is still going. */
  end_time?: string | null;
  counts: OmInventoryRunCounts;
  /**
   * The hosts it was limited to. Empty means the whole estate.
   *
   * Without it a scoped refresh reads as a full sweep that found one host, which
   * looks like a catastrophic failure rather than the single-host refresh it was.
   */
  scope: string[];
  error?: string | null;
  /**
   * The nodes it failed to scan, sorted by name. Absent from a server that predates
   * the field, which reads as none.
   */
  failing_nodes?: OmInventoryRunFailingNode[];
}

/** One node a scan failed on. */
export interface OmInventoryRunFailingNode {
  node_id: string;
  /** The node name, which the Nodes page is addressed by. Empty when unrecorded. */
  name?: string;
}

/**
 * One entity a refresh attempted, and what came of it.
 *
 * Outcomes, not observations. What the probe found lives on the estate, upserted and
 * current; a receipt carrying the attributes too would be a second copy that goes
 * stale on the next refresh.
 */
export interface OmInventoryRunEntityService {
  service_id?: string | null;
  service_name?: string | null;
  answered: boolean;
  error?: string | null;
}

/**
 * One host a refresh attempted, and what came of it.
 *
 * Host-oriented, because a refresh attempts hosts. A flat service list - which this
 * was - cannot show a machine carrying a PMM client and no database, however many
 * times it is probed, and that machine is the case OM most exists to describe.
 *
 * One dispatch covers every service on a host, so the host owns the timing and the
 * failure; its services carry only what is theirs.
 */
export interface OmInventoryRunEntity {
  node_id: string;
  host_name?: string | null;
  executor_host?: string | null;
  /** How the host was matched to an executor client, or that it was not. */
  resolution: OmExecutorResolution;
  answered: boolean;
  duration_seconds?: number | null;
  /**
   * The dispatch's task history id, so a reader can open the probe's own log.
   *
   * Unset when the dispatch never got one. The receipt otherwise carries outcomes
   * only -- this is a pointer to the observations that were deliberately not kept
   * here, not an observation itself.
   */
  task_history_id?: number | null;
  error?: string | null;
  /** The services on it. Empty is a meaningful answer, not a gap. */
  services: OmInventoryRunEntityService[];
}

/** One refresh with the rows behind its counters, from `GET /runs/{id}`. */
export interface OmInventoryRunDetail {
  run: OmInventoryRun;
  entities: OmInventoryRunEntity[];
}

/** One configuration field, and where its value came from. */
export interface OmInventorySetting {
  key: string;
  value: unknown;
  default_value: unknown;
  type: string;
  reload: OmSettingReload;
  has_override: boolean;
  is_advanced: boolean;
  description?: string | null;
}

/*
 * ---------------------------------------------------------------------------
 * Managed-cluster operations: the lifecycle API at /v1/om/operations and the
 * uninstall trigger + readiness report the confirm flow drives.
 * ---------------------------------------------------------------------------
 */

/**
 * One managed-cluster operation's lifecycle status, as pmm-managed's own set. A string
 * the UI renders; only the active/terminal questions below are branched on.
 */
export type OmOperationStatus =
  | 'checking'
  | 'verify_pending'
  | 'awaiting_confirmation'
  | 'queued'
  | 'running'
  | 'cancelling'
  | 'succeeded'
  | 'failed'
  | 'cancelled'
  | 'rolled_back'
  | 'abandoned'
  | 'external';

/** A host's cleanup outcome recorded when a destructive operation is abandoned partway. */
export type OmResidualHostStatus =
  | 'RESIDUAL_HOST_STATUS_UNSPECIFIED'
  | 'RESIDUAL_HOST_STATUS_REMOVED'
  | 'RESIDUAL_HOST_STATUS_NOT_REMOVED'
  | 'RESIDUAL_HOST_STATUS_STILL_RUNNING';

/** One host's cleanup outcome in an abandoned operation's residual-hosts record. */
export interface OmResidualHost {
  host: string;
  status: OmResidualHostStatus;
}

/**
 * One managed-cluster operation, from `GET /v1/om/operations/{id}`.
 *
 * Params and the review report are withheld from this surface -- they can carry secrets.
 * The uninstall report is a separate, redacted read; see {@link OmUninstallReport}.
 */
export interface OmOperation {
  id: string;
  kind: string;
  kind_version: number;
  cluster_id?: string | null;
  parent_operation_id?: string | null;
  status: OmOperationStatus;
  /** The optimistic-concurrency fence; pass it back to confirm/cancel/resume/abandon. */
  version: number;
  params_revision: number;
  trigger: string;
  report_digest?: string | null;
  /** A stable reason code set once readiness blocks or the operation fails. */
  error_code?: string | null;
  confirmed_by?: string | null;
  cancelled_by?: string | null;
  created_at: string;
  started_at?: string | null;
  finished_at?: string | null;
  not_before?: string | null;
  deadline_at?: string | null;
  /** Per-host cleanup outcomes recorded when the operation was abandoned partway. Empty otherwise. */
  residual_hosts: OmResidualHost[];
  /**
   * The om_bootstrap run an install operation created to carry out the install, once it has
   * one. Unset while an install is still checking, and for kinds that run no bootstrap run.
   */
  bootstrap_run_id?: string | null;
  /** Why a failed backup-agent operation failed, from the step it failed in. */
  error_detail?: string | null;
  /** The host of the member the failed step ran on. */
  error_member_host?: string | null;
  /** The code of why a failed backup-agent operation failed. */
  failure_reason?: string | null;
  /** The operation that replaced this abandoned one. */
  superseded_by?: string | null;
  /** What an unfinished operation waits for and what to do about it; a release names no host here, its report does in `unread_hosts`. */
  waiting_detail?: string | null;
}

/** One dispatch within an operation, from `GET /v1/om/operations/{id}`. */
export interface OmOperationStep {
  id: string;
  target_kind: string;
  target_id: string;
  phase: string;
  step: string;
  attempt: number;
  status: string;
  epoch: number;
  task_history_id?: string | null;
  dispatched_at?: string | null;
  finished_at?: string | null;
}

/** One operation with its dispatched steps, from `GET /v1/om/operations/{id}`. */
export interface OmGetOperationResponse {
  operation: OmOperation;
  steps: OmOperationStep[];
}

/**
 * A member's uninstall readiness, from the report. `ready` and `checking` are states; the
 * rest are hard refusals the dialog renders and that keep Remove disabled.
 */
export type OmUninstallReadiness =
  | 'ready'
  | 'checking'
  | 'marker_absent'
  | 'marker_mismatch'
  | 'host_unreachable'
  | 'cannot_elevate'
  | 'drift';

/**
 * One member's entry in an uninstall readiness report: what the teardown deletes on its
 * host and whether it is ready.
 */
export interface OmUninstallReportMember {
  member_id: string;
  host: string;
  node_id?: string | null;
  data_path?: string | null;
  config_file?: string | null;
  keyfile_path?: string | null;
  log_path?: string | null;
  packages: string[];
  readiness: OmUninstallReadiness;
}

/**
 * An uninstall operation's readiness report, from
 * `GET /v1/om/operations/{id}/uninstallReport`.
 *
 * The redacted review the operator confirms against: what will be removed and whether
 * each member is ready, the confirm phrase and the reviewed digest. Carries no secret.
 */
export interface OmUninstallReport {
  operation_id: string;
  cluster_id: string;
  cluster_name?: string | null;
  /** The phrase the operator types to confirm, e.g. "REMOVE rs-prod ab12cd". */
  confirm_phrase: string;
  /** Echoes the operation's digest; pass it to confirm. Unset until awaiting confirmation. */
  report_digest?: string | null;
  /** Every member is ready and the operation can be confirmed. */
  ready: boolean;
  /** Readiness blocked on package drift: the operator may adopt the live plan rather than be refused. */
  drifted: boolean;
  members: OmUninstallReportMember[];
}

/** A checking uninstall operation, from `POST /v1/om/clusters/{id}:uninstall`. */
export interface OmTriggerUninstallResponse {
  operation_id: string;
}

/** What a release sends, to `POST /v1/om/clusters/{id}:release`; without a choice it removes the typed storage key. */
export interface OmTriggerReleaseRequest {
  cluster_id: string;
  keep_storage_key: boolean;
}

/** The typed storage key a release removes from the hosts or leaves there. */
export interface OmReleaseStorageKey {
  hosts: string[];
  scope: OmSettingSource;
  project_names: string[];
  /** Whether every data-bearing member is known to use the key. */
  on_every_member: boolean;
}

/** What a person decides before a release starts, from `GET /v1/om/releasePlans/{cluster_id}`. */
export interface OmReleasePlan {
  storage_key?: OmReleaseStorageKey | null;
  operation_id?: string | null;
}

/** What a release does, or did, with the storage key, from `GET /v1/om/releaseReports/{operation_id}`. */
export interface OmReleaseReport {
  operation_id: string;
  cluster_id: string;
  keep_storage_key: boolean;
  storage_key?: OmReleaseStorageKey | null;
  uncleaned_hosts: string[];
  /** The hosts the release removed the key from. */
  removed_hosts: string[];
  /** The hosts from which the release could not remove the key, or for which its check did not pass. */
  failed_hosts?: string[];
  /** The hosts that hold the key and whose members have not answered the check, or had not when it ended. */
  unread_hosts?: string[];
}

/** What can be done with a storage key PMM placed on hosts. */
export type OmStorageKeyStatus =
  | 'STORAGE_KEY_STATUS_UNSPECIFIED'
  | 'STORAGE_KEY_STATUS_KEPT'
  | 'STORAGE_KEY_STATUS_DO_NOT_REVOKE'
  | 'STORAGE_KEY_STATUS_REVOKE'
  | 'STORAGE_KEY_STATUS_CANNOT_TELL';

/** A cluster with a storage key on its hosts. */
export interface OmStorageKeyCluster {
  cluster_id: string;
  name: string;
  managed: boolean;
  hosts: { host: string; not_known_since?: string | null }[];
  /** Who chose to keep the key when the cluster was released, unset when nobody did. */
  kept_by?: string | null;
  kept_at?: string | null;
}

/** A storage key PMM placed on hosts and what is known of it since; never the key itself. */
export interface OmStorageKeyNotice {
  key_ref: string;
  scope: OmSettingSource;
  project_name: string;
  status: OmStorageKeyStatus;
  /** Whether PMM still has the key and may put it on hosts. */
  in_use: boolean;
  /** Whether the key, which PMM does not have any more under this id, is still used under another one. */
  same_key_in_use?: boolean;
  /** Whether the storage provider may have changed the key's secret alone. */
  secret_can_change?: boolean;
  clusters: OmStorageKeyCluster[];
  answered_by?: string | null;
  answered_at?: string | null;
}

/** How a member's storage key compares to the one PMM applied. */
export type OmMemberStorageKeyState =
  | 'MEMBER_STORAGE_KEY_STATE_UNSPECIFIED'
  | 'MEMBER_STORAGE_KEY_STATE_IN_PLACE'
  | 'MEMBER_STORAGE_KEY_STATE_OTHER_KEY'
  | 'MEMBER_STORAGE_KEY_STATE_MISSING'
  | 'MEMBER_STORAGE_KEY_STATE_OVERRIDDEN'
  | 'MEMBER_STORAGE_KEY_STATE_NOT_KNOWN';

/** The storage key on one member. */
export interface OmMemberStorageKey {
  member_id: string;
  host: string;
  state: OmMemberStorageKeyState;
  /** Whether the host also has a key that was replaced. */
  replaced_key_left: boolean;
  /** Whether the host has a storage key file of its own that is not used. */
  host_key_file_ignored: boolean;
}

/** From `GET /v1/om/storageKeys`; the members are only those of the cluster asked for. */
export interface OmListStorageKeysResponse {
  notices?: OmStorageKeyNotice[] | null;
  members?: OmMemberStorageKey[] | null;
  can_clean_up?: boolean;
  keys_in_pbm_config?: boolean;
}

/** A checking release operation, from `POST /v1/om/clusters/{id}:release`. */
export interface OmTriggerReleaseResponse {
  operation_id: string;
}

/** What a fix-elevation action sends, to `POST /v1/om/clusters/{id}:fixElevation`; it verifies every data member. */
export interface OmTriggerElevationFixRequest {
  cluster_id: string;
}

/** A checking fix-elevation operation, from `POST /v1/om/clusters/{id}:fixElevation`. */
export interface OmTriggerElevationFixResponse {
  operation_id: string;
}

/** What an Install PBM action sends, to `POST /v1/om/clusters/{id}:installPbm`; no version installs the release PMM ships. */
export interface OmInstallPbmRequest {
  cluster_id: string;
  pbm_version?: string;
}

/** A checking backup-agent install, from `POST /v1/om/clusters/{id}:installPbm`. */
export interface OmInstallPbmResponse {
  operation_id: string;
}

/** A checking backup-agent uninstall, from `POST /v1/om/clusters/{id}:uninstallPbm`. */
export interface OmUninstallPbmResponse {
  operation_id: string;
}

/** A checking backup-agent configure, or the open one, from `POST /v1/om/clusters/{id}:configurePbm`. */
export interface OmConfigurePbmResponse {
  operation_id: string;
}

/** One backup-agent configuration key a configure changes; a storage key carries only its secret_state. */
export interface OmBackupConfigureChange {
  path: string;
  /** JSON text; empty when the key was not set. */
  old_value: string;
  /** JSON text; empty when the change removes the key. */
  new_value: string;
  /** For a storage key only. */
  secret_state: '' | 'set' | 'changed' | 'unchanged' | 'removed';
}

/** The change a configure applies, from `GET /v1/om/backupConfigurePlans/{operation_id}`, admins only. */
export interface OmBackupConfigurePlan {
  operation_id: string;
  cluster_id: string;
  configured_before: boolean;
  changes?: OmBackupConfigureChange[] | null;
  impact?: string[] | null;
  pbm_version: string;
  /** The backup settings changed after the change was proposed, so confirming it is refused. */
  stale: boolean;
  /** PMM does not know what PBM has, so the changes list every key the change sets, without an old value. */
  current_unknown: boolean;
}

/**
 * What the import wizard sends to adopt a replica set, to `POST /v1/om/clusters:import`.
 *
 * The admin credentials are for the route that has PMM create the automation user itself; leaving
 * `admin_username` empty is the show-a-command route, where the operator runs createUser and PMM
 * verifies it. The passwords and TLS client key are sent only here, never read back.
 */
export interface OmTriggerImportRequest {
  seed_service_id: string;
  admin_username?: string;
  admin_password?: string;
  auth_source?: string;
  mechanism?: string;
  tls_ca?: string;
  tls_client?: string;
  project_id?: string;
}

/**
 * One project a managed cluster belongs to, from the projects API
 * (`GET /v1/om/projects`).
 *
 * A project is a configuration grouping, not an access boundary; every cluster is in
 * exactly one, defaulting to the seeded Default.
 */
export interface OmProject {
  id: string;
  name: string;
  /** The always-present Default project: renamable, but never deletable. */
  is_default: boolean;
  /** Live clusters in the project (`removed_at IS NULL`); delete is refused above zero. */
  cluster_count: number;
}

/** A checking import operation, from `POST /v1/om/clusters:import`. */
export interface OmTriggerImportResponse {
  operation_id: string;
}

/**
 * How a member host's pmm-agent can become root to manage it, as the capability probe measured it.
 * Only `ROOT` and `SUDO_ALL` can; the rest cannot. Unspecified (or absent) means not yet measured.
 */
export type OmAgentElevation =
  | 'AGENT_ELEVATION_UNSPECIFIED'
  | 'AGENT_ELEVATION_ROOT'
  | 'AGENT_ELEVATION_SUDO_ALL'
  | 'AGENT_ELEVATION_SUDO_LIMITED'
  | 'AGENT_ELEVATION_NO_NEW_PRIVILEGES'
  | 'AGENT_ELEVATION_NONE';

/** One member in an import review report, from `GET /v1/om/operations/{id}/importReport`. */
export interface OmImportReportMember {
  member_id: string;
  host: string;
  rs_member_id: number;
  /** An arbiter, which PMM reads without a credential and creates no user on. */
  is_arbiter: boolean;
  /** Whether PMM already monitors this member, as a resolved node and service. */
  monitored: boolean;
  node_id?: string | null;
  service_id?: string | null;
  /** How the member host's pmm-agent can become root; absent when the scan did not measure it. */
  agent_elevation?: OmAgentElevation | null;
  /** The OS user the member host's pmm-agent runs as, when measured. */
  agent_user?: string | null;
}

/**
 * An import operation's review report, from `GET /v1/om/operations/{id}/importReport`.
 *
 * The replica set PMM discovered and will adopt, redacted of the operation's params and credentials.
 */
export interface OmImportReport {
  operation_id: string;
  cluster_id?: string | null;
  replica_set_name: string;
  /** How PMM creates its automation user: `admin_creds` or `show_command`. */
  route: string;
  /** Whether PMM creates the record (`imported`) or adopts a monitored one (`installed`). */
  origin: string;
  report_digest?: string | null;
  /** Whether the replica set is ready and the import can be confirmed. */
  ready: boolean;
  members: OmImportReportMember[];
  /**
   * For a show-a-command import that ended without becoming managed, the mongosh command to drop the
   * automation user an operator may have created by hand; unset otherwise.
   */
  manual_removal_command?: string | null;
}

/**
 * A managed cluster's Percona Backup for MongoDB posture, as `ListClusterPbmSummaries`
 * returns it: public state only, never the storage location or a credential.
 */
export type OmPbmState =
  | 'read'
  | 'not_configured'
  | 'unreadable'
  | 'not_installed'
  | 'unknown';

export interface OmPbmAgent {
  host: string;
  version: string;
  role: string;
  ok: boolean;
  storage_error: boolean;
}

export interface OmPbmRunningOp {
  type: string;
  status: string;
  /** The backup the operation takes, restores or deletes. */
  name?: string;
  /** Whether it gave no sign of life for more than 30 seconds, which does not prove that it ended. */
  stalled?: boolean;
}

export interface OmPbmPitr {
  configured: boolean;
  running: boolean;
}

export interface OmPbmBackup {
  name: string;
  type: string;
  status: string;
}

export type OmBackupStatus =
  | 'BACKUP_STATUS_UNSPECIFIED'
  | 'BACKUP_STATUS_RUNNING'
  | 'BACKUP_STATUS_DONE'
  | 'BACKUP_STATUS_FAILED'
  | 'BACKUP_STATUS_CANCELLED'
  | 'BACKUP_STATUS_MISSING';

export type OmBackupOrigin =
  | 'BACKUP_ORIGIN_UNSPECIFIED'
  | 'BACKUP_ORIGIN_ON_DEMAND'
  | 'BACKUP_ORIGIN_FOUND'
  | 'BACKUP_ORIGIN_SCHEDULED';

/** One backup of a managed cluster, from `GET /v1/om/clusters/{id}/backups`. */
export interface OmBackup {
  backup_id: string;
  cluster_id: string;
  /** PBM's name of it, its start time in UTC. */
  name: string;
  type: string;
  status: OmBackupStatus;
  origin: OmBackupOrigin;
  /** The operation that took it, empty for a found one. */
  operation_id: string;
  /** An int64, which the gateway sends as a string. */
  size_bytes?: string | null;
  started_at?: string | null;
  finished_at?: string | null;
  restore_to?: string | null;
  pbm_version: string;
  warnings?: string[] | null;
  last_seen_at?: string | null;
  missing_since?: string | null;
  /** The open operation that deletes it, empty when none does. */
  open_operation_id: string;
  /** The backup policy rule that keeps it, empty for none. */
  rule_id?: string;
  rule_name?: string;
  /** How often PMM failed to delete it for its rule, and why the last time. */
  cleanup_tries?: number;
  cleanup_error?: string;
  /** Whether it goes for its rule only once an admin confirms it. */
  cleanup_unconfirmed?: boolean;
  /** Whether PMM cannot judge it for its rule and so never deletes it. */
  cleanup_unjudged?: boolean;
}

/** When a policy rule takes backups and which it keeps. */
export interface OmBackupPolicyRule {
  rule_id: string;
  name: string;
  enabled: boolean;
  /** Five fields, read in time_zone. */
  cron: string;
  time_zone: string;
  type: string;
  /** Either this or keep_days is set. */
  keep_last?: number | null;
  keep_days?: number | null;
  start_limit_minutes: number;
  next_due_at?: string | null;
}

/** A rule as a write sends it; without its id it is a new rule, and the backups of the old one are never cleaned up. */
export type OmBackupPolicyRuleInput = Omit<OmBackupPolicyRule, 'next_due_at'>;

/** A named set of rules that clusters share, from `GET /v1/om/backupPolicies`. */
export interface OmBackupPolicy {
  policy_id: string;
  name: string;
  description: string;
  enabled: boolean;
  /** An int64, which the gateway sends as a string. */
  version: string;
  rules?: OmBackupPolicyRule[] | null;
  /** The managed clusters it applies to; other scopes may name it too. */
  clusters?:
    | { cluster_id: string; name: string; source: OmSettingSource }[]
    | null;
}

export interface OmBackupPolicyInput {
  name: string;
  description: string;
  enabled: boolean;
  rules: OmBackupPolicyRuleInput[];
  /** The scopes that begin or stop using the policy; the others stay as they are. */
  scopes: OmBackupPolicyScopeChange[];
}

/** What one scope itself sets as its policy: the global one without an id, a project, or a managed cluster with its project. */
export interface OmBackupPolicyScope {
  project_id: string;
  cluster_id: string;
  name: string;
  /** A policy's id, `none` for no scheduled backups, or empty when the scope inherits. */
  policy: string;
}

export interface OmBackupPoliciesResponse {
  policies?: OmBackupPolicy[] | null;
  scopes?: OmBackupPolicyScope[] | null;
}

/** Makes one scope use the policy that is written, or inherit again; PMM refuses it when the scope's policy is not `previous` by now. */
export interface OmBackupPolicyScopeChange extends OmSettingScope {
  use: boolean;
  previous: string;
}

/** The backups a policy change deletes, now or after the next good one, from `POST /v1/om/backupPolicies/{id}:previewUpdate`. */
export interface OmBackupPolicyPreview {
  clusters?:
    | {
        cluster_id: string;
        cluster_name: string;
        backups: number;
        /** How many of them go now; the others go after the next good one. */
        backups_now?: number;
        /** How many of these stay for up to an hour, as they were just checked for a restore. */
        backups_checked?: number;
        oldest_at?: string | null;
        newest_at?: string | null;
      }[]
    | null;
  total_backups: number;
  /** What the change sends back to confirm exactly these backups. */
  digest: string;
}

export type OmBackupScheduleState =
  | 'BACKUP_SCHEDULE_STATE_UNSPECIFIED'
  | 'BACKUP_SCHEDULE_STATE_ACTIVE'
  | 'BACKUP_SCHEDULE_STATE_NO_POLICY'
  | 'BACKUP_SCHEDULE_STATE_POLICY_OFF'
  | 'BACKUP_SCHEDULE_STATE_BACKUP_OFF'
  | 'BACKUP_SCHEDULE_STATE_PAUSED'
  | 'BACKUP_SCHEDULE_STATE_NOT_CONFIGURED'
  | 'BACKUP_SCHEDULE_STATE_HELD'
  | 'BACKUP_SCHEDULE_STATE_NO_RULE_ON';

export type OmScheduledBackupState =
  | 'SCHEDULED_BACKUP_STATE_UNSPECIFIED'
  | 'SCHEDULED_BACKUP_STATE_WAITING'
  | 'SCHEDULED_BACKUP_STATE_STARTED'
  | 'SCHEDULED_BACKUP_STATE_SKIPPED'
  | 'SCHEDULED_BACKUP_STATE_MISSED';

/** What became of one due time of a rule. */
export interface OmScheduledBackup {
  run_id: string;
  rule_id: string;
  rule_name: string;
  due_at: string;
  start_by: string;
  state: OmScheduledBackupState;
  reason: string;
  detail: string;
  /** Its latest operation, and that one's status; a started backup is good only once it succeeded. */
  operation_id: string;
  operation_status: OmOperationStatus | '';
}

export interface OmListScheduledBackupsResponse {
  scheduled_backups?: OmScheduledBackup[] | null;
  total_items: number;
  total_pages: number;
}

/** How a managed cluster's scheduled backups stand, as its backup summary has it. */
export interface OmBackupScheduleSummary {
  state: OmBackupScheduleState;
  held_since?: string | null;
  held_by_operation_id?: string;
  last_problem?: OmScheduledBackup | null;
  overdue?: boolean;
  undeletable_backups?: number;
  /** How many rules that are on take no backups, as PMM cannot read their schedule. */
  unreadable_rules?: number;
  /** Since when PMM has been unable to delete old backups; set once that lasts an hour. */
  cleanup_stopped_since?: string | null;
}

export interface OmScheduledRule {
  rule_id: string;
  name: string;
  enabled: boolean;
  next_due_at?: string | null;
  schedule_error?: string;
  last_problem?: OmScheduledBackup | null;
  overdue?: boolean;
}

/** The policy of a managed cluster and what it does there, from `GET /v1/om/clusters/{id}/backupSchedule`. */
export interface OmBackupSchedule {
  state: OmBackupScheduleState;
  policy_id?: string;
  policy_name?: string;
  rules?: OmScheduledRule[] | null;
  undeletable_backups?: number;
  /** How many backups the policy does not keep, now or after the next good one, that wait for a confirmation. */
  unconfirmed_backups?: number;
  /** What a confirmation of exactly these backups sends. */
  unconfirmed_digest?: string;
  /** How many of them go once confirmed; the others go after the next good one. */
  unconfirmed_now?: number;
  /** How many of these stay for up to an hour, as they were just checked for a restore. */
  unconfirmed_checked?: number;
  /** Whether PMM still compares the backups with new rules, so that the unconfirmed ones can change. */
  comparing?: boolean;
  /** When the oldest and the newest of them started. */
  unconfirmed_oldest_at?: string | null;
  unconfirmed_newest_at?: string | null;
  /** How many backups PMM cannot judge and leaves to a person. */
  unjudged_backups?: number;
  /** Since when, and why, PMM has been unable to delete old backups; set once that lasts an hour. */
  cleanup_stopped_since?: string | null;
  cleanup_stopped_detail?: string;
  held_since?: string | null;
  held_by_operation_id?: string;
}

export interface OmListBackupsResponse {
  backups?: OmBackup[] | null;
  total_items: number;
  total_pages: number;
}

/** A checking backup, or the open one, from `POST /v1/om/clusters/{id}:runBackup`. */
export interface OmRunBackupResponse {
  operation_id: string;
}

/** A checking delete, or the open one, from `DELETE /v1/om/backups/{id}`. */
export interface OmDeleteBackupResponse {
  operation_id: string;
}

/** The collections that make a backup doubtful, from `GET /v1/om/backupRisks/{id}`; an empty list means none only when it is known. */
export interface OmBackupRisks {
  namespaces_at_risk_known: boolean;
  /** The collections of which the backup may lack data. */
  namespaces_at_risk?: string[] | null;
  restore_may_stop_known: boolean;
  /** The collections that can stop a restore after the current data is deleted. */
  restore_may_stop?: string[] | null;
}

/** One thing to know before a restore, or that it found on its way. */
export interface OmRestoreFinding {
  code: string;
  blocking: boolean;
  text: string;
}

export interface OmRestoreDatabase {
  name: string;
  /** An int64, which the gateway sends as a string. */
  size_bytes?: string | null;
}

/** One name that a backup and its cluster do not share, or in which they differ. */
export interface OmRestoreDifference {
  name: string;
  index: string;
  fields?: string[] | null;
}

/** One kind of difference: its first items, and how many there are. */
export interface OmRestoreDifferences {
  items?: OmRestoreDifference[] | null;
  total: number;
}

export interface OmRestoreNotCompared {
  code: string;
  text: string;
  /** Whether a part of the backup or the cluster was not known. */
  unknown: boolean;
  items?: OmRestoreDifferences | null;
}

export type OmRestoreComparisonResult =
  | 'RESTORE_COMPARISON_RESULT_UNSPECIFIED'
  | 'RESTORE_COMPARISON_RESULT_DIFFERS'
  | 'RESTORE_COMPARISON_RESULT_INCOMPLETE'
  | 'RESTORE_COMPARISON_RESULT_MATCHES_COMPARED';

/** How a cluster differs from a backup; none of it looks at documents. */
export interface OmRestoreComparison {
  result: OmRestoreComparisonResult;
  databases_dropped?: OmRestoreDatabase[] | null;
  databases_not_in_backup?: OmRestoreDifferences | null;
  namespaces_missing?: OmRestoreDifferences | null;
  namespaces_extra?: OmRestoreDifferences | null;
  namespaces_kept?: OmRestoreDifferences | null;
  options_differ?: OmRestoreDifferences | null;
  indexes_missing?: OmRestoreDifferences | null;
  indexes_extra?: OmRestoreDifferences | null;
  indexes_differ?: OmRestoreDifferences | null;
  users_removed?: OmRestoreDifferences | null;
  users_returning?: OmRestoreDifferences | null;
  roles_removed?: OmRestoreDifferences | null;
  roles_returning?: OmRestoreDifferences | null;
  not_compared?: OmRestoreNotCompared[] | null;
}

/** The connections one application holds to the primary as one user. */
export interface OmRestoreClient {
  application: string;
  user: string;
  connections: number;
  active: number;
}

/** What a restore check found, from `GET /v1/om/restoreChecks/{id}`. */
export interface OmRestoreReport {
  operation_id: string;
  backup_id: string;
  cluster_id: string;
  backup_name: string;
  captured_at: string;
  restorable: boolean;
  findings?: OmRestoreFinding[] | null;
  /** Unset when the cluster could not be read. */
  comparison?: OmRestoreComparison | null;
  clients?: OmRestoreClient[] | null;
  client_connections: number;
  clients_truncated: boolean;
  restore_to?: string | null;
  last_write?: string | null;
}

/** How far a restore got, as far as PMM can tell. */
export type OmRestoreState =
  | 'RESTORE_STATE_UNSPECIFIED'
  | 'RESTORE_STATE_PLANNED'
  | 'RESTORE_STATE_SENDING'
  | 'RESTORE_STATE_RUNNING'
  | 'RESTORE_STATE_DONE'
  | 'RESTORE_STATE_FAILED'
  | 'RESTORE_STATE_LOST'
  | 'RESTORE_STATE_UNFENCED'
  | 'RESTORE_STATE_NOT_STARTED'
  | 'RESTORE_STATE_UNKNOWN';

/** Whether PMM's own write block is on, off, or was to go on without PMM having seen it on. */
export type OmWriteBlockState =
  | 'WRITE_BLOCK_STATE_UNSPECIFIED'
  | 'WRITE_BLOCK_STATE_ON'
  | 'WRITE_BLOCK_STATE_OFF'
  | 'WRITE_BLOCK_STATE_UNKNOWN';

/** A restore, from `GET /v1/om/restores/{id}`. */
export interface OmRestore {
  operation_id: string;
  cluster_id: string;
  backup_id: string;
  backup_name: string;
  /** What to type to confirm or abandon it; unset until it awaits a confirmation. */
  confirm_phrase?: string | null;
  databases?: OmRestoreDatabase[] | null;
  notices?: OmRestoreFinding[] | null;
  state: OmRestoreState;
  /** What it found on its way. */
  warnings?: OmRestoreFinding[] | null;
  /** The clients seen connected while the restore ran that may have written. */
  clients?: OmRestoreClient[] | null;
  /** Whether it began to drop data, so that the cluster is only partly restored unless it finished. */
  data_dropped: boolean;
  /** Whether PMM has lost sight of it, while it may go on. */
  silent: boolean;
  /** The host of the member it waits for. */
  waits_for: string;
  /** The host PMM gets no answer from, empty when none. */
  unanswered_host?: string;
  /** Since when PMM waits for that answer. */
  unanswered_since?: string | null;
  /** The namespace its error names. */
  error_namespace: string;
  /** How the cluster differs from the backup afterwards; unset until compared. */
  comparison?: OmRestoreComparison | null;
  /** When PMM began to send it to PBM, unset while it surely did not. */
  sent_at?: string | null;
  updated_at?: string | null;
  /** Whether it may still be writing or may still start. */
  may_be_writing: boolean;
  /** Whether a new restore may replace this failed one. */
  can_restore_again: boolean;
  /** Whether PMM's write block is on now. */
  write_block: OmWriteBlockState;
  /** Whether a resume is taken now. */
  can_resume: boolean;
  /** Whether an abandon that does not say would lift PMM's write block now. */
  abandon_allows_writes: boolean;
  /** Why such an abandon would keep the block, empty when it would not. */
  write_block_stays_reason: string;
  /** The check it was started from. */
  check_operation_id: string;
}

/** An abandoned operation, and what became of a restore's write block. */
export interface OmAbandonOperationResponse {
  operation: OmOperation;
  /** The operation that lifts the block, empty when none does. */
  allow_writes_operation_id?: string;
  /** Whether the block stays until somebody allows writes. */
  write_block_kept?: boolean;
}

/** The lift of a write block, or the open one, from `POST /v1/om/clusters/{id}:allowWrites`. */
export interface OmAllowWritesResponse {
  operation_id: string;
  /** Whether a restore may still be writing. */
  restore_may_be_writing: boolean;
}

/** A restore check or a restore, or the open one, from its trigger. */
export interface OmRestoreTriggerResponse {
  operation_id: string;
}

export interface OmPbmMemberHost {
  member_id: string;
  host: string;
  installed: boolean;
  package_version?: string | null;
  cli_version?: string | null;
  unit_active?: string | null;
  unit_restarts?: number | null;
  read_reason?: string | null;
  uri_on_command_line: boolean;
  uri_names_database?: boolean | null;
  /** Whether the member's backup host facts have been read at all. */
  seen: boolean;
  /** How the connection file PMM wrote protects the agent's password; unset where PMM wrote none. */
  connection_form?: OmPbmConnectionForm | null;
}

/** `encrypted` with systemd-creds; the others keep the password in a file root, or root and mongod, can read. */
export type OmPbmConnectionForm =
  | 'encrypted'
  | 'load_credential'
  | 'group_file';

export interface OmPbmSummary {
  /** The managed cluster's id (`om_clusters.id`), joining to OmClusterRow.om_cluster_id. */
  cluster_id: string;
  state: OmPbmState;
  reason: string;
  storage_type: string;
  agents?: OmPbmAgent[] | null;
  running?: OmPbmRunningOp | null;
  pitr?: OmPbmPitr | null;
  last_backup?: OmPbmBackup | null;
  backup_count: number;
  read_at?: string | null;
  attempted_at?: string | null;
  /** Whether the read is older than three read intervals. */
  stale: boolean;
  members?: OmPbmMemberHost[] | null;
  /** Whether PMM has backup-agent items on the cluster. */
  installed_by_operations?: boolean;
  /** The cluster's backup owner, empty when none is recorded. */
  backup_owner?: string;
  /** How far the cluster's backup settings are applied to its backup agents. */
  configure?: OmPbmConfigureState | null;
  /** Since when a restore has left the cluster only partly restored. */
  partly_restored_since?: string | null;
  /** Whether PMM did not see that restore delete data, so that the cluster may still be whole. */
  partly_restored_uncertain?: boolean;
  /** Since when PMM's write block is on after a restore. */
  writes_blocked_since?: string | null;
  /** Whether the latest read found writes blocked by someone other than PMM. */
  writes_blocked_elsewhere?: boolean;
  /** What to type to mark a partly restored cluster as repaired. */
  mark_repaired_phrase?: string | null;
  /** Unset when PMM could not read it. */
  schedule?: OmBackupScheduleSummary | null;
}

/** The configure states the UI names; a state it does not know adds no chip or notice. */
export type OmPbmConfigureStateName =
  | 'none'
  | 'checking'
  | 'awaiting_approval'
  | 'applying'
  | 'applied'
  | 'pending_apply'
  | 'cannot_apply'
  | 'failed';

/** Why a cluster's configure state is what it is, as PbmConfigureState.reason names it. */
export type OmPbmConfigureReason =
  | 'members_unread'
  | 'config_unknown'
  | 'storage_change_unfinished'
  | 'storage_key_replaced'
  | 'storage_key_missing'
  | 'storage_key_not_running'
  | 'storage_not_set'
  | 'credentials_not_set'
  | 'typed_keys_closed'
  | 'not_managed'
  | 'storage_invalid'
  | 'not_renderable'
  | 'agent_cannot_elevate'
  | 'agent_sudo_limited'
  | 'agent_no_new_privileges'
  | 'pbm_agent_missing'
  | 'pbm_version_mismatch'
  | 'pbm_key_file_too_open'
  | 'agents_not_ready'
  | 'agent_stale'
  | 'agent_unconnected'
  | 'agent_version'
  | 'agents_missing'
  | 'no_connection'
  | 'no_tmpfs'
  | 'no_mongosh'
  | 'agents_unread'
  | 'privilege'
  | 'target_unavailable'
  | 'no_agent_connected'
  | 'no_outcome'
  | 'invalid_result'
  | 'step_lost'
  | 'pbm_busy'
  | 'config_refused'
  | 'masked_value'
  | 'resync_refused'
  | 'resync_unknown'
  | 'settings_changed'
  | 'storage_unreachable'
  | 'resync_not_finished'
  | 'config_not_applied'
  | 'agents_not_ok'
  | 'state_not_refreshed'
  | 'agent_not_running'
  | 'agent_context_unsupported'
  | 'storage_dir_missing'
  | 'storage_dir_not_writable'
  | 'storage_marker_exists'
  | 'storage_not_shared'
  | 'storage_not_readable'
  | 'storage_owner_mismatch'
  | 'storage_check_timed_out'
  | 'storage_check_failed'
  | 'storage_check_mixed'
  | 'storage_agent_unmatched'
  | 'storage_members_unchecked'
  | 'storage_directory_not_sealed'
  | 'operation_timed_out'
  | 'failed'
  | 'blocked';

export interface OmPbmConfigureState {
  /** An {@link OmPbmConfigureStateName}, read as a string so a newer server's state degrades to none. */
  state: string;
  /** The configure operation the state comes from, empty when none does. */
  operation_id: string;
  applied_at?: string | null;
  /** An {@link OmPbmConfigureReason}, read as a string so a newer server's reason degrades to a generic one; empty when there is nothing to say. */
  reason?: string;
  /** The reason as the server words it, naming the members or hosts it concerns; empty when it has no text. */
  detail?: string;
}

export interface OmListClusterPbmSummariesResponse {
  summaries?: OmPbmSummary[] | null;
}

/** Where an Operations setting's effective value came from. */
export type OmSettingSource =
  | 'OM_SETTING_SOURCE_UNSPECIFIED'
  | 'OM_SETTING_SOURCE_CLUSTER'
  | 'OM_SETTING_SOURCE_PROJECT'
  | 'OM_SETTING_SOURCE_GLOBAL'
  | 'OM_SETTING_SOURCE_DEFAULT';

/** One Operations policy setting resolved for a scope; a secret, and an admin-only value read by a viewer, carry no value. */
export interface OmSetting {
  key: string;
  value?: unknown;
  source: OmSettingSource;
  has_override: boolean;
  secret: boolean;
  is_set: boolean;
  description?: string | null;
  admin_only?: boolean;
  converges_onto_hosts?: boolean;
}

export interface OmSettingsResponse {
  settings?: OmSetting[] | null;
}

/** The scope a settings read or write acts on: a cluster, a project, or neither for the global scope. */
export interface OmSettingScope {
  cluster_id?: string;
  project_id?: string;
}

export interface OmUpdateSettingsRequest extends OmSettingScope {
  values: Record<string, unknown>;
}

export type OmBackupStorageType = 's3' | 's3_compatible' | 'filesystem';

export type OmBackupCredentialSource = 'host' | 'pmm';

/** The `backup.storage` value as stored, which GetAdminSettings returns to admins only. */
export interface OmBackupStorage {
  type: OmBackupStorageType;
  s3?: { endpoint?: string; region?: string; bucket?: string } | null;
  filesystem?: { path?: string } | null;
  path_template?: string;
  credential_source?: OmBackupCredentialSource;
}

export type OmBackupStorageTypeEnum =
  | 'BACKUP_STORAGE_TYPE_S3'
  | 'BACKUP_STORAGE_TYPE_S3_COMPATIBLE'
  | 'BACKUP_STORAGE_TYPE_FILESYSTEM';

export type OmBackupCredentialSourceEnum =
  | 'BACKUP_CREDENTIAL_SOURCE_HOST'
  | 'BACKUP_CREDENTIAL_SOURCE_PMM';

/** A backup storage as UpdateBackupStorage takes it. */
export interface OmBackupStorageInput {
  type: OmBackupStorageTypeEnum;
  s3?: { endpoint?: string; region?: string; bucket: string };
  filesystem?: { path: string };
  path_template?: string;
  credential_source?: OmBackupCredentialSourceEnum;
}

export interface OmUpdateBackupStorageRequest extends OmSettingScope {
  storage?: OmBackupStorageInput;
  inherit_storage?: boolean;
  credentials?: { access_key_id: string; secret_access_key: string };
  clear_credentials?: boolean;
}

/** The scope's backup storage settings as they stand, and the configure a cluster's change became. */
export interface OmUpdateBackupStorageResponse {
  settings?: OmSetting[] | null;
  operation_id?: string | null;
}

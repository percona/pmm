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

import type { ChipProps } from '@mui/material/Chip';
import type {
  OmBootstrapRunStatus,
  OmBootstrapStepStatus,
  OmClusterHealth,
  OmClusterType,
  OmHostDatabaseState,
  OmOperationStatus,
  OmPbmConfigureReason,
  OmPbmConfigureState,
  OmPbmConfigureStateName,
  OmPbmState,
  OmProcessRole,
  OmScanErrorCode,
  OmTopologyRunStatus,
  OmServiceStatus,
  OmUnavailableReason,
} from './types';

/**
 * Operations' own routes, relative to wherever the shell mounts the plugin.
 *
 * One route per *job*, with tabs inside for the flavours of it -- the rule the whole
 * structure follows (see om-design-review/structure-and-glossary-proposal.md). So the
 * cluster and service readings of one snapshot are two tabs on {@link OM_ROUTE_FLEET}
 * rather than two routes, and a scan's history sits beside an install's on
 * {@link OM_ROUTE_AUTOMATIONS} rather than on a page called Inventory, which collided
 * with PMM's own.
 */
export const OM_ROUTE_FLEET = '';
/** The machines, and where a scan or an install of one starts. */
export const OM_ROUTE_NODES = 'nodes';
/** The install wizard, given a node selection made on {@link OM_ROUTE_NODES}. */
export const OM_ROUTE_INSTALL = 'nodes/install';
export const OM_ROUTE_AUTOMATIONS = 'automations';
/** This app's own configuration. PMM's on/off switch stays in PMM's settings. */
export const OM_ROUTE_SETTINGS = 'settings';
/** The projects management view. */
export const OM_ROUTE_PROJECTS = 'projects';
/** The backup policies that clusters share. */
export const OM_ROUTE_BACKUP_POLICIES = 'backup-policies';

/**
 * The routes that existed before the structure changed, kept only to redirect.
 *
 * Nothing has shipped, so these owe nobody a URL -- but the feature build is already
 * out with people clicking round it, and a dead link in a review is a bug report that
 * costs more to answer than the three lines it takes to avoid.
 */
export const OM_LEGACY_REDIRECTS: Record<string, string> = {
  services: `${OM_ROUTE_FLEET}?tab=services`,
  hosts: OM_ROUTE_NODES,
  'hosts/bootstrap': OM_ROUTE_INSTALL,
  inventory: `${OM_ROUTE_AUTOMATIONS}?tab=scans`,
};

/**
 * How far back pmm-managed reads metrics, so how far back "last seen up" can reach
 * (`metricsLookback` in managed/services/om/catalog.go).
 */
export const METRICS_LOOKBACK = '24 hours';

export const SERVICE_STATUS_LABEL: Record<OmServiceStatus, string> = {
  SERVICE_STATUS_UNSPECIFIED: 'Unknown',
  SERVICE_STATUS_UP: 'Up',
  SERVICE_STATUS_DOWN: 'Down',
};

export const SERVICE_STATUS_COLOR: Record<OmServiceStatus, ChipProps['color']> =
  {
    SERVICE_STATUS_UNSPECIFIED: 'default',
    SERVICE_STATUS_UP: 'success',
    SERVICE_STATUS_DOWN: 'error',
  };

/** Display names for the process roles, which the raw values abbreviate heavily. */
export const PROCESS_ROLE_LABEL: Record<OmProcessRole, string> = {
  PROCESS_ROLE_UNSPECIFIED: 'Unknown',
  PROCESS_ROLE_MONGOD: 'mongod',
  PROCESS_ROLE_MONGOS: 'Router',
  PROCESS_ROLE_CONFIGSVR: 'Config server',
  PROCESS_ROLE_SHARDSVR: 'Shard',
  PROCESS_ROLE_ARBITER: 'Arbiter',
};

/** How each cluster state reads on Overview: the word, then the colour behind it. */
/** Reading that means "not measured" in the two percentage fields. */
export const UNMEASURED = -1;

export const CLUSTER_HEALTH_LABEL: Record<OmClusterHealth, string> = {
  healthy: 'Healthy',
  degraded: 'Degraded',
  down: 'Down',
  unknown: 'Unknown',
};

/** A cluster's inferred shape; UNSPECIFIED only occurs on a never-built document. */
export const CLUSTER_TYPE_LABEL: Partial<Record<OmClusterType, string>> = {
  CLUSTER_TYPE_REPLICA_SET: 'Replica set',
  CLUSTER_TYPE_SHARDED: 'Sharded',
  CLUSTER_TYPE_STANDALONE: 'Standalone',
};

export const CLUSTER_HEALTH_COLOR: Record<OmClusterHealth, ChipProps['color']> =
  {
    healthy: 'success',
    degraded: 'warning',
    down: 'error',
    unknown: 'default',
  };

/** A managed cluster's backup state as the Clusters tab labels it. */
export const PBM_STATE_LABEL: Record<OmPbmState, string> = {
  read: 'Configured',
  not_configured: 'Not configured',
  unreadable: 'Unreadable',
  not_installed: 'No agent',
  unknown: 'Unknown',
};

export const PBM_STATE_COLOR: Record<OmPbmState, ChipProps['color']> = {
  read: 'success',
  not_configured: 'warning',
  unreadable: 'error',
  not_installed: 'default',
  unknown: 'default',
};

interface PbmConfigureChip {
  label: string;
  color: ChipProps['color'];
  title: string;
}

/** The chip an open or unapplied configure state adds beside the backup state; a failed one's comes from its reason. */
const PBM_CONFIGURE_CHIP: Partial<
  Record<OmPbmConfigureStateName, PbmConfigureChip>
> = {
  checking: {
    label: 'Checking',
    color: 'default',
    title: 'PMM is checking the members before the change can be approved.',
  },
  awaiting_approval: {
    label: 'Awaiting approval',
    color: 'default',
    title: "A change to the backup settings awaits an admin's approval.",
  },
  applying: {
    label: 'Applying',
    color: 'info',
    title: 'PBM is taking the backup settings.',
  },
  pending_apply: {
    label: 'Settings not applied',
    color: 'warning',
    title: 'PBM on this cluster does not have these settings yet.',
  },
  cannot_apply: {
    label: 'Cannot apply',
    color: 'error',
    title: "PMM cannot build PBM's configuration from the backup settings.",
  },
};

/** What a failed configure's reason says failed; a reason not named here is `other`. */
type PbmConfigureFailure =
  | 'check'
  | 'apply'
  | 'storage'
  | 'unverified'
  | 'differs'
  | 'unchecked'
  | 'other';

const PBM_CONFIGURE_FAILURE: Partial<
  Record<OmPbmConfigureReason, PbmConfigureFailure>
> = {
  agent_cannot_elevate: 'check',
  agent_sudo_limited: 'check',
  agent_no_new_privileges: 'check',
  pbm_agent_missing: 'check',
  pbm_version_mismatch: 'check',
  pbm_key_file_too_open: 'check',
  agents_not_ready: 'check',
  agent_stale: 'check',
  agent_unconnected: 'check',
  agent_version: 'check',
  agents_missing: 'check',
  agents_unread: 'check',
  // The checks of a filesystem storage's shared directory, which run before the apply.
  agent_not_running: 'check',
  agent_context_unsupported: 'check',
  storage_dir_missing: 'check',
  storage_dir_not_writable: 'check',
  storage_marker_exists: 'check',
  storage_not_shared: 'check',
  storage_not_readable: 'check',
  storage_owner_mismatch: 'check',
  storage_check_timed_out: 'check',
  storage_check_failed: 'check',
  storage_check_mixed: 'check',
  storage_agent_unmatched: 'check',
  // A shared directory PMM cannot check on every member: the fix is to abandon the configure and start another.
  storage_members_unchecked: 'unchecked',
  storage_directory_not_sealed: 'unchecked',
  pbm_busy: 'apply',
  config_refused: 'apply',
  masked_value: 'apply',
  settings_changed: 'apply',
  typed_keys_closed: 'apply',
  storage_unreachable: 'storage',
  resync_refused: 'unverified',
  resync_unknown: 'unverified',
  resync_not_finished: 'unverified',
  state_not_refreshed: 'unverified',
  agents_not_ok: 'unverified',
  config_not_applied: 'differs',
};

const PBM_CONFIGURE_FAILED_CHIP: Record<PbmConfigureFailure, PbmConfigureChip> =
  {
    check: {
      label: 'Check failed',
      color: 'error',
      title:
        'A check before the apply failed: fix it, then resume or abandon it from the Backup actions.',
    },
    apply: {
      label: 'Apply failed',
      color: 'error',
      title:
        'PBM did not take the backup settings: resume or abandon it from the Backup actions.',
    },
    storage: {
      label: 'Storage error',
      color: 'error',
      title:
        'PBM took the backup settings, but the storage is unreachable or not initialized.',
    },
    unverified: {
      label: 'Not verified',
      color: 'warning',
      title:
        'PBM took the backup settings, but PMM could not verify that PBM uses them.',
    },
    differs: {
      label: 'Config differs',
      color: 'error',
      title:
        "PBM's configuration on the cluster does not match what PMM applied.",
    },
    unchecked: {
      label: 'Cannot check storage',
      color: 'error',
      title:
        'PMM cannot check the shared storage directory for this configure: abandon it from the Backup actions, then configure PBM again.',
    },
    other: {
      label: 'Configure failed',
      color: 'error',
      title:
        'Configuring PBM did not finish: resume or abandon it from the Backup actions.',
    },
  };

/** The reason a checking or applied configure names members PMM has not read. */
export const PBM_REASON_MEMBERS_UNREAD = 'members_unread';

/** The reason an applying configure names hosts whose backup agents are not ok. */
export const PBM_REASON_AGENTS_NOT_OK = 'agents_not_ok';

/** The reason settings wait to be applied while PMM does not know which ones PBM has. */
export const PBM_REASON_CONFIG_UNKNOWN = 'config_unknown';

/** The reason settings wait to be applied while a change of the storage key reached only some members. */
export const PBM_REASON_KEY_CHANGE_UNFINISHED = 'storage_change_unfinished';

/** What an applied configure state's reason says of the storage keys: the chip beside the backup state. */
const PBM_APPLIED_KEY_CHIP: Partial<
  Record<OmPbmConfigureReason, PbmConfigureChip>
> = {
  storage_key_missing: {
    label: 'Storage key missing',
    color: 'warning',
    title: 'The storage key PMM applied is missing on some members.',
  },
  storage_key_not_running: {
    label: 'Storage key not used',
    color: 'warning',
    title: 'pbm-agent does not run with the storage key on some members.',
  },
};

/** The chip a configure state adds, by its reason when it failed; for applied, only while some members are unread; none for none or a state the UI does not know. */
export const pbmConfigureChip = (
  configure: OmPbmConfigureState
): PbmConfigureChip | undefined => {
  const { state, reason = '' } = configure;
  if (state === 'applied') {
    return reason === PBM_REASON_MEMBERS_UNREAD
      ? {
          label: 'Not yet read',
          color: 'info',
          title:
            'PBM has the backup settings, but PMM has not read them on every member yet.',
        }
      : ownValue(PBM_APPLIED_KEY_CHIP, reason);
  }
  if (state === 'failed') {
    return PBM_CONFIGURE_FAILED_CHIP[
      ownValue(PBM_CONFIGURE_FAILURE, reason) ?? 'other'
    ];
  }
  const chip = ownValue(PBM_CONFIGURE_CHIP, state);
  return chip && state === 'checking' && reason === PBM_REASON_MEMBERS_UNREAD
    ? { ...chip, color: 'warning' }
    : chip;
};

/** Whether a failed configure's reason rules out resuming it, so the only way on is to abandon it and configure again. */
export const pbmConfigureAbandonOnly = (reason = ''): boolean =>
  ownValue(PBM_CONFIGURE_FAILURE, reason) === 'unchecked';

/** A record's own value for a key the server sends, undefined for any other key. */
export function ownValue<V>(
  record: Partial<Record<string, V>>,
  key: string
): V | undefined {
  // Not Object.hasOwn: the PMM app compiles this plugin against lib ES2020.
  return Object.prototype.hasOwnProperty.call(record, key)
    ? record[key]
    : undefined;
}

/** Worst first: the order the Backup filter offers and the Backup column sorts by. */
export const PBM_STATE_ORDER: OmPbmState[] = [
  'unreadable',
  'not_configured',
  'not_installed',
  'unknown',
  'read',
];

export const PBM_STATE_OPTIONS = PBM_STATE_ORDER.map((state) => ({
  value: state,
  label: PBM_STATE_LABEL[state],
}));

/** A state's sort rank; a value outside the known set sorts after every known one. */
export const pbmStateRank = (state: OmPbmState): number => {
  const rank = PBM_STATE_ORDER.indexOf(state);
  return rank < 0 ? PBM_STATE_ORDER.length : rank;
};

/**
 * How each of the three database states reads on the Hosts page.
 *
 * The middle one is the whole reason there are three. A host with no *registered*
 * service may still be running a mongod - an arbiter that was not added to PMM, most
 * often - and calling that host empty would invite someone to install a database over
 * a port already in use.
 */
export const HOST_DATABASE_STATE_LABEL: Record<OmHostDatabaseState, string> = {
  has_service: 'Monitored',
  unregistered_only: 'Unregistered mongod',
  installable: 'No database',
};

export const HOST_DATABASE_STATE_COLOR: Record<
  OmHostDatabaseState,
  ChipProps['color']
> = {
  has_service: 'success',
  unregistered_only: 'warning',
  installable: 'default',
};

export const HOST_DATABASE_STATE_PHRASE: Record<OmHostDatabaseState, string> = {
  has_service: 'PMM has at least one registered MongoDB service on this node',
  unregistered_only:
    'No service PMM knows about, but a scan found a mongod running - most likely an arbiter that was not added to PMM. Not an empty node.',
  installable:
    'No registered service and no mongod found. This is where a database can be installed.',
};

/**
 * What each kind of scan failure is called, and what to do about it.
 *
 * One table so the Nodes row, its detail panel and anything after them cannot drift
 * apart on what a code means. `hint` is null where there is nothing a reader can do
 * that the raw error does not already say better: for `unknown` the raw error is the
 * only honest answer, so the page shows that and no advice.
 *
 * A hint never points at a log: the scan's own output lives on the node and in the
 * job runner, neither of which a DBA reading this page can open from here.
 */
export const SCAN_ERROR_KIND: Record<
  OmScanErrorCode,
  { label: string; hint: string | null }
> = {
  dispatch_rejected: {
    label: 'Scan not queued',
    hint: 'The scan could not be queued. This is usually temporary load on PMM Extensions; it is retried on the next scan.',
  },
  not_started: {
    label: 'Scan never started',
    hint: "The scan was queued but never started. Check that PMM Extensions' workers are running.",
  },
  timed_out: {
    label: 'Scan timed out',
    hint: 'The scan started but did not finish in time. Check that the node is up and not overloaded.',
  },
  blocked: {
    label: 'Scan could not be stopped',
    hint: 'A scan that was given up on could not be stopped and may still be running on the node. It does not hold up later scans. Check that the node is up and not overloaded.',
  },
  environment_setup_failed: {
    label: 'Environment setup failed',
    hint: "The node could not prepare the scan's Python environment. Install python3 and python3-venv, and allow the node to reach PyPI or configure a pip mirror or proxy.",
  },
  scan_crashed: {
    label: 'Scan crashed',
    hint: "The scan crashed on the node. The excerpt above is its error; check the node's Python version.",
  },
  scan_lost: {
    label: 'Scan lost',
    hint: 'The scan was lost before it reported, usually because the node or its agent restarted. It is retried on the next scan.',
  },
  no_output: {
    label: 'Scan reported nothing',
    hint: 'The scan finished but reported nothing about this node.',
  },
  database_unreachable: {
    label: 'Database unreachable',
    hint: 'The scan could not connect to the database. Check that mongod is running and its port is reachable from the node.',
  },
  database_auth_failed: {
    label: 'Database authentication failed',
    hint: "The database rejected the scan's credentials. Check the credentials file the scan uses on the node.",
  },
  database_error: {
    label: 'Database error',
    hint: 'The database returned an error to the scan.',
  },
  unknown: {
    label: 'Scan failed',
    hint: null,
  },
};

/**
 * {@link SCAN_ERROR_KIND} as a service row reads it.
 *
 * A service fails for every reason its node can, since it is scanned by the node's
 * job, plus `no_output`, which for a service means the node answered without it. A
 * hint that says "this node" on a service row sends the reader to the wrong place, so
 * every kind is worded for the service, and every one carries a hint: on Fleet the
 * Nodes page, where the node's own failure is described, is advice worth giving.
 */
export const SERVICE_SCAN_ERROR_KIND: Record<
  OmScanErrorCode,
  { label: string; hint: string }
> = {
  dispatch_rejected: {
    label: 'Scan not queued',
    hint: "The scan of this service's node could not be queued. This is usually temporary load on PMM Extensions; it is retried on the next scan.",
  },
  not_started: {
    label: 'Scan never started',
    hint: "The scan of this service's node was queued but never started. Check that PMM Extensions' workers are running.",
  },
  timed_out: {
    label: 'Scan timed out',
    hint: "The scan of this service's node did not finish in time. Check that the node is up and not overloaded.",
  },
  blocked: {
    label: 'Scan could not be stopped',
    hint: "A scan of this service's node that was given up on could not be stopped and may still be running on the node. It does not hold up later scans. The Nodes page shows the node's own state.",
  },
  environment_setup_failed: {
    label: 'Environment setup failed',
    hint: "This service's node could not prepare the scan's Python environment. Install python3 and python3-venv on it, and allow it to reach PyPI or configure a pip mirror or proxy.",
  },
  scan_crashed: {
    label: 'Scan crashed',
    hint: "The scan crashed on this service's node before it reported the service. Check the node's Python version.",
  },
  scan_lost: {
    label: 'Scan lost',
    hint: "The scan was lost before it reported, usually because this service's node or its agent restarted. It is retried on the next scan.",
  },
  no_output: {
    label: 'Not found by the scan',
    hint: "The node answered, but the scan reported nothing for this service. Check that this service's mongod or mongos is running on the node and listens on the port PMM has registered for it.",
  },
  database_unreachable: {
    label: 'Database unreachable',
    hint: 'The scan could not connect to this service. Check that its mongod or mongos is running and its port is reachable from its node.',
  },
  database_auth_failed: {
    label: 'Database authentication failed',
    hint: "This service rejected the scan's credentials. Check the credentials file the scan uses on this service's node.",
  },
  database_error: {
    label: 'Database error',
    hint: "This service returned an error to the scan. Check the service's log for the cause.",
  },
  unknown: {
    label: 'Scan failed',
    hint: 'Operations could not tell what kind of failure this is. If the Nodes page shows the node failing too, start there.',
  },
};

export const UNAVAILABLE_PHRASE: Record<OmUnavailableReason, string> = {
  service_not_observed:
    'Not observed — the service has no automation agent, or it did not answer this run',
  metric_not_collected: 'Not collected — no collector produces this metric yet',
  no_version_catalog:
    'No version catalog yet — PMM has no PSMDB release data to compare against',
  not_applicable:
    'Not applicable — a standalone or a router has no replica-set oplog, and a single-member set has no peer to lag behind',
  not_managed:
    'Not managed — Operations reads backup state only for the clusters it manages',
  // The two the fleet view adds. Both mean "no scan has an answer", and they are kept
  // apart because they need different things done about them: one is a service
  // Operations has never been asked about, the other is a node a scan cannot reach.
  not_in_inventory:
    'Not scanned yet — Operations has no row for this service, so no scan has ever been sent for it. The next scan will create one.',
  probe_never_succeeded:
    'Never collected — Operations has a row for this service but no scan has ever succeeded against it. Its node may have no automation agent, or every attempt may have failed.',
  // Distinct from not_in_inventory on purpose. That one is a statement about the
  // fleet; this one is an admission that the fleet could not be read, and the two
  // must not look the same -- reporting "not scanned yet" for every row because one
  // request failed is a confident wrong answer.
  inventory_unavailable:
    'Scan results unavailable — Operations could not read them, so nothing is known about this service either way. The monitoring columns are unaffected.',
  // The third of the same family, and it exists for the same reason the second does.
  // The fleet document answers in a tenth of a second while the scan results are a
  // second request that may still be in flight; reporting "not scanned yet" during
  // that window states a fact about them before they have answered.
  inventory_pending:
    'Loading scan results — Operations has not answered yet, so whether it has a row for this service is not known. The monitoring columns come from PMM and are already current.',
  // A managed cluster whose backup summary is not in hand yet, kept apart for the same
  // reason as the inventory pair: a failed read must not read as "not managed".
  backup_unavailable:
    'Backup state unavailable — Operations could not read the backup summary for this managed cluster, so its posture is unknown.',
  backup_pending:
    'Loading backup state — Operations has not answered with this managed cluster’s backup summary yet.',
};

/** Fallback for a reason code the frontend has not been taught. */
export const UNAVAILABLE_FALLBACK = 'Not available';

export const RUN_STATUS_LABEL: Record<OmTopologyRunStatus, string> = {
  RUN_STATUS_UNSPECIFIED: 'Unknown',
  RUN_STATUS_RUNNING: 'Running',
  RUN_STATUS_SUCCESS: 'Success',
  RUN_STATUS_PARTIAL: 'Partial',
  RUN_STATUS_FAILED: 'Failed',
  RUN_STATUS_SKIPPED: 'Skipped',
};

export const RUN_STATUS_COLOR: Record<OmTopologyRunStatus, ChipProps['color']> =
  {
    // A status this build has not been taught. Rendered rather than hidden: an unknown
    // value is a real answer from a newer server, not a missing one.
    RUN_STATUS_UNSPECIFIED: 'default',
    RUN_STATUS_RUNNING: 'info',
    RUN_STATUS_SUCCESS: 'success',
    RUN_STATUS_PARTIAL: 'warning',
    RUN_STATUS_FAILED: 'error',
    // Neither good nor bad: nothing happened, on purpose. Colouring it as a failure
    // would put a red row in the history every time the schedule met a manual refresh.
    RUN_STATUS_SKIPPED: 'default',
  };

/**
 * Human labels for OM's configuration fields.
 *
 * The raw keys are what the app calls them and what the API takes; these are what a
 * reader should see. Anything not named here falls back to its key, so a setting added
 * in PMM Extensions still renders rather than disappearing from the form.
 */
export const SETTING_LABEL: Record<string, string> = {
  AUTO_SCAN: 'Automatic node scans',
  SCHEDULE__every: 'Scan every',
  SCHEDULE__period: 'Period',
  PROBE_DATABASE: 'Connect to MongoDB',
  REPO_URL: 'Repository check URL',
  REPO_TIMEOUT: 'Repository timeout',
  CONNECT_TIMEOUT: 'MongoDB connect timeout',
  TASK_TIMEOUT: 'Scan job timeout',
  POLL_INTERVAL: 'Job poll interval',
  MAX_CONCURRENT_PROBES: 'Concurrent scans',
  RUN_RETENTION: 'Scans kept',
  STALE_RUN_AFTER: 'Consider a scan stuck after',
};

/**
 * The unit a number is in, spelled out in the field's label.
 *
 * `STALE_RUN_AFTER` is the one that most needs it: it is a `timedelta` that arrives
 * over the wire as whole seconds, so "1800" beside a field called "wedged after" is
 * ambiguous in a way that matters.
 */
export const SETTING_UNIT: Record<string, string> = {
  REPO_TIMEOUT: 'seconds',
  CONNECT_TIMEOUT: 'seconds',
  TASK_TIMEOUT: 'seconds',
  POLL_INTERVAL: 'seconds',
  STALE_RUN_AFTER: 'seconds',
  MAX_CONCURRENT_PROBES: 'jobs at once',
  RUN_RETENTION: 'rows',
};

/** What each field costs or protects, for the reader deciding whether to touch it. */
export const SETTING_HELP: Record<string, string> = {
  AUTO_SCAN:
    'Scan every node on a schedule, and when PMM starts or Operations is turned on. Off stops all of these - you can still scan from the Nodes page, and nothing already collected is removed.',
  SCHEDULE__every:
    'How often every node is scanned. Each scan sends a job to every node.',
  PROBE_DATABASE:
    "On also asks each mongod for its replica-set state and running version. It logs in with the URI in .mongodb_uri in the home directory of the user pmm-agent runs as (/root by default); without that file it connects unauthenticated, so a mongod that requires authentication doesn't report its replica-set state. Off collects process and OS facts only, which needs no credentials - and still yields the installed version.",
  REPO_URL:
    'The file each node fetches to prove it can install packages. Point it at a mirror on an air-gapped network, or every node reports as failing.',
  REPO_TIMEOUT:
    'Short on purpose: a repository slower than this is not usable by a package manager either.',
  CONNECT_TIMEOUT: 'Per-target connect and server-selection timeout.',
  TASK_TIMEOUT: 'How long to wait for one scan job before giving up on it.',
  POLL_INTERVAL: 'How often a running job is checked for completion.',
  MAX_CONCURRENT_PROBES:
    'Ceiling on scan jobs at once. Each scan runs as a job on its node, so this caps the load on PMM and on the nodes.',
  RUN_RETENTION: 'How many scan rows to keep before the oldest are removed.',
  STALE_RUN_AFTER:
    'How long a scan may stay running before its worker is presumed gone. Must exceed the slowest legitimate scan.',
};

/** One bootstrap step's status, as a short label. */
export const BOOTSTRAP_STEP_LABEL: Record<OmBootstrapStepStatus, string> = {
  pending: 'Pending',
  running: 'Running',
  succeeded: 'Succeeded',
  failed: 'Failed',
  skipped: 'Skipped',
};

/**
 * What an install step does, keyed by the step's name on the wire.
 *
 * PMM Extensions owns the list (om_bootstrap's packages strategy plans the forward,
 * run-level, finalize and rollback steps), plus `confirm_monitoring`, which pmm-managed
 * synthesizes itself. A step this map does not know - one PMM Extensions added
 * since - shows its raw key through {@link bootstrapStepLabel} rather than nothing.
 *
 * Phrased as what is happening, so one label reads both as a matrix row and in
 * the running summary ("Step 3 of 11: Installing packages on 3 nodes").
 */
export const BOOTSTRAP_STEP_NAME_LABEL: Record<string, string> = {
  pre_check: 'Checking the node',
  configure_repository: 'Configuring the Percona repository',
  install_package: 'Installing packages',
  distribute_keyfile: 'Distributing the keyFile',
  configure_mongod: 'Configuring mongod',
  start_service: 'Starting mongod',
  verify: 'Verifying mongod',
  rs_initiate: 'Initiating the replica set',
  create_admin_user: 'Creating the administrator user',
  create_pmm_monitoring_user: 'Creating the PMM monitoring user',
  enable_auth: 'Enabling authentication',
  confirm_monitoring: 'Confirming PMM monitoring',
  stop_service: 'Stopping mongod',
  remove_config: 'Removing the configuration',
  remove_keyfile: 'Removing the keyFile',
  purge_package: 'Removing packages',
  remove_data: 'Removing data directories',
};

/**
 * What each uninstall step does on a member, keyed by the step's name on the wire, in the
 * order pmm-managed runs them. An uninstall step is an operation step
 * (`GET /v1/om/operations/{id}`), not a bootstrap step, so it has its own names.
 */
export const UNINSTALL_STEP_LABEL: Record<string, string> = {
  uninstall_stop: 'Stopping mongod',
  uninstall_remove: 'Removing packages, files, logs and data',
  uninstall_forget: 'Forgetting the service in the inventory',
};

/** What each backup-agent operation's step does, keyed by the step's name on the wire. */
export const PBM_STEP_LABEL: Record<string, string> = {
  create_pbm_user: 'Creating the om_pbm user',
  pbm_install: 'Installing and starting pbm-agent',
  pbm_verify: 'Checking every agent reports',
  pbm_fs_check: 'Checking that members share the storage directory',
  pbm_uninstall: 'Stopping and removing pbm-agent',
  pbm_records_check: 'Checking that PBM is idle',
  pbm_records_clean: "Removing keys from PBM's records",
  drop_pbm_user: 'Dropping the om_pbm user',
  pbm_config_apply: 'Applying the configuration',
  refresh_backup_state: 'Refreshing the backup state',
  backup_preflight: 'Checking that PBM is ready',
  backup_start: 'Starting the backup',
  backup_observe: 'Waiting for PBM to finish the backup',
  backup_manifest: 'Recording what the backup holds',
  backup_delete_check: 'Checking the backup in PBM',
  backup_delete: 'Deleting the backup',
  backup_delete_verify: 'Checking that the backup is gone',
  restore_inventory: 'Reading the cluster',
  restore_write_block: 'Checking whether PMM can block writes',
  restore_preflight: 'Reading the backup in PBM',
  restore_compare: 'Comparing the backup with the cluster',
  restore_ready: 'Checking that nothing has changed',
  restore_guard_on: 'Switching the write block on',
  restore_start: 'Starting the restore',
  restore_observe: 'Waiting for PBM to finish the restore',
  restore_users: "Bringing back PMM's users",
  restore_verify: 'Comparing the cluster with the backup',
  restore_guard_off: 'Allowing writes again',
  allow_writes: 'Allowing writes',
};

/** An uninstall step's position in {@link UNINSTALL_STEP_LABEL}; a step it does not know sorts last. */
export function uninstallStepOrder(step: string): number {
  const index = Object.keys(UNINSTALL_STEP_LABEL).indexOf(step);
  return index === -1 ? Number.MAX_SAFE_INTEGER : index;
}

/** A step's human label, or its raw key when {@link BOOTSTRAP_STEP_NAME_LABEL} has none. */
export function bootstrapStepLabel(name: string): string {
  // Not Object.hasOwn: the PMM app compiles this plugin against lib ES2020.
  return Object.prototype.hasOwnProperty.call(BOOTSTRAP_STEP_NAME_LABEL, name)
    ? BOOTSTRAP_STEP_NAME_LABEL[name]
    : name;
}

/** Same palette convention as {@link RUN_STATUS_COLOR}. */
export const BOOTSTRAP_STEP_COLOR: Record<
  OmBootstrapStepStatus,
  ChipProps['color']
> = {
  pending: 'default',
  running: 'info',
  succeeded: 'success',
  failed: 'error',
  skipped: 'default',
};

/** A bootstrap run's overall status, as a short label. */
export const BOOTSTRAP_RUN_LABEL: Record<OmBootstrapRunStatus, string> = {
  running: 'Running',
  succeeded: 'Succeeded',
  failed: 'Failed',
  rolled_back: 'Rolled back',
};

/** Same palette convention as {@link RUN_STATUS_COLOR}. */
export const BOOTSTRAP_RUN_COLOR: Record<
  OmBootstrapRunStatus,
  ChipProps['color']
> = {
  running: 'info',
  succeeded: 'success',
  failed: 'error',
  rolled_back: 'warning',
};

/** An operation's lifecycle status, as a short label: what the Uninstalls tab's chip says. */
export const OPERATION_STATUS_LABEL: Record<OmOperationStatus, string> = {
  checking: 'Checking',
  verify_pending: 'Awaiting command',
  awaiting_confirmation: 'Awaiting confirmation',
  queued: 'Queued',
  running: 'Running',
  cancelling: 'Cancelling',
  succeeded: 'Succeeded',
  failed: 'Failed',
  cancelled: 'Cancelled',
  rolled_back: 'Rolled back',
  abandoned: 'Abandoned',
  external: 'External',
};

/** Same palette convention as {@link BOOTSTRAP_RUN_COLOR}. */
export const OPERATION_STATUS_COLOR: Record<
  OmOperationStatus,
  ChipProps['color']
> = {
  checking: 'info',
  verify_pending: 'info',
  awaiting_confirmation: 'default',
  queued: 'info',
  running: 'info',
  cancelling: 'warning',
  succeeded: 'success',
  failed: 'error',
  cancelled: 'default',
  rolled_back: 'warning',
  abandoned: 'warning',
  external: 'default',
};

/**
 * Which Settings tab a field belongs on.
 *
 * Grouped by who the field is for, not by what it configures. **General** is the two
 * switches a DBA reasons about. **Scanning** is the handful that change what they
 * then see -- a wrong repository URL makes every node report as failing, with nothing
 * on the Nodes page pointing back here. Everything else is the job runner's own
 * plumbing: real settings, but ones a DBA has no basis for choosing, so they sit
 * behind a tab that says so rather than beside the two that matter.
 *
 * Anything a future release adds lands in Advanced by default, which is the safe end
 * to be wrong at: an unknown setting shown late is a worse outcome than one shown
 * beside a warning.
 */
export const SETTING_GROUP: Record<string, 'general' | 'scanning'> = {
  AUTO_SCAN: 'general',
  SCHEDULE__every: 'general',
  SCHEDULE__period: 'general',
  PROBE_DATABASE: 'general',
  REPO_URL: 'scanning',
  REPO_TIMEOUT: 'scanning',
  CONNECT_TIMEOUT: 'scanning',
};

/** Why a fleet tab is empty before pmm-managed's first collection. */
export const FLEET_NOT_COLLECTED =
  "Operations has not read PMM's MongoDB services yet. It does within a minute, or press Refresh to do it now.";

/**
 * Where a reader goes to fix a node with no automation agent.
 *
 * The product documentation rather than a deep link into settings: both halves
 * of the fix (the feature flag and the public address) are server-side and need
 * a restart, and the client-side requirements are listed there too.
 */
export const NOMAD_DOC_URL =
  'https://docs.percona.com/percona-monitoring-and-management/3/reference/nomad.html';

/** The Operations for MongoDB guide, for a fleet tab with nothing on it yet. */
export const OPERATIONS_DOC_URL =
  'https://docs.percona.com/percona-monitoring-and-management/3/use/mongodb-operations.html';

/**
 * The pmm-agent version that first carries an automation agent.
 *
 * Mirrors `NomadAgentSupportVersion` in `version/features.go`; below it the server
 * creates no agent at all, silently.
 */
export const PMM_AGENT_AUTOMATION_MIN_VERSION = '3.2.0';

/** The PSMDB version the install form selects when every selected node supports it. */
export const DEFAULT_MONGODB_VERSION = '7.0';

/**
 * The replica set names an install accepts. Must match `replica_set_name` in
 * `api/om/v1/om.proto` and PMM Extensions' own rule, which writes the name unescaped
 * into mongod.conf and the connection URI.
 */
export const REPLICA_SET_NAME_PATTERN = /^[A-Za-z0-9_-]{1,64}$/;

export const DEFAULT_ADMIN_USERNAME = 'admin';

export const MONITORING_USERNAME = 'pmm';

/** Must match `admin_username` in `api/om/v1/om.proto`. */
export const ADMIN_USERNAME_PATTERN = /^[A-Za-z0-9._@-]{1,64}$/;

/** Must match `admin_password`'s bounds in `api/om/v1/om.proto`. */
export const ADMIN_PASSWORD_MIN_LENGTH = 8;
export const ADMIN_PASSWORD_MAX_LENGTH = 128;

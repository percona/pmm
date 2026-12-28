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

import type { ChipProps } from '@mui/material';
import { latestStep } from './components/OperationStepMatrix';
import {
  BACKUP_ALLOWED_KEY,
  effectiveBackupEnabled,
  findSetting,
  storageValue,
  BACKUP_STORAGE_KEY,
} from './backupSettings';
import {
  PBM_REASON_CONFIG_UNKNOWN,
  PBM_REASON_KEY_CHANGE_UNFINISHED,
  ownValue,
  pbmConfigureAbandonOnly,
} from './constants';
import type {
  OmBackup,
  OmBackupStatus,
  OmOperation,
  OmOperationStep,
  OmPbmAgent,
  OmPbmSummary,
  OmRestore,
  OmSetting,
} from './types';

export const PBM_INSTALL = 'pbm.install';
export const PBM_UNINSTALL = 'pbm.uninstall';
export const PBM_CONFIGURE = 'pbm.configure';
export const BACKUP_RUN = 'backup.run';
export const BACKUP_DELETE = 'backup.delete';
export const RESTORE_CHECK = 'restore.check';
export const RESTORE_RUN = 'restore.run';
export const ALLOW_WRITES = 'cluster.allow_writes';
export const MARK_REPAIRED = 'cluster.mark_repaired';

/** The kinds of which one at a time works on a cluster; a failed one stays open until it is resumed, abandoned or, for a restore, replaced. */
export const PBM_KINDS = [
  PBM_INSTALL,
  PBM_UNINSTALL,
  PBM_CONFIGURE,
  BACKUP_RUN,
  BACKUP_DELETE,
  RESTORE_CHECK,
  RESTORE_RUN,
  ALLOW_WRITES,
];

export const BACKUP_OWNER_OPERATIONS = 'operations';

const ARBITER_ROLE = 'A';

/** The agents that take part in a backup: an arbiter's never does, and PBM always lists it as not ok. */
export const backupAgents = (summary: OmPbmSummary | undefined): OmPbmAgent[] =>
  (summary?.agents ?? []).filter((agent) => agent.role !== ARBITER_ROLE);

/** Statuses after which a backup-agent operation no longer answers its cluster's next trigger. */
const CLOSED_STATUSES: readonly OmOperation['status'][] = [
  'succeeded',
  'cancelled',
  'rolled_back',
  'abandoned',
  'external',
];

/** The backup-agent operation open on a cluster: the one at work before a failed restore it may repair, else the newest. */
export const openPbmOperation = (
  operations: OmOperation[] | undefined,
  clusterId: string
): OmOperation | undefined => {
  const open = operations?.filter(
    (op) =>
      op.cluster_id === clusterId &&
      PBM_KINDS.includes(op.kind) &&
      !CLOSED_STATUSES.includes(op.status)
  );
  return open?.find((op) => op.status !== 'failed') ?? open?.[0];
};

/** The restore open on a cluster, also a failed one behind a check or a lift that is at work. */
export const openRestoreOf = (
  operations: OmOperation[] | undefined,
  clusterId: string
): OmOperation | undefined =>
  openPbmOperation(
    operations?.filter((op) => op.kind === RESTORE_RUN),
    clusterId
  );

/** The newest restore that began on a cluster, open or ended; the list has the newest first. */
export const lastRestoreOf = (
  operations: OmOperation[],
  clusterId: string
): OmOperation | undefined =>
  operations.find(
    (op) =>
      op.cluster_id === clusterId && op.kind === RESTORE_RUN && !!op.started_at
  );

export const BACKUP_STATUS_LABEL: Record<OmBackupStatus, string> = {
  BACKUP_STATUS_UNSPECIFIED: 'Unknown',
  BACKUP_STATUS_RUNNING: 'Running',
  BACKUP_STATUS_DONE: 'Done',
  BACKUP_STATUS_FAILED: 'Failed',
  BACKUP_STATUS_CANCELLED: 'Cancelled',
  BACKUP_STATUS_MISSING: "Not in PBM's current storage",
};

export const BACKUP_STATUS_COLOR: Record<OmBackupStatus, ChipProps['color']> = {
  BACKUP_STATUS_UNSPECIFIED: 'default',
  BACKUP_STATUS_RUNNING: 'info',
  BACKUP_STATUS_DONE: 'success',
  BACKUP_STATUS_FAILED: 'error',
  BACKUP_STATUS_CANCELLED: 'default',
  BACKUP_STATUS_MISSING: 'warning',
};

/** What to know before using a backup; info for what does not put its restore at risk. */
export interface BackupWarning {
  code: string;
  severity: 'info' | 'warning';
  text: string;
}

const BACKUP_WARNING: Partial<Record<string, Omit<BackupWarning, 'code'>>> = {
  stalled: {
    severity: 'warning',
    text: 'PBM reports that this backup stopped making progress; PBM may still be running it',
  },
  namespaces_missing: {
    severity: 'warning',
    text: 'This backup lacks collections that existed when it ended; a restore will not bring them back',
  },
  ddl_during_backup: {
    severity: 'warning',
    text: 'Collections or indexes were changed while this backup ran; it may not restore',
  },
  ddl_unknown: {
    severity: 'warning',
    text: 'PMM could not check whether collections or indexes were changed while this backup ran',
  },
  selective: {
    severity: 'warning',
    text: 'This backup holds some namespaces only',
  },
  incompatible: {
    severity: 'warning',
    text: 'PBM cannot restore this backup to the cluster as it is now, for example after a version change',
  },
  namespaces_at_risk: {
    severity: 'warning',
    text: 'This backup may lack data of collections that were renamed while it ran. Take a new backup',
  },
  restore_may_stop: {
    severity: 'warning',
    text: 'A restore of this backup can fail after the current data is deleted. Choose another backup',
  },
  cluster_partly_restored: {
    severity: 'warning',
    text: 'This backup was taken while the cluster was, or may have been, only partly restored. Do not rely on it',
  },
  pbm_error: {
    severity: 'warning',
    text: 'PBM shows this backup with an error, for example because files of it are missing, so PMM does not restore it. Take a new backup',
  },
  delete_sent: {
    severity: 'warning',
    text: 'A delete of this backup did not finish, and PMM does not know whether all of its files are still there, so PMM does not restore it. Delete it again',
  },
  start_adopted: {
    severity: 'info',
    text: "PBM did not confirm this backup's start; PMM found it in PBM's list",
  },
  namespaces_from_live_read: {
    severity: 'info',
    text: 'The namespace list was read from the cluster, not from the backup',
  },
  manifest_truncated: {
    severity: 'info',
    text: 'The index list is incomplete; the cluster has more collections than PMM records',
  },
  namespaces_truncated: {
    severity: 'info',
    text: 'The namespace list is incomplete; the cluster has more collections than PMM records',
  },
};

/** Whether PBM lost sight of a backup it calls failed, which may still be running. */
export const isBackupStalled = (backup: OmBackup): boolean =>
  backup.status === 'BACKUP_STATUS_FAILED' &&
  !!backup.warnings?.includes('stalled');

/** Whether a finished backup lacks collections that existed when it ended. */
export const isBackupIncomplete = (backup: OmBackup): boolean =>
  backup.status === 'BACKUP_STATUS_DONE' &&
  !!backup.warnings?.includes('namespaces_missing');

/** What the clean-up of a rule's old backups left to say about one. */
const cleanupWarnings = (backup: OmBackup): BackupWarning[] => [
  ...(backup.cleanup_unconfirmed
    ? [
        {
          code: 'cleanup_unconfirmed',
          severity: 'info' as const,
          text: 'Its rule does not keep this backup, or will not after the next good one. PMM deletes it only after an admin allows that in the backup schedule',
        },
      ]
    : []),
  ...(backup.cleanup_unjudged
    ? [
        {
          code: 'cleanup_unjudged',
          severity: 'info' as const,
          text: 'PMM cannot tell whether this backup is good, so it does not delete it for its rule. If you do not need it, delete it yourself',
        },
      ]
    : []),
  ...(backup.cleanup_tries
    ? [
        {
          code: 'cleanup_failed',
          severity: 'warning' as const,
          text: `Its rule does not keep this backup any more, but PMM could not delete it${
            backup.cleanup_error ? `: ${backup.cleanup_error}` : ''
          }`,
        },
      ]
    : []),
];

/** A backup's warnings as text; a code this UI does not know is named as it is. */
export const backupWarnings = (backup: OmBackup): BackupWarning[] => [
  ...(backup.warnings ?? []).map((code) => ({
    code,
    ...(ownValue(BACKUP_WARNING, code) ?? {
      severity: 'warning' as const,
      text: `PMM recorded a warning about this backup: ${code}`,
    }),
  })),
  ...cleanupWarnings(backup),
];

/** Whether PMM can name collections that make this backup doubtful. */
export const hasCollectionsAtRisk = (backup: OmBackup): boolean =>
  !!backup.warnings?.some((code) =>
    ['namespaces_at_risk', 'restore_may_stop'].includes(code)
  );

export const isFoundBackup = (backup: OmBackup): boolean =>
  backup.origin === 'BACKUP_ORIGIN_FOUND';

/** Who took a backup, with the rule of the backup policy that keeps it. */
export function takenByText(backup: OmBackup): string {
  if (isFoundBackup(backup)) {
    return 'Found in storage';
  }
  const taken =
    backup.origin === 'BACKUP_ORIGIN_SCHEDULED' ? 'PMM, on schedule' : 'PMM';
  return backup.rule_id
    ? `${taken} (rule ${backup.rule_name || 'removed'})`
    : taken;
}

/** Where a cluster's backups go, in an admin's words, or empty where the settings do not tell. */
export function storageText(settings: OmSetting[] | undefined): string {
  const storage = storageValue(findSetting(settings, BACKUP_STORAGE_KEY));
  switch (storage?.type) {
    case 's3':
      return `S3 bucket ${storage.s3?.bucket ?? ''}`;
    case 's3_compatible':
      return `S3-compatible bucket ${storage.s3?.bucket ?? ''} at ${storage.s3?.endpoint ?? ''}`;
    case 'filesystem':
      return `Directory ${storage.filesystem?.path ?? ''}`;
    default:
      return '';
  }
}

/** What a failed backup-agent operation leaves to do: resume or abandon it, only abandon it, or dismiss one PBM has ended. */
export type WayOut = 'resume' | 'abandon' | 'dismiss';

const INSTALL_WAY_OUT: Partial<Record<string, WayOut>> = {
  pbm_version_too_old: 'abandon',
};

/** Work that an operation without a sign of life holds up; the settings can be applied again only once it is abandoned. */
const STALLED_WAY_OUT: Partial<Record<string, WayOut>> = {
  pbm_resync_stalled: 'abandon',
  pbm_delete_stalled: 'abandon',
  pbm_restore_stalled: 'abandon',
  pbm_operation_stalled: 'abandon',
};

const RUN_WAY_OUT: Partial<Record<string, WayOut>> = {
  ...STALLED_WAY_OUT,
  backup_failed: 'dismiss',
  backup_cancelled: 'dismiss',
  start_ambiguous: 'abandon',
  namespaces_missing: 'abandon',
};

const DELETE_WAY_OUT: Partial<Record<string, WayOut>> = {
  ...STALLED_WAY_OUT,
  backup_type_changed: 'abandon',
  backup_record_changed: 'abandon',
  newer_backup_gone: 'abandon',
  backup_kept: 'abandon',
};

export const wayOutOf = (op: OmOperation): WayOut => {
  const reason = op.failure_reason ?? '';
  switch (op.kind) {
    case PBM_INSTALL:
      return ownValue(INSTALL_WAY_OUT, reason) ?? 'resume';
    case BACKUP_RUN:
      return ownValue(RUN_WAY_OUT, reason) ?? 'resume';
    case BACKUP_DELETE:
      return ownValue(DELETE_WAY_OUT, reason) ?? 'resume';
    default:
      return pbmConfigureAbandonOnly(reason) ? 'abandon' : 'resume';
  }
};

/** Reasons a start fails with when PBM started nothing for it. */
const NOT_STARTED = [
  'pbm_busy',
  'backup_refused',
  'not_configured',
  'storage_path_shared',
];

/** Whether any attempt of a step was sent; a resume plans a new attempt beside the ones that were. */
const wasSent = (steps: OmOperationStep[], name: string): boolean =>
  steps.some((step) => step.step === name && step.status !== 'planned');

/** Whether any attempt of a step was sent and did not fail, so PBM may have taken what it asked. */
const mayHaveReached = (steps: OmOperationStep[], name: string): boolean =>
  steps.some(
    (step) => step.step === name && !['planned', 'failed'].includes(step.status)
  );

const hasSucceeded = (steps: OmOperationStep[], name: string): boolean =>
  latestStep(steps, name, null)?.status === 'succeeded';

/** Whether PBM may still work on what a failed backup or delete asked of it. */
const mayStillRun = (op: OmOperation, steps: OmOperationStep[]): boolean => {
  if (op.kind === BACKUP_DELETE) {
    // The server fails the delete step only when PBM deleted nothing for it.
    return (
      mayHaveReached(steps, 'backup_delete') &&
      !hasSucceeded(steps, 'backup_delete_verify')
    );
  }
  if (wayOutOf(op) === 'dismiss') {
    return false;
  }
  if (wasSent(steps, 'backup_observe')) {
    return !hasSucceeded(steps, 'backup_observe');
  }
  return (
    mayHaveReached(steps, 'backup_start') ||
    (latestStep(steps, 'backup_start', null)?.status === 'failed' &&
      !NOT_STARTED.includes(op.failure_reason ?? ''))
  );
};

/** How a failed backup or delete reads: what is known of it, and what giving it up leaves behind. */
export interface BackupFailure {
  severity: 'error' | 'warning';
  text: string;
  /** Said before an abandon while PBM may go on, else empty. */
  abandonWarning: string;
}

export function backupFailure(
  op: OmOperation,
  steps: OmOperationStep[]
): BackupFailure {
  const running = mayStillRun(op, steps);
  if (op.kind === BACKUP_DELETE) {
    return {
      severity: 'error',
      text: 'PMM did not finish deleting the backup.',
      abandonWarning: running
        ? 'PBM may still be deleting this backup; PMM stops following it.'
        : '',
    };
  }
  if (running) {
    return {
      severity: 'warning',
      text: wasSent(steps, 'backup_observe')
        ? 'PMM stopped watching the backup before it ended.'
        : 'PMM could not confirm that the backup started.',
      abandonWarning:
        'PBM may still be running this backup; PMM stops watching it.',
    };
  }
  if (wayOutOf(op) === 'dismiss') {
    return {
      severity: 'error',
      text: 'The backup did not finish.',
      abandonWarning: '',
    };
  }
  if (op.failure_reason === 'namespaces_missing') {
    return {
      severity: 'error',
      text: 'The backup finished, but it lacks namespaces the cluster had.',
      abandonWarning: '',
    };
  }
  if (hasSucceeded(steps, 'backup_observe')) {
    return {
      severity: 'warning',
      text: 'The backup finished, but PMM could not check what it holds.',
      abandonWarning: '',
    };
  }
  return {
    severity: 'error',
    text: 'The backup did not start.',
    abandonWarning: '',
  };
}

/** What an open backup-agent operation is doing, and what it is called once it failed. */
const OPEN_WORK: Record<string, { doing: string; failed: string }> = {
  [PBM_INSTALL]: {
    doing: 'PMM is installing PBM on this cluster.',
    failed: 'Installing PBM on this cluster did not finish.',
  },
  [PBM_UNINSTALL]: {
    doing: 'PMM is removing PBM from this cluster.',
    failed: 'Removing PBM from this cluster did not finish.',
  },
  [PBM_CONFIGURE]: {
    doing: 'PMM is configuring PBM on this cluster.',
    failed: 'Configuring PBM on this cluster did not finish.',
  },
  [BACKUP_RUN]: {
    doing: 'PMM is backing up this cluster.',
    failed: 'PMM did not complete its last backup operation on this cluster.',
  },
  [BACKUP_DELETE]: {
    doing: 'PMM is deleting a backup of this cluster.',
    failed: 'PMM did not finish deleting a backup of this cluster.',
  },
  [RESTORE_CHECK]: {
    doing: 'PMM is checking a backup of this cluster before a restore.',
    failed: 'PMM did not finish checking a backup of this cluster.',
  },
  [RESTORE_RUN]: {
    doing: 'PMM is restoring this cluster.',
    failed: 'The last restore did not finish.',
  },
  [ALLOW_WRITES]: {
    doing: 'PMM is allowing writes again.',
    failed: 'PMM could not allow writes again.',
  },
};

/** What an operation that waits for a confirmation is about; the rest have none. */
const AWAITING_WORK: Partial<Record<string, string>> = {
  [PBM_CONFIGURE]:
    "A change to this cluster's backup settings awaits approval.",
  [RESTORE_RUN]: 'A restore of this cluster awaits confirmation.',
  [ALLOW_WRITES]: 'Allowing writes again awaits confirmation.',
};

const WAY_OUT_HINT: Record<WayOut, string> = {
  resume: 'Resume or abandon it before you start another backup operation.',
  abandon: 'Abandon it before you start another backup operation.',
  dismiss: 'Dismiss it before you start another backup operation.',
};

/** An open backup-agent operation in words, with what an admin does about it before the next one. */
export function openWorkText(op: OmOperation): {
  severity: 'info' | 'warning';
  text: string;
  hint: string;
} {
  const work = OPEN_WORK[op.kind];
  if (op.status === 'failed') {
    return {
      severity: 'warning',
      text: work.failed,
      hint:
        op.kind === RESTORE_RUN
          ? 'Resolve it before you start another backup operation.'
          : WAY_OUT_HINT[wayOutOf(op)],
    };
  }
  if (op.status === 'awaiting_confirmation') {
    return {
      severity: 'info',
      text:
        ownValue(AWAITING_WORK, op.kind) ??
        'Removing PBM from this cluster awaits confirmation.',
      hint: 'Approve or cancel the pending change first.',
    };
  }
  return {
    severity: 'info',
    text:
      op.kind === RESTORE_RUN && op.status === 'checking'
        ? 'PMM is preparing a restore of this cluster.'
        : work.doing,
    hint: 'Another backup operation can start once it ends.',
  };
}

/** What the gates below judge; settings or operations not read yet, or unreadable, refuse nothing. */
export interface BackupGateInput {
  summary: OmPbmSummary | undefined;
  settings: OmSetting[] | undefined;
  operations: OmOperation[] | undefined;
  clusterId: string;
}

const openWorkRefusal = ({
  operations,
  clusterId,
}: BackupGateInput): string => {
  const open = openPbmOperation(operations, clusterId);
  if (!open) {
    return '';
  }
  const { text, hint } = openWorkText(open);
  return `${text} ${hint}`;
};

const NOT_INSTALLED = 'PMM has not installed PBM on this cluster.';
const MISSING = "PBM does not list this backup in the cluster's storage.";
const NO_STORAGE = 'PBM on this cluster has no backup storage applied yet.';

/** Why the cluster cannot be backed up now, as the server would refuse it, or empty when it can. */
export function backupRefusal(input: BackupGateInput): string {
  const { summary, settings } = input;
  if (summary && summary.backup_owner !== BACKUP_OWNER_OPERATIONS) {
    return NOT_INSTALLED;
  }
  if (settings) {
    const { reason } = effectiveBackupEnabled(settings);
    if (reason === 'switched_off_globally') {
      return 'Backup is switched off for this PMM.';
    }
    if (reason === 'not_enabled') {
      return 'Backup is not enabled for this cluster. Turn it on in its backup settings.';
    }
  }
  if (summary?.partly_restored_since) {
    return `The cluster ${
      summary.partly_restored_uncertain ? 'may be' : 'is'
    } only partly restored. Restore a backup, or mark it as repaired.`;
  }
  const open = openWorkRefusal(input);
  if (open || !summary) {
    return open;
  }
  const unapplied = settingsRefusal(summary.configure);
  if (unapplied) {
    return unapplied;
  }
  if (summary.state !== 'read' || !summary.read_at || summary.stale) {
    return '';
  }
  if (summary.running?.stalled) {
    return stalledRefusal(summary.running.type);
  }
  if (summary.running) {
    return `PBM on this cluster is running a ${summary.running.type}.`;
  }
  return backupAgents(summary).some((agent) => agent.storage_error)
    ? 'The backup agents on this cluster cannot reach the storage.'
    : '';
}

/** Why an operation that gave no sign of life holds up a backup, and what to do. */
function stalledRefusal(type: string): string {
  const applyAgain =
    'Apply the backup settings again with Configure PBM, even if they are unchanged: PBM then reads the storage anew and shows each backup that lacks files with an error.';
  switch (type) {
    case 'resync':
      return `PBM was reading the storage anew and gave no sign of life since, so its list of backups may lack some. ${applyAgain}`;
    case 'delete':
    case 'deletePitr':
    case 'cleanup':
      return `A delete that PMM cannot match to one of its own gave no sign of life in PBM, so a backup may lack some of its files. ${applyAgain}`;
    default:
      return `PBM names a ${type} that gave no sign of life. Check the cluster and pbm-agent on its members. Once nothing runs any more, apply the backup settings again with Configure PBM, even if they are unchanged.`;
  }
}

/** Whether an operation is a restore that failed, which another restore may repair. */
export const isFailedRestore = (op: OmOperation | undefined): boolean =>
  op?.kind === RESTORE_RUN && op.status === 'failed';

/** Why the cluster's backup settings hold up a backup or a restore, or empty when they are applied. */
function settingsRefusal(configure: OmPbmSummary['configure']): string {
  switch (configure?.state) {
    case undefined:
    case 'applied':
      return '';
    case 'none':
      return NO_STORAGE;
    case 'cannot_apply':
      return `PMM cannot apply this cluster's backup settings to PBM${
        configure.detail ? `: ${configure.detail}` : ''
      }.`;
    default:
      if (configure?.reason === PBM_REASON_KEY_CHANGE_UNFINISHED) {
        return 'A change of the storage key did not finish on every member. Apply the backup settings again first, for which every member has to be connected.';
      }
      return configure?.reason === PBM_REASON_CONFIG_UNKNOWN
        ? 'PMM does not know which backup settings PBM on this cluster has. Apply them again first.'
        : "This cluster's backup settings are not applied to PBM yet. Apply them first.";
  }
}

/** Why a backup cannot be restored now, as the server would refuse it, or empty when it can; backup switched off does not matter. */
export function restoreRefusal(
  backup: OmBackup,
  input: BackupGateInput & {
    /** The cluster's failed restore, once it is read. */
    failedRestore: OmRestore | undefined;
  }
): string {
  if (input.summary && input.summary.backup_owner !== BACKUP_OWNER_OPERATIONS) {
    return NOT_INSTALLED;
  }
  if (backup.status === 'BACKUP_STATUS_MISSING') {
    return MISSING;
  }
  if (backup.status !== 'BACKUP_STATUS_DONE') {
    return 'Only a finished backup can be restored.';
  }
  if (backup.type !== 'logical' || backup.warnings?.includes('selective')) {
    return 'PMM restores full logical backups only.';
  }
  if (backup.warnings?.includes('delete_sent')) {
    return 'A delete of this backup did not finish, so PMM does not know whether all of its files are still there. Choose another backup.';
  }
  if (
    isFailedRestore(openRestoreOf(input.operations, input.clusterId)) &&
    input.failedRestore?.may_be_writing
  ) {
    return 'An earlier restore may still be running. Resume or abandon it first.';
  }
  const open = openPbmOperation(input.operations, input.clusterId);
  // The open check of this backup is taken up again, and the server refuses another backup.
  if (open?.kind === RESTORE_CHECK) {
    return '';
  }
  return (
    (isFailedRestore(open) ? '' : openWorkRefusal(input)) ||
    settingsRefusal(input.summary?.configure)
  );
}

/** Why a backup cannot be deleted now, as the server would refuse it, or empty when it can. */
export function deleteRefusal(
  backup: OmBackup,
  input: BackupGateInput
): string {
  const { summary, settings } = input;
  if (summary && summary.backup_owner !== BACKUP_OWNER_OPERATIONS) {
    return NOT_INSTALLED;
  }
  if (findSetting(settings, BACKUP_ALLOWED_KEY)?.value === false) {
    return 'Backup is switched off for this PMM.';
  }
  const open = openWorkRefusal(input);
  if (open) {
    return open;
  }
  if (backup.status === 'BACKUP_STATUS_RUNNING') {
    return 'This backup is still running.';
  }
  if (summary?.configure?.state === 'none') {
    return NO_STORAGE;
  }
  if (backup.status === 'BACKUP_STATUS_MISSING') {
    return MISSING;
  }
  if (backup.type === 'incremental') {
    return 'PBM deletes an incremental backup together with every backup that builds on it, so PMM does not delete it.';
  }
  return '';
}

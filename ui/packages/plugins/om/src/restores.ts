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

import { ALLOW_WRITES, MARK_REPAIRED, RESTORE_RUN } from './backups';
import { ownValue } from './constants';
import { exactTime } from './format';
import type {
  OmBackup,
  OmBackupRisks,
  OmOperation,
  OmPbmSummary,
  OmRestore,
  OmRestoreComparison,
  OmRestoreFinding,
  OmRestoreReport,
  OmRestoreState,
} from './types';

/** How long the server takes a check as a base for a restore (ms). */
const CHECK_MAX_AGE_MS = 60 * 60 * 1000;

/** Whether a check is too old to start a restore from. */
export const isCheckTooOld = (report: OmRestoreReport, now: number): boolean =>
  now - Date.parse(report.captured_at) > CHECK_MAX_AGE_MS;

/** The findings that name a few of the collections at risk, which the backup's own lists name all. */
const RISK_FINDINGS = [
  'namespaces_at_risk',
  'restore_may_stop',
  'renames_unknown',
  'restore_may_stop_unknown',
];

export const isRiskFinding = ({ code }: OmRestoreFinding): boolean =>
  RISK_FINDINGS.includes(code);

const WRITE_BLOCK_PARTIAL = 'write_block_partial';

/** The findings that PMM cannot block all writes during a restore, or could not find out. */
const WRITE_BLOCK_FINDINGS = [
  'write_block_unavailable',
  WRITE_BLOCK_PARTIAL,
  'write_block_unknown',
];

/** Whether PMM blocks all writes during a restore, as far as its notices tell. */
export const blocksWrites = (restore: OmRestore): boolean =>
  !restore.notices?.some(({ code }) => WRITE_BLOCK_FINDINGS.includes(code));

const CLIENTS_UNREAD = 'clients_unknown';
const CLIENT_FINDINGS = ['clients_connected', CLIENTS_UNREAD];

/** Whether a check read which applications are connected; one that never read the cluster says nothing of it. */
export const clientsRead = (report: OmRestoreReport): boolean =>
  !!report.comparison &&
  !report.findings?.some(({ code }) => code === CLIENTS_UNREAD);

/** What is left of a report's findings once those with a part of their own are gone. */
export const otherWarnings = (report: OmRestoreReport): OmRestoreFinding[] =>
  (report.findings ?? []).filter(
    (finding) =>
      !finding.blocking &&
      !isRiskFinding(finding) &&
      !CLIENT_FINDINGS.includes(finding.code)
  );

/** What the comparison leaves open that makes its list of databases incomplete. */
const DATABASES_CUT = 'cluster_databases_cut';
const BACKUP_UNKNOWN = [
  'backup_contents_unknown',
  'backup_not_read',
  'backup_namespaces_cut',
];

const leavesOpen = (
  comparison: OmRestoreComparison | null | undefined,
  codes: string[]
): boolean =>
  !!comparison?.not_compared?.some(({ code }) => codes.includes(code));

/** What a list of the databases a restore drops cannot tell, in words. */
export const databaseGaps = (
  comparison: OmRestoreComparison | null | undefined
): string[] => [
  ...(leavesOpen(comparison, [DATABASES_CUT])
    ? [
        'This list is not complete: the cluster has more databases than PMM can read.',
      ]
    : []),
  ...(leavesOpen(comparison, BACKUP_UNKNOWN)
    ? [
        'PMM does not know all that the backup holds, so it may lack more of these databases.',
      ]
    : []),
];

/** When a backup brings the data back to, or its name where that is not known. */
export const restorePoint = (
  backup: Pick<OmBackup, 'restore_to' | 'name'> | null | undefined,
  name = ''
): string => exactTime(backup?.restore_to) || backup?.name || name;

export type RestoreActionName =
  | 'resume'
  | 'restore_again'
  | 'allow_writes'
  | 'abandon';

/** One thing an admin can do about a failed restore. */
export interface RestoreAction {
  name: RestoreActionName;
  label: string;
  /** What it does, in words. */
  text: string;
  /** Why it is held back for a moment, else empty. */
  refusal: string;
}

/** What a failed restore did to the cluster, and what an admin can do about it. */
export interface RestoreOutcome {
  data: string;
  /** Whether the cluster must not be used as it is. */
  dataDoubtful: boolean;
  /** Whether the cluster was marked as repaired after the restore, which leaves nothing to do about it. */
  repairedSince: boolean;
  writes: string;
  /** The first two actions, the best one first. */
  actions: RestoreAction[];
  /** The others that the server takes. */
  more: RestoreAction[];
}

/** What PMM's write block does on a cluster of which it is not known whether it enforces authentication. */
export const WRITE_BLOCK_EFFECT =
  'applications cannot write, except those that log in to a cluster that does not enforce authentication.';

const WRITES_UNKNOWN = 'PMM does not know whether applications can write.';

/** Whether applications can write after a restore, in words. */
export function writesText(
  restore: Pick<OmRestore, 'write_block' | 'warnings'>
): string {
  switch (restore.write_block) {
    case 'WRITE_BLOCK_STATE_ON':
      return restore.warnings?.some(({ code }) => code === WRITE_BLOCK_PARTIAL)
        ? "PMM's write block is on: only applications that log in may still write, as this cluster does not enforce authentication."
        : `PMM's write block is on: ${WRITE_BLOCK_EFFECT}`;
    case 'WRITE_BLOCK_STATE_OFF':
      return 'PMM does not block writes on this cluster.';
    default:
      return WRITES_UNKNOWN;
  }
}

/** Whether a cluster is marked as only partly restored; maybe where PMM did not see the restore delete data. */
export type PartlyRestored = boolean | 'maybe';

/** How a cluster is marked, or undefined where that was not read. */
export const partlyRestoredOf = (
  summary: OmPbmSummary | undefined
): PartlyRestored | undefined => {
  if (!summary?.partly_restored_since) {
    return summary && false;
  }
  return summary.partly_restored_uncertain ? 'maybe' : true;
};

const PARTLY_RESTORED = 'Partly restored: do not use this cluster.';

export const partlyRestoredText = (partlyRestored: PartlyRestored): string =>
  partlyRestored === 'maybe'
    ? 'This cluster may be only partly restored: do not use it.'
    : PARTLY_RESTORED;

/** What ends a restore that goes on without PMM, for a person to do. */
export const RESTART_AGENTS =
  'Restart pbm-agent on every member that holds data right away, and before writes are allowed. On a member that is down, do it as soon as it is back. This stops a restore that still runs, so the cluster can be left only partly restored.';

const REPAIRED_SINCE = 'The cluster was marked as repaired afterwards.';

/** Whether somebody marked the cluster of a restore as repaired after it; PMM refuses that while a restore is open. */
export const repairedAfter = (
  restore: OmOperation,
  operations: OmOperation[] | undefined
): boolean =>
  !!operations?.some(
    (op) =>
      op.kind === MARK_REPAIRED &&
      op.cluster_id === restore.cluster_id &&
      Date.parse(op.created_at) > Date.parse(restore.created_at)
  );

/** What became of the data, where PBM did not finish the restore. */
const dataText = (
  restore: OmRestore,
  partlyRestored: PartlyRestored | undefined,
  repairedSince: boolean
): string => {
  if (repairedSince) {
    const left = restore.data_dropped
      ? `This restore deleted data and ${
          restore.may_be_writing
            ? 'PMM does not know whether it finished'
            : 'did not finish'
        }.`
      : 'PMM does not know whether this restore changed the data.';
    return `${left} ${REPAIRED_SINCE}`;
  }
  if (restore.data_dropped) {
    return [
      PARTLY_RESTORED,
      ...(restore.may_be_writing ? ['The restore may still be writing.'] : []),
    ].join(' ');
  }
  if (restore.may_be_writing) {
    return `${
      partlyRestored ? `${partlyRestoredText(partlyRestored)} ` : ''
    }PMM does not know whether the data was changed. The restore may still run.`;
  }
  return partlyRestored
    ? `This restore did not change the data. The cluster ${
        partlyRestored === 'maybe' ? 'may still be only' : 'is still'
      } partly restored from an earlier restore.`
    : 'This restore did not change the data.';
};

/** What became of the data, where PBM finished the restore but the work after it failed. */
const finishedText = (abandoned: boolean, repairedSince: boolean): string => {
  if (repairedSince) {
    return `PBM finished the restore, but PMM did not complete the work after it. ${REPAIRED_SINCE}`;
  }
  return `PBM finished the restore, but PMM could not complete the work after it. The cluster counts as partly restored until ${
    abandoned
      ? 'a restore succeeds or somebody marks it as repaired'
      : 'that work succeeds'
  }.`;
};

const ENDED: OmRestoreState[] = ['RESTORE_STATE_FAILED', 'RESTORE_STATE_LOST'];

const NEVER_STARTED: OmRestoreState[] = [
  'RESTORE_STATE_PLANNED',
  'RESTORE_STATE_NOT_STARTED',
];

/** The states with nothing to resume. */
const NOT_RESUMED: OmRestoreState[] = [...ENDED, ...NEVER_STARTED];

/** The two actions to lead with, by how far the restore got. */
const leadingActions = (
  restore: OmRestore,
  reason: string
): RestoreActionName[] => {
  if (ENDED.includes(restore.state)) {
    return ['restore_again', restore.data_dropped ? 'allow_writes' : 'abandon'];
  }
  if (NEVER_STARTED.includes(restore.state)) {
    return ['restore_again', 'abandon'];
  }
  if (
    restore.state === 'RESTORE_STATE_DONE' &&
    reason === 'restore_check_failed'
  ) {
    return ['restore_again', 'resume'];
  }
  return ['resume', 'abandon'];
};

const ALL_ACTIONS: RestoreActionName[] = [
  'resume',
  'restore_again',
  'allow_writes',
  'abandon',
];

/** Why an action has to wait for other work on the cluster, else empty. */
const waitsFor = (
  name: RestoreActionName,
  operation: OmOperation,
  other: OmOperation | undefined
): string => {
  if (!other) {
    return '';
  }
  if (other.kind === ALLOW_WRITES) {
    if (name === 'abandon') {
      return '';
    }
    if (other.status !== 'awaiting_confirmation') {
      return 'PMM is allowing writes again. Try again in a moment.';
    }
    return name === 'allow_writes'
      ? ''
      : 'Allowing writes again awaits confirmation. Confirm or cancel it first.';
  }
  const failed = other.status === 'failed';
  if (
    (name === 'abandon' && !operation.started_at) ||
    (failed && (name === 'allow_writes' || !operation.started_at))
  ) {
    return '';
  }
  return other.kind === RESTORE_RUN
    ? 'Another restore of this cluster is open.'
    : 'PMM is working on this cluster. Try again in a moment.';
};

/** What a failed restore did and what comes next; what the server would refuse for good is left out. */
export function restoreOutcome(
  operation: OmOperation,
  restore: OmRestore,
  {
    partlyRestored,
    repaired = false,
    other,
  }: {
    /** How the cluster is marked now; unset where that was not read. */
    partlyRestored?: PartlyRestored;
    /** Whether it was marked as repaired after this restore. */
    repaired?: boolean;
    /** Other open work on the cluster, such as a lift of the write block or a newer restore. */
    other?: OmOperation;
  } = {}
): RestoreOutcome {
  const reason = operation.failure_reason ?? '';
  const finished = restore.state === 'RESTORE_STATE_DONE';
  const abandoned = operation.status === 'abandoned';
  const leftPartly = finished || restore.data_dropped;
  const repairedSince =
    abandoned &&
    repaired &&
    !partlyRestored &&
    (leftPartly || restore.may_be_writing);
  const text: Record<
    RestoreActionName,
    Pick<RestoreAction, 'label' | 'text'>
  > = {
    resume: {
      label:
        finished && reason === 'restore_check_failed'
          ? 'Compare again'
          : 'Resume',
      text: 'PMM goes on where it stopped. It does not send the restore a second time.',
    },
    restore_again: {
      label: 'Restore again',
      text: 'Choose this or another backup. A new check and a new confirmation follow.',
    },
    allow_writes: {
      label: 'Allow writes',
      text: `Applications can write again. This does not repair the data.${
        restore.may_be_writing ? ' The restore may still be writing.' : ''
      }`,
    },
    abandon: {
      label: 'Abandon',
      text: `PMM stops working on this restore. It does not repair or undo anything.${
        NEVER_STARTED.includes(restore.state)
          ? ' Do this first if you must apply the backup settings or install PBM, as PMM does neither while this restore is open.'
          : ''
      }`,
    },
  };
  const action = (name: RestoreActionName): RestoreAction => ({
    name,
    ...text[name],
    refusal: waitsFor(name, operation, other),
  });
  const taken: Record<RestoreActionName, boolean> = {
    // The server refuses a resume while other work is open, which ends.
    resume:
      restore.can_resume ||
      (action('resume').refusal !== '' && !NOT_RESUMED.includes(restore.state)),
    restore_again: restore.can_restore_again,
    allow_writes: restore.write_block !== 'WRITE_BLOCK_STATE_OFF',
    abandon: true,
  };
  const leading = leadingActions(restore, reason).filter((name) => taken[name]);
  return {
    data: finished
      ? finishedText(abandoned, repairedSince)
      : dataText(restore, partlyRestored, repairedSince),
    dataDoubtful:
      (!repairedSince && (leftPartly || restore.may_be_writing)) ||
      !!partlyRestored,
    repairedSince,
    writes: writesText(restore),
    actions: leading.map(action),
    more: ALL_ACTIONS.filter(
      (name) => taken[name] && !leading.includes(name)
    ).map(action),
  };
}

/** How a failed restore ended, in a sentence; without the restore only that it failed is known. */
export function failedHead(restore: OmRestore | undefined): string {
  if (!restore) {
    return 'The restore failed.';
  }
  if (restore.state === 'RESTORE_STATE_DONE') {
    return 'The restore itself finished, but the work after it did not.';
  }
  if (NEVER_STARTED.includes(restore.state)) {
    return 'The restore did not start.';
  }
  return restore.may_be_writing
    ? 'PMM does not know whether the restore finished.'
    : 'The restore did not finish.';
}

/** What applications would write into when writes are allowed after a restore, or empty for data as it was. */
export function writesRisk(
  restore: OmRestore,
  partlyRestored: PartlyRestored
): string {
  if (restore.state === 'RESTORE_STATE_DONE') {
    return 'Applications would write into a cluster that counts as partly restored.';
  }
  if (restore.data_dropped || partlyRestored) {
    return `Applications would write into data that ${
      restore.data_dropped || partlyRestored === true ? 'is' : 'may be'
    } only partly restored${
      restore.data_dropped ? '' : ' from an earlier restore'
    }${
      restore.may_be_writing ? ', and the restore may still be writing' : ''
    }.`;
  }
  return restore.may_be_writing
    ? 'The restore may still be writing while applications write.'
    : '';
}

const BLOCK_STAYS: Partial<Record<string, string>> = {
  data_may_have_changed: 'The data may have changed.',
  block_kept:
    'The write block was kept on, by a person or since an earlier restore.',
  earlier_restore_may_run: 'An earlier abandoned restore may still be writing.',
};

/** Why writes stay blocked after an abandon, or empty for a reason this UI does not know. */
export const blockStaysText = (reason: string): string =>
  ownValue(BLOCK_STAYS, reason) ?? '';

/** The databases of a later report that a restore was not told to drop. */
export const newDatabases = (
  restore: OmRestore,
  report: OmRestoreReport | undefined
): string[] => {
  const agreed = new Set(restore.databases?.map(({ name }) => name));
  return (report?.comparison?.databases_dropped ?? [])
    .map(({ name }) => name)
    .filter((name) => !agreed.has(name));
};

const ACCOUNTS_NOT_COMPARED = 'accounts_not_compared';
const FIRST_WARNINGS = ['data_not_confirmed', 'renames_unknown'];

/** What to check after a restore, the most doubtful first; that accounts were not compared is no reason to doubt it. */
export const doneWarnings = (restore: OmRestore): OmRestoreFinding[] => {
  const warnings = (restore.warnings ?? []).filter(
    ({ code }) => code !== ACCOUNTS_NOT_COMPARED
  );
  const first = ({ code }: OmRestoreFinding) => FIRST_WARNINGS.includes(code);
  return [
    ...warnings.filter(first),
    ...warnings.filter((warning) => !first(warning)),
  ];
};

/** Whether a restore of a backup can stop half-way; the findings of its check answer until the risks are read. */
export function stopRisk(
  risks: OmBackupRisks | undefined,
  findings: OmRestoreFinding[] | null | undefined
): 'found' | 'unknown' | 'none' {
  if (risks) {
    if (!risks.restore_may_stop_known) {
      return 'unknown';
    }
    return risks.restore_may_stop?.length ? 'found' : 'none';
  }
  const codes = findings?.map(({ code }) => code) ?? [];
  if (codes.includes('restore_may_stop')) {
    return 'found';
  }
  return codes.includes('restore_may_stop_unknown') ? 'unknown' : 'none';
}

/** How long PMM may look for a restore it sent before the reader is told (ms). */
const SENDING_LONG_MS = 2 * 60 * 1000;

/** What PMM does not know for sure about a running restore, else empty. */
export function unsureText(restore: OmRestore, now: number): string {
  if (restore.waits_for) {
    return `The restore waits for ${restore.waits_for}. It goes on when that member is back.`;
  }
  if (restore.silent) {
    const seen = exactTime(restore.updated_at);
    return `PMM has lost sight of the restore. It may still be running. PMM keeps looking${seen && `; last looked ${seen}`}.`;
  }
  if (restore.unanswered_host) {
    const since = exactTime(restore.unanswered_since);
    return `PMM has had no answer from ${restore.unanswered_host}${since && ` since ${since}`}. ${
      restore.state === 'RESTORE_STATE_PLANNED'
        ? 'Nothing was restored yet. If the step takes too long, PMM gives up without restoring anything.'
        : 'PMM goes on when that member answers.'
    }`;
  }
  return restore.state === 'RESTORE_STATE_SENDING' &&
    restore.sent_at &&
    now - Date.parse(restore.sent_at) > SENDING_LONG_MS
    ? 'PMM does not know yet whether PBM started the restore. It is looking for it and does not send it twice.'
    : '';
}

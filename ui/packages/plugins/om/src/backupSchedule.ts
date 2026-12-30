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
import { formatAbsoluteTime } from '@pmm-extensions/framework';
import { OPERATION_STATUS_COLOR, OPERATION_STATUS_LABEL } from './constants';
import { exactTime } from './format';
import type {
  OmBackupSchedule,
  OmBackupScheduleState,
  OmBackupScheduleSummary,
  OmOperationStatus,
  OmScheduledBackup,
} from './types';

export const NO_POLICY: OmBackupScheduleState =
  'BACKUP_SCHEDULE_STATE_NO_POLICY';

export interface ScheduleChip {
  label: string;
  color: ChipProps['color'];
  title: string;
}

/** Whether a policy takes backups of a cluster, and what stops it. */
export const SCHEDULE_STATE_TEXT: Record<OmBackupScheduleState, string> = {
  BACKUP_SCHEDULE_STATE_UNSPECIFIED:
    'PMM cannot read the backup schedule of this cluster.',
  BACKUP_SCHEDULE_STATE_ACTIVE: 'PMM backs up this cluster on schedule.',
  BACKUP_SCHEDULE_STATE_NO_POLICY:
    'This cluster has no backup policy, so PMM takes no scheduled backups of it.',
  BACKUP_SCHEDULE_STATE_POLICY_OFF:
    'The backup policy is off, so PMM takes no scheduled backups and deletes none.',
  BACKUP_SCHEDULE_STATE_BACKUP_OFF:
    'Backup is off for this cluster or for this PMM, so PMM takes no scheduled backups and deletes none.',
  BACKUP_SCHEDULE_STATE_PAUSED:
    'The scheduled backups of this cluster are paused, and PMM deletes no old ones.',
  BACKUP_SCHEDULE_STATE_NOT_CONFIGURED:
    'The backup settings of this cluster were never applied to PBM, so PMM takes no scheduled backups.',
  BACKUP_SCHEDULE_STATE_HELD:
    'A restore put the scheduled backups of this cluster on hold, and PMM deletes no old ones.',
  BACKUP_SCHEDULE_STATE_NO_RULE_ON:
    'No rule of the policy is on, so PMM takes no scheduled backups and deletes none.',
};

/** Whether PMM takes scheduled backups, where rules that it cannot read are no healthy schedule. */
export const scheduleStateText = (
  state: OmBackupScheduleState,
  unreadableRules = 0
): string => {
  if (state !== 'BACKUP_SCHEDULE_STATE_ACTIVE' || unreadableRules === 0) {
    return SCHEDULE_STATE_TEXT[state];
  }
  return unreadableRules === 1
    ? 'PMM cannot read 1 schedule of the policy, so that rule takes no backups.'
    : `PMM cannot read ${unreadableRules} schedules of the policy, so those rules take no backups.`;
};

/** Why PMM deletes no old backups of a rule at the moment, or empty when it does. */
export function cleanupPauseText(
  schedule: Partial<OmBackupSchedule>,
  ruleId: string
): string {
  const why = schedule.held_since
    ? 'the scheduled backups are on hold'
    : schedule.state === 'BACKUP_SCHEDULE_STATE_PAUSED'
      ? 'the scheduled backups are paused'
      : schedule.state === 'BACKUP_SCHEDULE_STATE_POLICY_OFF'
        ? 'the policy is off'
        : schedule.rules?.some(
              (rule) => rule.rule_id === ruleId && !rule.enabled
            )
          ? 'the rule is off'
          : '';
  return why && `PMM deletes nothing while ${why}.`;
}

const FAILED_STATUSES: readonly string[] = [
  'failed',
  'cancelled',
  'rolled_back',
  'abandoned',
];

/** What became of a due time; for one whose backup began, its operation's status says it. */
export function scheduledBackupChip(
  run: OmScheduledBackup
): Omit<ScheduleChip, 'title'> {
  switch (run.state) {
    case 'SCHEDULED_BACKUP_STATE_WAITING':
      return { label: 'Waiting to start', color: 'info' };
    case 'SCHEDULED_BACKUP_STATE_SKIPPED':
      return { label: 'Skipped', color: 'warning' };
    case 'SCHEDULED_BACKUP_STATE_MISSED':
      return { label: 'Missed', color: 'warning' };
    case 'SCHEDULED_BACKUP_STATE_STARTED': {
      const status = run.operation_status as OmOperationStatus;
      return run.operation_status === 'succeeded'
        ? { label: 'Done', color: 'success' }
        : {
            label: OPERATION_STATUS_LABEL[status] ?? 'Started',
            color: FAILED_STATUSES.includes(status)
              ? 'error'
              : (OPERATION_STATUS_COLOR[status] ?? 'info'),
          };
    }
    default:
      return { label: 'Unknown', color: 'default' };
  }
}

/** Why a due time got no good backup, or empty when there is nothing to say; an admin can open its operation. */
export function scheduledBackupReason(
  run: OmScheduledBackup,
  canOpen: boolean
): string {
  if (run.state === 'SCHEDULED_BACKUP_STATE_STARTED') {
    switch (run.operation_status) {
      case 'failed':
        return `PMM did not finish the backup.${canOpen ? ' Its operation says why.' : ''}`;
      case 'abandoned':
        return 'The operation was abandoned before PMM saw a good backup.';
      case 'cancelled':
        return 'The backup was cancelled before it started.';
      case 'rolled_back':
        return 'The operation was rolled back before PMM saw a good backup.';
      default:
        return '';
    }
  }
  return run.detail
    ? `${run.detail.charAt(0).toUpperCase()}${run.detail.slice(1)}.`
    : '';
}

/** What went wrong with a rule's last scheduled backup; one that ended well is a problem only when its backup is not good. */
export const problemReason = (
  run: OmScheduledBackup,
  canOpen: boolean
): string =>
  run.operation_status === 'succeeded'
    ? 'PBM ended the backup, but it is incomplete or has an error. The list of backups says more.'
    : scheduledBackupReason(run, canOpen);

/** The last scheduled backup that went wrong, as a chip. */
export function problemChip(
  run: OmScheduledBackup,
  canOpen: boolean
): ScheduleChip {
  const what =
    run.state === 'SCHEDULED_BACKUP_STATE_SKIPPED'
      ? 'skipped'
      : run.state === 'SCHEDULED_BACKUP_STATE_MISSED'
        ? 'missed'
        : run.operation_status === 'succeeded'
          ? 'not good'
          : 'failed';
  return {
    label: `Scheduled backup ${what}`,
    color: ['failed', 'not good'].includes(what) ? 'error' : 'warning',
    title: `Rule ${run.rule_name}. ${problemReason(run, canOpen)}`.trim(),
  };
}

export const OVERDUE_CHIP: ScheduleChip = {
  label: 'Backups overdue',
  color: 'error',
  title: 'A rule got no good backup for two due times.',
};

const chip = (
  label: string,
  color: ScheduleChip['color'],
  title: string
): ScheduleChip => ({ label, color, title });

/** The chip of a state in which a cluster gets no scheduled backups; none where a policy backs it up or none applies. */
const stateChips = (state: OmBackupScheduleState): ScheduleChip[] => {
  const title = SCHEDULE_STATE_TEXT[state];
  switch (state) {
    case 'BACKUP_SCHEDULE_STATE_PAUSED':
      return [chip('Backups paused', 'default', title)];
    case 'BACKUP_SCHEDULE_STATE_POLICY_OFF':
    case 'BACKUP_SCHEDULE_STATE_NO_RULE_ON':
    case 'BACKUP_SCHEDULE_STATE_BACKUP_OFF':
    case 'BACKUP_SCHEDULE_STATE_NOT_CONFIGURED':
      return [chip('No scheduled backups', 'warning', title)];
    default:
      return [];
  }
};

/** What needs attention about a cluster's scheduled backups, the most pressing first. */
export function scheduleChips(
  schedule: OmBackupScheduleSummary | null | undefined,
  canOpen: boolean
): ScheduleChip[] {
  if (!schedule || schedule.state === 'BACKUP_SCHEDULE_STATE_UNSPECIFIED') {
    return [
      chip(
        'Schedule not read',
        'warning',
        SCHEDULE_STATE_TEXT.BACKUP_SCHEDULE_STATE_UNSPECIFIED
      ),
    ];
  }
  const unreadable = schedule.unreadable_rules ?? 0;
  const old = oldBackupsText(schedule);
  return [
    ...(schedule.held_since && schedule.state !== NO_POLICY
      ? [
          chip(
            'Backups on hold',
            'warning',
            SCHEDULE_STATE_TEXT.BACKUP_SCHEDULE_STATE_HELD
          ),
        ]
      : []),
    ...stateChips(schedule.state),
    ...(unreadable > 0
      ? [
          chip(
            'Rule not read',
            'error',
            scheduleStateText('BACKUP_SCHEDULE_STATE_ACTIVE', unreadable)
          ),
        ]
      : []),
    ...(schedule.overdue ? [OVERDUE_CHIP] : []),
    ...(schedule.last_problem
      ? [problemChip(schedule.last_problem, canOpen)]
      : []),
    ...(old ? [chip('Old backups not deleted', 'warning', old)] : []),
  ];
}

/** Which old backups PMM fails to delete and since when it deletes none, in words; empty when neither is so. */
export const oldBackupsText = (schedule: OmBackupScheduleSummary): string =>
  [
    schedule.cleanup_stopped_since
      ? `PMM has not been able to delete old backups since ${exactTime(schedule.cleanup_stopped_since)}, so the storage can fill up.`
      : '',
    schedule.undeletable_backups
      ? undeletableText(schedule.undeletable_backups)
      : '',
  ]
    .filter(Boolean)
    .join(' ');

/** Which backups go, by when they started, in words; empty when that is not known. */
export const spanText = (
  oldest: string | null | undefined,
  newest: string | null | undefined
): string => {
  if (!oldest || !newest) {
    return '';
  }
  return oldest === newest
    ? `from ${exactTime(oldest)}`
    : `from ${formatAbsoluteTime(oldest)} to ${exactTime(newest)}`;
};

/** A number of backups, in words. */
export const backupsText = (count: number): string =>
  count === 1 ? '1 backup' : `${count} backups`;

/** How many backups go when: `now` of `count` at once, except the `checked` ones of these, and the others after the next good backup. */
export interface DeletionSteps {
  count: number;
  now: number;
  /** Just checked for a restore, for which PMM keeps them for an hour. */
  checked?: number;
}

/** When backups go, one text for each step, without a number when all go in one. */
const deletionSteps = ({
  count,
  now,
  checked = 0,
}: DeletionSteps): string[] => {
  const steps: [number, string][] = [
    [now - checked, 'now'],
    [
      checked,
      `in up to an hour, as ${checked === 1 ? 'it was' : 'they were'} just checked for a restore`,
    ],
    [count - now, 'after the next good backup'],
  ];
  return steps
    .filter(([backups]) => backups > 0)
    .map(([backups, when]) => (backups < count ? `${backups} ${when}` : when));
};

export const deletedInStepsText = (steps: DeletionSteps): string =>
  deletionSteps(steps).join(steps.checked ? '; ' : ', ');

/** What a confirmation deletes and when, in words. */
export const deletionText = (steps: DeletionSteps): string =>
  `PMM deletes ${backupsText(steps.count)} from the storage${deletionSteps(steps).length > 1 ? ':' : ''} ${deletedInStepsText(steps)}.`;

/** How many backups of a policy PMM leaves to a person, in words. */
export const unjudgedText = (count: number): string =>
  count === 1
    ? 'PMM cannot tell whether 1 backup of this policy is good, so it never deletes it. If you do not need it, delete it in the list of backups.'
    : `PMM cannot tell whether ${count} backups of this policy are good, so it never deletes them. If you do not need them, delete them in the list of backups.`;

/** How many old backups PMM keeps failing to delete, in words. */
export const undeletableText = (count: number): string =>
  `PMM could not delete ${
    count === 1 ? '1 old backup' : `${count} old backups`
  } three times or more. It tries again once a day. The list of backups says why.`;

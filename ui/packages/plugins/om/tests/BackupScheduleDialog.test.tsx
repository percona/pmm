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

import { onlineManager } from '@tanstack/react-query';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  BackupScheduleDialog,
  ScheduleChips,
  ScheduleLine,
} from '../src/components/BackupScheduleDialog';
import { localTimeZone } from '../src/backupPolicies';
import { formatAbsoluteTime } from '@pmm-extensions/framework';
import { deletionText } from '../src/backupSchedule';
import { exactTime } from '../src/format';
import { RowDialogHost } from '../src/components/RowDialogHost';
import type { OmBackupScheduleSummary, OmScheduledBackup } from '../src/types';
import { asReadOnlyReader } from './auth';
import {
  BACKUP_ON,
  CLUSTER,
  SCHEDULE_PATH,
  aPolicy,
  aSchedule,
  aScheduledBackup,
  aSummary,
  newClient,
  renderWithClient,
  resetServer,
  server,
  setting,
} from './backupServer';

const HISTORY_PATH = `/clusters/${CLUSTER}/scheduledBackups`;

beforeEach(() => {
  resetServer();
  server.settings = [
    ...BACKUP_ON,
    {
      ...setting('backup.policy', 'policy-1'),
      source: 'OM_SETTING_SOURCE_CLUSTER',
    },
    setting('backup.schedules_paused', false),
  ];
  server.answers = {
    '/backupPolicies': {
      policies: [aPolicy(), aPolicy({ policy_id: 'policy-2', name: 'weekly' })],
    },
    [SCHEDULE_PATH]: aSchedule(),
    [HISTORY_PATH]: { scheduled_backups: [], total_items: 0, total_pages: 0 },
  };
});
afterEach(() => {
  onlineManager.setOnline(true);
  vi.unstubAllGlobals();
});

const PAUSE = 'Pause scheduled backups of this cluster';
const OLDEST = '2026-12-01T02:00:00Z';
const NEWEST = '2026-12-20T02:00:00Z';

/** Confirms a deletion once its button takes a click. */
const confirmDeletion = async (name: string) => {
  const confirm = await screen.findByRole('button', { name });
  await waitFor(() => expect(confirm).toBeEnabled());
  fireEvent.click(confirm);
};

const onClose = vi.fn();
const open = async () => {
  renderWithClient(
    <BackupScheduleDialog
      clusterId={CLUSTER}
      clusterName="orders"
      onClose={onClose}
    />
  );
  await screen.findByText('History');
};
const click = (name: string) =>
  fireEvent.click(screen.getByRole('button', { name }));
const history = (...runs: OmScheduledBackup[]) => {
  server.answers[HISTORY_PATH] = {
    scheduled_backups: runs,
    total_items: runs.length,
    total_pages: 1,
  };
};

describe('BackupScheduleDialog', () => {
  it('shows the state, the rules and when they are due', async () => {
    await open();
    expect(screen.getByTestId('om-schedule-state')).toHaveTextContent(
      'PMM backs up this cluster on schedule.'
    );
    await waitFor(() =>
      expect(screen.getByTestId('om-schedule-rule-daily')).toHaveTextContent(
        /Every day at 02:00 \(Europe\/Warsaw\), keeps the last 7 backups/
      )
    );
    expect(screen.getByTestId('om-schedule-rule-daily')).toHaveTextContent(
      `Next backup: ${exactTime('2026-12-25T01:00:00Z')}`
    );
    expect(await screen.findByText(`Due (${localTimeZone()})`)).toBeVisible();
    expect(await screen.findByText('No backup was due yet')).toBeVisible();
  });

  it('shows what is wrong with a rule', async () => {
    server.answers[SCHEDULE_PATH] = aSchedule({
      rules: [
        {
          rule_id: 'rule-1',
          name: 'daily',
          enabled: true,
          schedule_error: 'unknown time zone',
          overdue: true,
          last_problem: aScheduledBackup({
            state: 'SCHEDULED_BACKUP_STATE_MISSED',
            detail: 'PMM was not running',
            operation_id: '',
            operation_status: '',
          }),
        },
      ],
      undeletable_backups: 2,
    });
    await open();
    const rule = screen.getByTestId('om-schedule-rule-daily');
    expect(rule).toHaveTextContent('Overdue');
    expect(rule).toHaveTextContent('unknown time zone');
    expect(rule).toHaveTextContent('Scheduled backup missed, due');
    expect(rule).toHaveTextContent('PMM was not running.');
    expect(screen.getByTestId('om-schedule-state')).toHaveTextContent(
      'PMM cannot read 1 schedule of the policy, so that rule takes no backups.'
    );
    expect(screen.getByTestId('om-schedule-undeletable')).toHaveTextContent(
      'PMM could not delete 2 old backups three times or more.'
    );
  });

  it('counts a started backup as good only once its operation succeeded', async () => {
    history(
      aScheduledBackup({ run_id: 'a' }),
      aScheduledBackup({ run_id: 'b', operation_status: 'failed' }),
      aScheduledBackup({ run_id: 'c', operation_status: 'abandoned' }),
      aScheduledBackup({ run_id: 'd', operation_status: 'running' }),
      aScheduledBackup({ run_id: 'f', operation_status: 'rolled_back' }),
      aScheduledBackup({
        run_id: 'e',
        state: 'SCHEDULED_BACKUP_STATE_SKIPPED',
        detail: 'PBM is busy',
        operation_id: '',
        operation_status: '',
      })
    );
    await open();
    expect(await screen.findByText('Done')).toBeVisible();
    expect(screen.getByText('Failed').closest('.MuiChip-root')).toHaveClass(
      'MuiChip-colorError'
    );
    expect(screen.getByText('Abandoned').closest('.MuiChip-root')).toHaveClass(
      'MuiChip-colorError'
    );
    expect(screen.getByText('Running')).toBeVisible();
    expect(screen.getByText('PBM is busy.')).toBeVisible();
    expect(
      screen.getByText('PMM did not finish the backup. Its operation says why.')
    ).toBeVisible();
    expect(
      screen.getByText(
        'The operation was rolled back before PMM saw a good backup.'
      )
    ).toBeVisible();
    expect(screen.getAllByRole('button', { name: 'Show' })).toHaveLength(5);
  });

  it('changes the policy and the pause for this cluster only', async () => {
    await open();
    fireEvent.change(await screen.findByTestId('om-schedule-policy'), {
      target: { value: 'policy-2' },
    });
    await waitFor(() => expect(server.writes).toHaveLength(1));
    expect(server.bodies[0]).toMatchObject({
      cluster_id: CLUSTER,
      values: { 'backup.policy': 'policy-2' },
    });
    const pause = screen.getByLabelText(
      'Pause scheduled backups of this cluster'
    );
    await waitFor(() => expect(pause).toBeEnabled());
    fireEvent.click(pause);
    await waitFor(() => expect(server.writes).toHaveLength(2));
    expect(server.bodies[1]).toMatchObject({
      cluster_id: CLUSTER,
      values: { 'backup.schedules_paused': true },
    });
  });

  it('ends a hold', async () => {
    server.answers[SCHEDULE_PATH] = aSchedule({
      state: 'BACKUP_SCHEDULE_STATE_HELD',
      held_since: '2026-12-24T03:00:00Z',
      held_by_operation_id: 'op-r',
    });
    await open();
    expect(screen.getByTestId('om-schedule-hold')).toHaveTextContent(
      /A restore put the scheduled backups of this cluster on hold.*The restore began \S/
    );
    click('Resume scheduled backups');
    await waitFor(() =>
      expect(server.writes).toEqual([`POST ${SCHEDULE_PATH}:resume`])
    );
  });

  it('confirms exactly the old backups it showed, in a dialog of its own', async () => {
    server.answers[SCHEDULE_PATH] = aSchedule({
      unconfirmed_backups: 3,
      unconfirmed_digest: 'abc',
      unconfirmed_now: 2,
      unconfirmed_oldest_at: OLDEST,
      unconfirmed_newest_at: NEWEST,
    });
    await open();
    expect(screen.getByTestId('om-schedule-unconfirmed')).toHaveTextContent(
      'PMM deletes 3 backups only once an admin allows it: 2 now, 1 after the next good backup.'
    );
    const allow = screen.getByRole('button', { name: 'Allow deletion' });
    fireEvent.click(allow);
    fireEvent.click(allow);
    expect(server.writes).toEqual([]);
    const question = screen.getByRole('dialog', {
      name: 'Delete old backups?',
    });
    expect(question).toHaveTextContent(
      `PMM deletes 3 backups from the storage: 2 now, 1 after the next good backup. They are from ${formatAbsoluteTime(OLDEST)} to ${exactTime(NEWEST)}. The newest good backup always stays. A deletion cannot be undone.`
    );
    // The second click of a double click lands anywhere on the new dialog.
    fireEvent.click(
      within(question).getByRole('button', {
        name: 'Allow deletion of 3 backups',
      })
    );
    const keep = within(question).getByRole('button', { name: 'Keep them' });
    fireEvent.click(keep);
    const beside = question.closest('.MuiDialog-container')!;
    fireEvent.mouseDown(beside);
    fireEvent.click(beside);
    expect(question).toBeVisible();
    expect(server.writes).toEqual([]);
    await waitFor(() => expect(keep).toBeEnabled());
    expect(question).toBeVisible();
    fireEvent.click(keep);
    await waitFor(() =>
      expect(
        screen.queryByRole('dialog', { name: 'Delete old backups?' })
      ).toBeNull()
    );
    expect(server.writes).toEqual([]);

    // A confirmation that waited for the network would be sent long after it was given.
    onlineManager.setOnline(false);
    click('Allow deletion');
    await confirmDeletion('Allow deletion of 3 backups');
    await waitFor(() =>
      expect(server.writes).toEqual([`POST ${SCHEDULE_PATH}:confirmDeletions`])
    );
    expect(server.bodies).toEqual([{ digest: 'abc' }]);
  });

  it('gives no number while PMM still compares the backups', async () => {
    server.answers[SCHEDULE_PATH] = aSchedule({
      comparing: true,
      unconfirmed_backups: 1,
      unconfirmed_digest: 'abc',
    });
    await open();
    expect(screen.getByTestId('om-schedule-comparing')).toHaveTextContent(
      'PMM has not compared the backups of this cluster with the policy yet. It deletes none of them before'
    );
    expect(screen.queryByTestId('om-schedule-unconfirmed')).toBeNull();
  });

  it('says that a backup that was just checked for a restore stays for now', async () => {
    server.answers[SCHEDULE_PATH] = aSchedule({
      unconfirmed_backups: 2,
      unconfirmed_digest: 'abc',
      unconfirmed_now: 2,
      unconfirmed_checked: 1,
    });
    await open();
    expect(screen.getByTestId('om-schedule-unconfirmed')).toHaveTextContent(
      '1 now; 1 in up to an hour, as it was just checked for a restore.'
    );
  });

  it('asks again when other backups wait by then', async () => {
    server.answers[SCHEDULE_PATH] = aSchedule({
      unconfirmed_backups: 3,
      unconfirmed_digest: 'abc',
    });
    server.failing[`${SCHEDULE_PATH}:confirmDeletions`] =
      'the backups that wait for a confirmation changed';
    await open();
    click('Allow deletion');
    server.answers[SCHEDULE_PATH] = aSchedule({
      unconfirmed_backups: 4,
      unconfirmed_digest: 'def',
    });
    await confirmDeletion('Allow deletion of 3 backups');
    expect(
      await screen.findByText(
        'the backups that wait for a confirmation changed'
      )
    ).toBeVisible();
    expect(
      await screen.findByRole('button', { name: 'Allow deletion' })
    ).toBeVisible();
  });

  it('says which backups a person has to delete, and why the deletion stopped', async () => {
    server.answers[SCHEDULE_PATH] = aSchedule({
      unjudged_backups: 2,
      cleanup_stopped_since: '2026-12-24T03:00:00Z',
      cleanup_stopped_detail: 'the storage path overlaps another one',
    });
    await open();
    expect(screen.getByTestId('om-schedule-unjudged')).toHaveTextContent(
      'PMM cannot tell whether 2 backups of this policy are good, so it never deletes them.'
    );
    const stopped = screen.getByTestId('om-schedule-cleanup-stopped');
    expect(stopped).toHaveTextContent(
      'PMM has not been able to delete old backups since'
    );
    expect(stopped).toHaveTextContent(
      'so the storage can fill up. The reason: the storage path overlaps another one'
    );
    expect(screen.queryByTestId('om-schedule-unconfirmed')).toBeNull();
  });

  it('says nothing about old backups when none needs it', async () => {
    await open();
    for (const id of [
      'om-schedule-unconfirmed',
      'om-schedule-unjudged',
      'om-schedule-cleanup-stopped',
    ]) {
      expect(screen.queryByTestId(id)).toBeNull();
    }
  });

  it('shows a reader everything and offers no change', async () => {
    asReadOnlyReader();
    server.answers[SCHEDULE_PATH] = aSchedule({
      state: 'BACKUP_SCHEDULE_STATE_HELD',
      held_since: '2026-12-24T03:00:00Z',
      unconfirmed_backups: 1,
      unconfirmed_digest: 'abc',
    });
    history(aScheduledBackup({ operation_status: 'failed' }));
    await open();
    expect(screen.getByText('Backup policy: nightly')).toBeVisible();
    expect(await screen.findByText('Failed')).toBeVisible();
    for (const name of ['Resume scheduled backups', 'Allow deletion', 'Show']) {
      expect(screen.queryByRole('button', { name })).toBeNull();
    }
    expect(screen.queryByTestId('om-schedule-policy')).toBeNull();
  });
});

describe('the text of a deletion', () => {
  it.each([
    [2, 2, 'PMM deletes 2 backups from the storage now.'],
    [
      2,
      1,
      'PMM deletes 2 backups from the storage: 1 now, 1 after the next good backup.',
    ],
    [1, 0, 'PMM deletes 1 backup from the storage after the next good backup.'],
    [
      1,
      1,
      'PMM deletes 1 backup from the storage in up to an hour, as it was just checked for a restore.',
      1,
    ],
    [
      4,
      3,
      'PMM deletes 4 backups from the storage: 1 now; 2 in up to an hour, as they were just checked for a restore; 1 after the next good backup.',
      2,
    ],
  ])('tells %i backups, %i of them now', (count, now, text, checked = 0) => {
    expect(deletionText({ count, now, checked })).toBe(text);
  });
});

describe('BackupScheduleDialog when something cannot be read', () => {
  it('offers another policy in place of one that cannot be read', async () => {
    server.settings = [
      setting('backup.policy', 7),
      setting('backup.schedules_paused', false),
    ];
    server.failing[SCHEDULE_PATH] =
      'the backup policy of the cluster is broken';
    renderWithClient(
      <BackupScheduleDialog
        clusterId={CLUSTER}
        clusterName="orders"
        onClose={onClose}
      />
    );
    expect(
      await screen.findByText('the backup policy of the cluster is broken')
    ).toBeVisible();
    expect(await screen.findByText('Unknown policy')).toBeVisible();
    fireEvent.change(screen.getByTestId('om-schedule-policy'), {
      target: { value: 'policy-2' },
    });
    await waitFor(() =>
      expect(server.bodies).toEqual([
        { cluster_id: CLUSTER, values: { 'backup.policy': 'policy-2' } },
      ])
    );
  });

  it.each([
    { path: '/settings', switches: 0 },
    { path: '/backupPolicies', switches: 1 },
  ])(
    'offers what it could read when $path cannot be read',
    async ({ path, switches }) => {
      server.failing[path] = 'no answer';
      await open();
      expect(
        await screen.findByText(/Could not read the policies/)
      ).toBeVisible();
      expect(screen.queryByTestId('om-schedule-policy')).toBeNull();
      expect(screen.queryByText('No scheduled backups')).toBeNull();
      expect(screen.queryAllByRole('switch', { name: PAUSE })).toHaveLength(
        switches
      );
    }
  );

  it('keeps the choices when a later read fails', async () => {
    const client = newClient();
    renderWithClient(
      <BackupScheduleDialog
        clusterId={CLUSTER}
        clusterName="orders"
        onClose={onClose}
      />,
      client
    );
    expect(await screen.findByTestId('om-schedule-policy')).toBeInTheDocument();
    server.failing['/settings'] = 'no answer';
    server.failing['/backupPolicies'] = 'no answer';
    await client.invalidateQueries();
    expect(
      await screen.findByText(/Could not read the policies/)
    ).toBeVisible();
    expect(screen.getByTestId('om-schedule-policy')).toBeInTheDocument();
    expect(screen.getByRole('switch', { name: PAUSE })).toBeEnabled();
  });
});

describe('ScheduleChips', () => {
  const chips = (schedule: Partial<OmBackupScheduleSummary> | null) =>
    renderWithClient(
      <RowDialogHost>
        <ScheduleChips
          clusterId={CLUSTER}
          clusterName="orders"
          schedule={
            schedule && { state: 'BACKUP_SCHEDULE_STATE_ACTIVE', ...schedule }
          }
        />
      </RowDialogHost>
    );

  it('shows nothing while all is well', () => {
    chips({ overdue: false, undeletable_backups: 0 });
    expect(screen.queryByTestId('om-schedule-chips')).toBeNull();
  });

  it.each<[Partial<OmBackupScheduleSummary> | null, string, string, string]>([
    [
      { state: 'BACKUP_SCHEDULE_STATE_PAUSED' },
      'Backups paused',
      'Default',
      'The scheduled backups of this cluster are paused, and PMM deletes no old ones.',
    ],
    [
      { state: 'BACKUP_SCHEDULE_STATE_POLICY_OFF' },
      'No scheduled backups',
      'Warning',
      'The backup policy is off, so PMM takes no scheduled backups and deletes none.',
    ],
    [
      { state: 'BACKUP_SCHEDULE_STATE_NO_RULE_ON' },
      'No scheduled backups',
      'Warning',
      'No rule of the policy is on, so PMM takes no scheduled backups and deletes none.',
    ],
    [
      { state: 'BACKUP_SCHEDULE_STATE_BACKUP_OFF' },
      'No scheduled backups',
      'Warning',
      'Backup is off for this cluster or for this PMM, so PMM takes no scheduled backups and deletes none.',
    ],
    [
      { state: 'BACKUP_SCHEDULE_STATE_NOT_CONFIGURED' },
      'No scheduled backups',
      'Warning',
      'The backup settings of this cluster were never applied to PBM, so PMM takes no scheduled backups.',
    ],
    [
      { unreadable_rules: 2 },
      'Rule not read',
      'Error',
      'PMM cannot read 2 schedules of the policy, so those rules take no backups.',
    ],
    [
      null,
      'Schedule not read',
      'Warning',
      'PMM cannot read the backup schedule of this cluster.',
    ],
    [
      { last_problem: aScheduledBackup() },
      'Scheduled backup not good',
      'Error',
      'Rule daily. PBM ended the backup, but it is incomplete or has an error. The list of backups says more.',
    ],
    [
      { cleanup_stopped_since: OLDEST },
      'Old backups not deleted',
      'Warning',
      `PMM has not been able to delete old backups since ${exactTime(OLDEST)}, so the storage can fill up.`,
    ],
  ])('says of %o only: %s', (schedule, label, color, title) => {
    chips(schedule);
    expect(screen.getByTestId('om-schedule-chips')).toHaveTextContent(
      new RegExp(`^${label}$`)
    );
    expect(screen.getByLabelText(title)).toHaveClass(`MuiChip-color${color}`);
  });

  it('shows nothing for a cluster without a policy', () => {
    chips({ state: 'BACKUP_SCHEDULE_STATE_NO_POLICY', held_since: OLDEST });
    expect(screen.queryByTestId('om-schedule-chips')).toBeNull();
  });

  it('names an operation only to those who can open it', () => {
    asReadOnlyReader();
    chips({ last_problem: aScheduledBackup({ operation_status: 'failed' }) });
    expect(
      screen.getByLabelText('Rule daily. PMM did not finish the backup.')
    ).toBeVisible();
  });

  it('names each problem and opens the schedule', async () => {
    chips({
      held_since: '2026-12-24T03:00:00Z',
      overdue: true,
      last_problem: aScheduledBackup({ operation_status: 'abandoned' }),
      undeletable_backups: 1,
    });
    for (const label of [
      'Backups on hold',
      'Backups overdue',
      'Scheduled backup failed',
      'Old backups not deleted',
    ]) {
      expect(screen.getByText(label)).toBeVisible();
    }
    fireEvent.click(screen.getByText('Backups overdue'));
    expect(await screen.findByText('Backup schedule of orders')).toBeVisible();
  });
});

describe('ScheduleLine', () => {
  const line = (schedule: OmBackupScheduleSummary | null) => {
    renderWithClient(
      <ScheduleLine summary={aSummary({ schedule })} onShow={vi.fn()} />
    );
    return screen.getByTestId('om-schedule-line');
  };

  it('stays, with its button, when the schedule cannot be read', () => {
    expect(line(null)).toHaveTextContent(
      'PMM cannot read the backup schedule of this cluster.'
    );
    expect(
      screen.getByRole('button', { name: 'Backup schedule' })
    ).toBeEnabled();
  });

  it('says which old backups PMM fails to delete', () => {
    const shown = line({
      state: 'BACKUP_SCHEDULE_STATE_ACTIVE',
      undeletable_backups: 2,
      cleanup_stopped_since: OLDEST,
    });
    expect(shown).toHaveTextContent('PMM could not delete 2 old backups');
    expect(shown).toHaveTextContent('so the storage can fill up.');
    expect(shown).toHaveClass('MuiAlert-colorWarning');
  });

  it('warns of nothing while all is well', () => {
    expect(line({ state: 'BACKUP_SCHEDULE_STATE_ACTIVE' })).toHaveClass(
      'MuiAlert-colorInfo'
    );
  });

  it('says how the schedule stands and opens it', () => {
    const onShow = vi.fn();
    renderWithClient(
      <ScheduleLine
        summary={aSummary({
          schedule: {
            state: 'BACKUP_SCHEDULE_STATE_ACTIVE',
            last_problem: aScheduledBackup({ operation_status: 'failed' }),
          },
        })}
        onShow={onShow}
      />
    );
    expect(screen.getByTestId('om-schedule-line')).toHaveTextContent(
      /on schedule\. Scheduled backup failed, due \S.*\./
    );
    click('Backup schedule');
    expect(onShow).toHaveBeenCalledOnce();
  });
});

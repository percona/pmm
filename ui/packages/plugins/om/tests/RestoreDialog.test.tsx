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

import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { QueryClientProvider } from '@tanstack/react-query';
import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { RestoreDialog } from '../src/components/RestoreDialog';
import type { OmOperation, OmRestoreReport } from '../src/types';
import { asReadOnlyReader } from './auth';
import {
  CLUSTER,
  aBackup,
  aStep,
  aSummary,
  anOperation,
  newClient,
  resetServer,
  server,
} from './backupServer';
import {
  CHECK,
  PHRASE,
  RESTORE,
  aComparison,
  aReport,
  aRestore,
  differences,
} from './restoreFixtures';

const NO_RISKS = {
  namespaces_at_risk_known: true,
  namespaces_at_risk: [],
  restore_may_stop_known: true,
  restore_may_stop: [],
};

beforeEach(() => {
  resetServer();
  server.answers['/backupRisks/b-1'] = NO_RISKS;
  server.backups = [aBackup()];
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const button = (name: string | RegExp) =>
  screen.queryByRole('button', { name });
// Strict mode mounts twice only where it is the root.
const dialog = (props: Partial<Parameters<typeof RestoreDialog>[0]> = {}) =>
  render(
    <StrictMode>
      <QueryClientProvider client={newClient()}>
        <RestoreDialog
          clusterId={CLUSTER}
          clusterName="orders"
          onClose={vi.fn()}
          {...props}
        />
      </QueryClientProvider>
    </StrictMode>
  );

const WAITING =
  'PMM has not read the members on node02 yet; check that their pmm-agents are connected';

/** Answers a check with an operation in the given state, and its report. */
const checkAnswers = (
  status: OmOperation['status'],
  report?: OmRestoreReport,
  operation: Partial<OmOperation> = {}
) => {
  server.onWrite = (write) => {
    if (write.endsWith(':checkRestore')) {
      server.operations = [
        anOperation({ id: CHECK, kind: 'restore.check', status, ...operation }),
      ];
      server.answers[`/restoreChecks/${CHECK}`] = report;
      return { operation_id: CHECK };
    }
    server.operations = [
      anOperation({ id: RESTORE, kind: 'restore.run', status: 'checking' }),
    ];
    return { operation_id: RESTORE };
  };
};

const openReport = async (overrides: Partial<OmRestoreReport> = {}) => {
  checkAnswers('succeeded', aReport(overrides));
  const view = dialog({ backup: aBackup() });
  await screen.findByTestId('om-restore-verdict');
  return view;
};

describe('the check before a restore', () => {
  it('starts one check for each opening, and shows its steps', async () => {
    checkAnswers('running');
    server.steps = [aStep('restore_inventory', 'running')];
    dialog({ backup: aBackup() });
    expect(await screen.findByText('Reading the cluster')).toBeVisible();
    expect(
      screen.getByRole('dialog', { name: 'Restore orders' })
    ).toHaveTextContent(/From the backup of .*2026.* \(2026-12-24T08:00:00Z\)/);
    expect(screen.getByText(/Nothing is changed/)).toBeVisible();
    expect(server.writes).toEqual(['POST /backups/b-1:checkRestore']);
    expect(screen.getAllByRole('button').map((b) => b.textContent)).toEqual([
      'Close',
    ]);
  });

  it('says what the check waits for', async () => {
    checkAnswers('checking', undefined, { waiting_detail: WAITING });
    dialog({ backup: aBackup() });
    expect(await screen.findByTestId('om-restore-waiting')).toHaveTextContent(
      WAITING
    );
  });

  it('shows an open check by its id and starts none', async () => {
    server.operations = [
      anOperation({ id: CHECK, kind: 'restore.check', status: 'succeeded' }),
    ];
    server.answers[`/restoreChecks/${CHECK}`] = aReport();
    dialog({ checkId: CHECK });
    expect(await screen.findByTestId('om-restore-verdict')).toBeVisible();
    expect(button('Continue')).toBeEnabled();
    expect(server.writes).toEqual([]);
  });

  it('offers only another check after one that failed', async () => {
    checkAnswers('abandoned', undefined, {
      failure_reason: 'cluster_unreadable',
      error_detail: 'PMM could not reach\u202e the primary',
    });
    dialog({ backup: aBackup() });
    const failed = await screen.findByTestId('om-restore-check-failed');
    expect(failed).toHaveTextContent(/Nothing was changed/);
    expect(failed).toHaveTextContent('PMM could not reachU+202E the primary');
    expect(button(/Resume|Abandon|Continue/)).toBeNull();
    checkAnswers('succeeded', aReport());
    fireEvent.click(screen.getByRole('button', { name: 'Check again' }));
    await waitFor(() => expect(server.writes).toHaveLength(2));
  });

  it('says that it lost sight of a running check', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    checkAnswers('running');
    server.steps = [aStep('restore_inventory', 'running')];
    dialog({ backup: aBackup() });
    await screen.findByText('Reading the cluster');
    server.failing[`/operations/${CHECK}`] = 'no answer';
    await act(() => vi.advanceTimersByTimeAsync(4000));
    expect(await screen.findByText('no answer')).toBeVisible();
    expect(screen.getByText('Reading the cluster')).toBeVisible();
  });

  it('says why a check could not start', async () => {
    server.failing['/backups/b-1:checkRestore'] = 'the cluster is busy';
    dialog({ backup: aBackup() });
    expect(await screen.findByText('the cluster is busy')).toBeVisible();
    expect(button('Check again')).toBeEnabled();
  });
});

describe('the report', () => {
  it('leads with what blocks a restore, and does not go on', async () => {
    await openReport({
      restorable: false,
      findings: [
        { code: 'member_down', blocking: true, text: 'orders-2 is away' },
        { code: 'selective_unknown', blocking: false, text: 'only some' },
      ],
    });
    const verdict = screen.getByTestId('om-restore-verdict');
    expect(verdict).toHaveTextContent(/cannot be restored now/);
    expect(verdict).toHaveTextContent('orders-2 is away');
    expect(verdict).not.toHaveTextContent('only some');
    expect(screen.getByTestId('om-restore-warnings')).toHaveTextContent(
      'only some'
    );
    expect(button('Continue')).toBeNull();
    expect(button('Check again')).toBeEnabled();
  });

  it.each([
    ['nothing stops it', NO_RISKS, 'MuiAlert-colorInfo', /^This backup can be/],
    [
      'collections can stop it',
      { ...NO_RISKS, restore_may_stop: ['shop.a'] },
      'MuiAlert-colorWarning',
      /can stop after the current data is deleted/,
    ],
    [
      'PMM cannot tell',
      { ...NO_RISKS, restore_may_stop_known: false },
      'MuiAlert-colorWarning',
      /cannot tell whether it can stop after/,
    ],
  ])('words the headline when %s', async (_when, risks, color, text) => {
    server.answers['/backupRisks/b-1'] = risks;
    await openReport();
    await waitFor(() =>
      expect(screen.getByTestId('om-restore-verdict')).toHaveClass(color)
    );
    expect(screen.getByTestId('om-restore-verdict')).toHaveTextContent(text);
  });

  it.each(['restore_may_stop', 'restore_may_stop_unknown'])(
    'takes %s from the findings when the risks cannot be read',
    async (code) => {
      server.failing['/backupRisks/b-1'] = 'no answer';
      await openReport({ findings: [{ code, blocking: false, text: 'x' }] });
      expect(screen.getByTestId('om-restore-verdict')).toHaveClass(
        'MuiAlert-colorWarning'
      );
    }
  );

  it('marks the databases the backup lacks, and puts them first', async () => {
    await openReport({
      comparison: aComparison({
        databases_dropped: [
          { name: 'shop', size_bytes: '1073741824' },
          { name: 'new\napp', size_bytes: null },
        ],
        databases_not_in_backup: differences(['new\napp']),
      }),
    });
    const items = within(
      screen.getByTestId('om-restore-databases')
    ).getAllByRole('listitem');
    expect(items.map((item) => item.textContent)).toEqual([
      'newU+000Aapp size not knownNot in the backup',
      'shop 1.00 GiB',
    ]);
  });

  it('says what its list of databases leaves open', async () => {
    await openReport({
      comparison: aComparison({
        not_compared: [
          { code: 'cluster_databases_cut', text: 'x', unknown: true },
          { code: 'backup_contents_unknown', text: 'y', unknown: true },
        ],
      }),
    });
    const part = screen.getByTestId('om-restore-databases');
    expect(part).toHaveTextContent(/This list is not complete/);
    expect(part).toHaveTextContent(/does not know all that the backup holds/);
  });

  it.each([
    [
      'the last write',
      { last_write: '2026-12-24T11:00:00Z' },
      /Last write: .*2026/,
    ],
    ['that it is not known', { last_write: null }, /could not read when/],
  ])('says what is lost, with %s', async (_what, overrides, text) => {
    await openReport(overrides);
    const loss = screen.getByTestId('om-restore-loss');
    expect(loss).toHaveTextContent(/goes back to .*2026.* is lost/);
    expect(loss).toHaveTextContent(text);
  });

  it.each([
    ['nobody', {}, /No application was connected at .*2026/],
    [
      'some, not all listed',
      {
        client_connections: 5,
        clients_truncated: true,
        clients: [
          { application: 'web\u200b', user: '', connections: 5, active: 1 },
        ],
        findings: [
          { code: 'clients_connected', blocking: false, text: 'hold 5' },
        ],
      },
      /5 connections, read at .* Not all are listed.*webU\+200BNot logged in51/,
    ],
    [
      'not read',
      {
        findings: [
          { code: 'clients_unknown', blocking: false, text: 'unread' },
        ],
      },
      /could not read which applications/,
    ],
    [
      'a cluster that was not read',
      { comparison: null, restorable: false },
      /could not read which applications/,
    ],
  ])('shows connected applications: %s', async (_what, overrides, text) => {
    await openReport(overrides);
    expect(screen.getByTestId('om-restore-clients')).toHaveTextContent(text);
    // The part replaces the finding.
    expect(screen.queryByTestId('om-restore-warnings')).toBeNull();
  });

  const RISK_FINDINGS = [
    { code: 'restore_may_stop', blocking: false, text: 'can fail: shop.a' },
    { code: 'renames_unknown', blocking: false, text: 'could not tell' },
  ];

  it('shows every collection at risk in place of the findings', async () => {
    server.answers['/backupRisks/b-1'] = {
      ...NO_RISKS,
      restore_may_stop: ['shop.a', 'shop.b'],
    };
    await openReport({ findings: RISK_FINDINGS });
    const part = screen.getByTestId('om-restore-risks');
    expect(await within(part).findByText('shop.b')).toBeVisible();
    expect(part).toHaveTextContent(/No collection was renamed/);
    expect(screen.queryByText('can fail: shop.a')).toBeNull();
  });

  it('keeps the findings when the collections cannot be read', async () => {
    server.failing['/backupRisks/b-1'] = 'no answer';
    await openReport({ findings: RISK_FINDINGS });
    expect(await screen.findByText('can fail: shop.a')).toBeVisible();
    expect(screen.getByText('could not tell')).toBeVisible();
    expect(screen.queryByText(/No collection was renamed/)).toBeNull();
  });

  it.each([
    ['DIFFERS', 'The cluster differs from the backup.'],
    ['INCOMPLETE', /no difference, but could not compare everything/],
    [
      'MATCHES_COMPARED',
      /names of users match. PMM does not compare documents/,
    ],
  ] as const)('words a comparison that %s', async (result, text) => {
    await openReport({
      comparison: aComparison({
        result: `RESTORE_COMPARISON_RESULT_${result}`,
      }),
    });
    const part = screen.getByTestId('om-restore-comparison');
    expect(within(part).getByText(text)).toBeVisible();
    expect(document.body.textContent).not.toMatch(/data match/i);
  });

  it('keeps the differences closed, with counts and what was not compared', async () => {
    await openReport({
      comparison: aComparison({
        result: 'RESTORE_COMPARISON_RESULT_DIFFERS',
        namespaces_extra: differences(['shop.new'], 3),
        indexes_differ: {
          total: 1,
          items: [{ name: 'shop.a', index: 'by_id', fields: ['unique'] }],
        },
        not_compared: [
          { code: 'a', text: 'views were not', unknown: false },
          { code: 'b', text: 'users are not known', unknown: true },
        ],
      }),
    });
    const toggle = screen.getByRole('button', { name: 'Differences' });
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(toggle);
    const part = screen.getByTestId('om-restore-comparison');
    expect(part).toHaveTextContent(/deleted for good \(3\)/);
    expect(part).toHaveTextContent('and 2 more not listed');
    expect(part).toHaveTextContent('shop.a, index by_id: unique');
    expect(part.textContent?.indexOf('users are not known')).toBeLessThan(
      part.textContent?.indexOf('views were not') ?? 0
    );
  });

  it('is good for an hour', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const captured = Date.now() - 59 * 60 * 1000;
    await openReport({ captured_at: new Date(captured).toISOString() });
    expect(button('Continue')).toBeEnabled();
    await act(() => vi.advanceTimersByTimeAsync(2 * 60 * 1000));
    expect(button('Continue')).toBeDisabled();
    expect(screen.getByText(/older than an hour. Check again/)).toBeVisible();
  });

  it('goes on to a restore from this check', async () => {
    await openReport();
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    expect(await screen.findByText(/PMM checks every member/)).toBeVisible();
    expect(server.writes.at(-1)).toBe('POST /backups/b-1:restore');
    expect(server.bodies.at(-1)).toEqual({ check_operation_id: CHECK });
    expect(button('Cancel restore')).toBeEnabled();
  });

  it('says why a restore could not start, and keeps the report', async () => {
    server.failing['/backups/b-1:restore'] = 'the check is too old';
    await openReport();
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    expect(await screen.findByText('the check is too old')).toBeVisible();
    expect(screen.getByTestId('om-restore-verdict')).toBeVisible();
  });
});

const awaiting = (overrides: Partial<OmOperation> = {}) =>
  anOperation({
    id: RESTORE,
    kind: 'restore.run',
    status: 'awaiting_confirmation',
    version: 4,
    deadline_at: '2026-12-24T12:00:00Z',
    ...overrides,
  });

const openConfirmation = async (
  report: Partial<OmRestoreReport> | null = {}
) => {
  server.operations = [awaiting()];
  server.answers[`/restores/${RESTORE}`] = aRestore();
  if (report) {
    server.answers[`/restoreChecks/${CHECK}`] = aReport(report);
  } else {
    server.failing[`/restoreChecks/${CHECK}`] = 'not found';
    server.missing = [`/restoreChecks/${CHECK}`];
  }
  const onClose = vi.fn();
  dialog({ operationId: RESTORE, onClose });
  const phrase = await screen.findByPlaceholderText(PHRASE);
  await waitFor(() =>
    expect(
      screen.queryByRole('progressbar', { name: /connected applications/ })
    ).toBeNull()
  );
  return { phrase, onClose };
};
const type = (field: HTMLElement, value: string) =>
  fireEvent.change(field, { target: { value } });
const restoreButton = () => screen.getByRole('button', { name: 'Restore' });

describe('the confirmation', () => {
  it('shows what is deleted and what to know, and needs the phrase', async () => {
    const { phrase } = await openConfirmation();
    expect(
      await screen.findByText(/deletes all data of orders .* backup of .*2026/)
    ).toBeVisible();
    expect(screen.getByTestId('om-restore-databases')).toHaveTextContent(
      'shop 1.00 GiB'
    );
    expect(screen.getByTestId('om-restore-notices')).toHaveTextContent(
      'Stop every app.All users go back.'
    );
    // Shown with no connected application too: one can come back before the block.
    expect(
      screen.getByText(
        /block starts about a minute after you confirm. What applications write until then can be lost or stay/
      )
    ).toHaveTextContent(/root role can still write/);
    expect(
      screen.getByText(/cannot be cancelled. Confirm before .*2026/)
    ).toBeVisible();
    expect(screen.queryByRole('checkbox')).toBeNull();

    expect(restoreButton()).toBeDisabled();
    type(phrase, PHRASE.toLowerCase());
    expect(restoreButton()).toBeDisabled();
    type(phrase, PHRASE);
    expect(restoreButton()).toBeEnabled();
    fireEvent.click(restoreButton());
    await waitFor(() =>
      expect(server.writes).toEqual([`POST /operations/${RESTORE}:confirm`])
    );
    expect(server.bodies).toEqual([{ version: 4, confirm_phrase: PHRASE }]);
  });

  it.each([false, true])(
    'asks whether the scheduled backups go on after it: %s',
    async (resume) => {
      server.summaries = [
        aSummary({ schedule: { state: 'BACKUP_SCHEDULE_STATE_ACTIVE' } }),
      ];
      const { phrase } = await openConfirmation();
      const tick = await screen.findByLabelText(
        'Resume them when the restore succeeds'
      );
      expect(tick).not.toBeChecked();
      if (resume) {
        fireEvent.click(tick);
      }
      type(phrase, PHRASE);
      fireEvent.click(restoreButton());
      await waitFor(() =>
        expect(server.bodies).toEqual([
          {
            version: 4,
            confirm_phrase: PHRASE,
            resume_backup_schedules: resume,
          },
        ])
      );
    }
  );

  it('says that backups go on hold when the schedule is not known', async () => {
    server.summaries = [aSummary({ schedule: null })];
    const { phrase } = await openConfirmation();
    expect(await screen.findByTestId('om-restore-schedules')).toHaveTextContent(
      'PMM could not read whether a backup policy applies to this cluster. If one does: PMM puts the scheduled backups of this cluster on hold'
    );
    type(phrase, PHRASE);
    fireEvent.click(restoreButton());
    await waitFor(() =>
      expect(server.bodies).toEqual([
        { version: 4, confirm_phrase: PHRASE, resume_backup_schedules: false },
      ])
    );
  });

  it('offers to resume the scheduled backups that it put on hold', async () => {
    server.operations = [
      anOperation({ id: RESTORE, kind: 'restore.run', status: 'succeeded' }),
    ];
    server.answers[`/restores/${RESTORE}`] = aRestore();
    server.summaries = [
      aSummary({
        schedule: {
          state: 'BACKUP_SCHEDULE_STATE_HELD',
          held_since: '2026-12-24T03:00:00Z',
          held_by_operation_id: RESTORE,
        },
      }),
    ];
    dialog({ operationId: RESTORE });
    expect(await screen.findByTestId('om-schedule-hold')).toHaveTextContent(
      'A restore put the scheduled backups of this cluster on hold'
    );
    fireEvent.click(
      screen.getByRole('button', { name: 'Resume scheduled backups' })
    );
    await waitFor(() =>
      expect(server.writes).toEqual([
        `POST /clusters/${CLUSTER}/backupSchedule:resume`,
      ])
    );
  });

  it.each([
    'write_block_unavailable',
    'write_block_partial',
    'write_block_unknown',
  ])('promises no write block with the notice %s', async (code) => {
    const text = 'Stop every application before you go on.';
    server.answers[`/restoreChecks/${CHECK}`] = aReport();
    server.operations = [awaiting()];
    server.answers[`/restores/${RESTORE}`] = aRestore({
      notices: [{ code, blocking: false, text }],
    });
    dialog({ operationId: RESTORE });
    expect(await screen.findByTestId('om-restore-notices')).toHaveTextContent(
      text
    );
    expect(screen.queryByText(/PMM blocks writes/)).toBeNull();
  });

  it.each([
    [
      'applications were connected',
      {
        client_connections: 2,
        clients: [{ application: 'web', user: '', connections: 2, active: 0 }],
      },
    ],
    [
      'they could not be read',
      { findings: [{ code: 'clients_unknown', blocking: false, text: 'x' }] },
    ],
    ["the check's list is gone", null],
  ])('needs the tick too when %s', async (_when, report) => {
    const { phrase } = await openConfirmation(report);
    type(phrase, PHRASE);
    expect(restoreButton()).toBeDisabled();
    if (!report) {
      expect(screen.getByTestId('om-restore-clients')).toHaveTextContent(
        "PMM no longer has the check's list."
      );
    }
    fireEvent.click(screen.getByRole('checkbox'));
    expect(restoreButton()).toBeEnabled();
  });

  it("says that it cannot mark databases without the check's report", async () => {
    await openConfirmation(null);
    expect(screen.getByTestId('om-restore-databases')).toHaveTextContent(
      /PMM cannot tell which of them the backup lacks/
    );
  });

  it('waits for the risks before it can be released', async () => {
    let release = (_risks: typeof NO_RISKS) => {};
    server.answers['/backupRisks/b-1'] = new Promise((resolve) => {
      release = resolve;
    });
    const { phrase } = await openConfirmation();
    type(phrase, PHRASE);
    expect(restoreButton()).toBeDisabled();
    release(NO_RISKS);
    await waitFor(() => expect(restoreButton()).toBeEnabled());
  });

  it('can be released when the risks cannot be read', async () => {
    server.failing['/backupRisks/b-1'] = 'no answer';
    const { phrase } = await openConfirmation();
    type(phrase, PHRASE);
    await waitFor(() => expect(restoreButton()).toBeEnabled());
    expect(restoreButton()).toHaveAccessibleDescription(
      'PMM could not read all risks of this backup. See Risks above.'
    );
    delete server.failing['/backupRisks/b-1'];
    fireEvent.click(
      within(screen.getByTestId('om-restore-risks')).getByRole('button', {
        name: 'Try again',
      })
    );
    await waitFor(() =>
      expect(restoreButton()).not.toHaveAccessibleDescription()
    );
    expect(restoreButton()).toBeEnabled();
  });

  it('names the field, and says why it cannot be released', async () => {
    await openConfirmation({ client_connections: 1 });
    expect(
      screen.getByRole('textbox', { name: `Type ${PHRASE} to confirm.` })
    ).toBeVisible();
    expect(restoreButton()).toHaveAccessibleDescription(
      'It needs the phrase and the tick.'
    );
  });

  it('shows a refusal, and starts over once the version has moved', async () => {
    const { phrase } = await openConfirmation({ client_connections: 1 });
    type(phrase, PHRASE);
    fireEvent.click(screen.getByRole('checkbox'));
    server.failing[`/operations/${RESTORE}:confirm`] = 'the restore changed';
    server.operations = [awaiting({ version: 5 })];
    fireEvent.click(restoreButton());
    expect(await screen.findByText('the restore changed')).toBeVisible();
    await waitFor(() =>
      expect(screen.getByPlaceholderText(PHRASE)).toHaveValue('')
    );
    expect(screen.getByRole('checkbox')).not.toBeChecked();
    expect(restoreButton()).toBeDisabled();
  });

  it('keeps what was typed after a refusal at the same version', async () => {
    const { phrase } = await openConfirmation();
    type(phrase, PHRASE);
    server.failing[`/operations/${RESTORE}:confirm`] = 'try later';
    fireEvent.click(restoreButton());
    expect(await screen.findByText('try later')).toBeVisible();
    expect(phrase).toHaveValue(PHRASE);
    await waitFor(() => expect(restoreButton()).toBeEnabled());
  });

  it('cancels and closes', async () => {
    const { onClose } = await openConfirmation();
    const cancel = screen.getByRole('button', { name: 'Cancel restore' });
    await waitFor(() => expect(cancel).toBeEnabled());
    fireEvent.click(cancel);
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(server.writes).toEqual([`POST /operations/${RESTORE}:cancel`]);
  });

  it('only closes on Close, and leaves the restore waiting', async () => {
    const { onClose } = await openConfirmation();
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(onClose).toHaveBeenCalled();
    expect(server.writes).toEqual([]);
  });

  it.each([
    ['approval_window', /Nobody confirmed the restore in time/],
    ['admin', /The restore was cancelled/],
  ])('says how it ended when %s cancelled it', async (cancelled_by, text) => {
    server.operations = [awaiting({ status: 'cancelled', cancelled_by })];
    server.answers[`/restores/${RESTORE}`] = aRestore();
    dialog({ operationId: RESTORE });
    expect(await screen.findByText(text)).toHaveTextContent(
      /Nothing was changed/
    );
    expect(button(/Cancel restore|^Restore$/)).toBeNull();
  });
});

describe('a restore for a viewer', () => {
  it('says what the check of the members waits for', async () => {
    asReadOnlyReader();
    server.operations = [
      anOperation({
        id: RESTORE,
        kind: 'restore.run',
        status: 'checking',
        waiting_detail: WAITING,
      }),
    ];
    dialog({ operationId: RESTORE });
    expect(await screen.findByTestId('om-restore-waiting')).toHaveTextContent(
      WAITING
    );
    expect(screen.getByText(/PMM checks every member/)).toBeVisible();
  });

  it('shows its state, asks nothing of the admin API and offers no action', async () => {
    asReadOnlyReader();
    server.operations = [awaiting()];
    dialog({ operationId: RESTORE });
    expect(await screen.findByText(/awaits confirmation/)).toBeVisible();
    expect(screen.getByText(/Only admins see which databases/)).toBeVisible();
    expect(screen.getAllByRole('button').map((b) => b.textContent)).toEqual([
      'Close',
    ]);
    expect(server.reads.join()).not.toMatch(
      /restores|restoreChecks|backupRisks/
    );
  });
});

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

import { onlineManager, type QueryClient } from '@tanstack/react-query';
import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PbmProgress } from '../src/components/PbmProgress';
import { RunBackupDialog } from '../src/components/RunBackupDialog';
import { OPERATIONS_KEY } from '../src/operationHooks';
import { useClusterPbmSummaries } from '../src/pbmHooks';
import type { OmOperation } from '../src/types';
import {
  BACKUP_ON,
  CLUSTER,
  SCHEDULE_PATH,
  aPolicy,
  aSchedule,
  aStep,
  aSummary,
  anOperation,
  newClient,
  renderWithClient,
  resetServer,
  server,
  setting,
} from './backupServer';

vi.mock('../src/inventoryHooks', async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  useOmInventoryHosts: () => ({ data: [] }),
}));

beforeEach(resetServer);
afterEach(() => {
  onlineManager.setOnline(true);
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const onClose = vi.fn();
const open = (operationId?: string, client = newClient()) =>
  renderWithClient(
    <RunBackupDialog
      clusterId={CLUSTER}
      clusterName="orders"
      operationId={operationId}
      onClose={onClose}
    />,
    client
  );

const button = (name: string) => screen.getByRole('button', { name });
const noButton = (name: string) =>
  expect(screen.queryByRole('button', { name })).toBeNull();

const RUNNING_NOTE = /cannot be stopped from PMM yet/;

const failedRun = (reason: string, overrides: Partial<OmOperation> = {}) => {
  server.operations = [
    anOperation({
      status: 'failed',
      version: 4,
      failure_reason: reason,
      error_detail: 'the cause in words',
      ...overrides,
    }),
  ];
  server.steps = [
    aStep('backup_start', 'succeeded'),
    aStep('backup_observe', 'failed'),
  ];
};

describe('RunBackupDialog before a backup', () => {
  it('says where the backup goes and what happens, then starts it', async () => {
    server.settings = [
      ...server.settings,
      setting('backup.storage', { type: 's3', s3: { bucket: 'prod' } }),
    ];
    server.onWrite = () => {
      server.operations = [anOperation({ status: 'checking' })];
      return { operation_id: 'op-1' };
    };
    open();

    expect(await screen.findByText('Storage: S3 bucket prod')).toBeVisible();
    expect(
      screen.getByText(/PBM takes a logical backup; the cluster keeps serving/)
    ).toBeVisible();
    fireEvent.click(button('Back up now'));

    expect(await screen.findByText('Checking the members…')).toBeVisible();
    expect(server.writes).toEqual([`POST /clusters/${CLUSTER}:runBackup`]);
    expect(button('Cancel backup')).toBeEnabled();
  });

  it('names the hosts that the check of the members waits for', async () => {
    const waiting_detail =
      'PMM has not read the members on node02 yet; check that their pmm-agents are connected';
    server.settings = [
      ...server.settings,
      setting('backup.storage', { type: 's3', s3: { bucket: 'prod' } }),
    ];
    server.onWrite = () => {
      server.operations = [anOperation({ status: 'checking', waiting_detail })];
      return { operation_id: 'op-1' };
    };
    open();
    await screen.findByText('Storage: S3 bucket prod');
    fireEvent.click(button('Back up now'));
    expect(await screen.findByTestId('om-backup-waiting')).toHaveTextContent(
      waiting_detail
    );
  });

  it('asks which rule keeps the backup and says when it goes', async () => {
    server.answers = {
      [SCHEDULE_PATH]: aSchedule(),
      '/backupPolicies': { policies: [aPolicy()] },
    };
    open();
    expect(
      await screen.findByText(
        'PMM deletes it once the rule has 7 newer good backups.'
      )
    ).toBeVisible();
    fireEvent.click(button('Back up now'));
    await waitFor(() => expect(server.bodies).toEqual([{ rule_id: 'rule-1' }]));
  });

  it.each([
    [
      { held_since: '2026-12-24T03:00:00Z' },
      'the scheduled backups are on hold',
    ],
    [
      { state: 'BACKUP_SCHEDULE_STATE_PAUSED' as const },
      'the scheduled backups are paused',
    ],
    [
      { state: 'BACKUP_SCHEDULE_STATE_POLICY_OFF' as const },
      'the policy is off',
    ],
    [
      { rules: [{ rule_id: 'rule-1', name: 'daily', enabled: false }] },
      'the rule is off',
    ],
  ])('says that nothing goes with the schedule %o', async (schedule, why) => {
    server.answers = {
      [SCHEDULE_PATH]: aSchedule(schedule),
      '/backupPolicies': { policies: [aPolicy()] },
    };
    open();
    expect(
      await screen.findByText(
        `PMM deletes it once the rule has 7 newer good backups. PMM deletes nothing while ${why}.`
      )
    ).toBeVisible();
    expect(screen.queryByText('Rule daily (off)') !== null).toBe(
      'rules' in schedule
    );
  });

  it('keeps the backup until it is deleted when no rule is chosen', async () => {
    server.answers = {
      [SCHEDULE_PATH]: aSchedule(),
      '/backupPolicies': { policies: [aPolicy()] },
    };
    open();
    fireEvent.change(await screen.findByTestId('om-backup-rule'), {
      target: { value: '' },
    });
    expect(screen.getByText('PMM keeps it until you delete it.')).toBeVisible();
    fireEvent.click(button('Back up now'));
    await waitFor(() => expect(server.bodies).toEqual([{}]));
  });

  it('names no rule when the backup schedule cannot be read', async () => {
    server.failing[SCHEDULE_PATH] = 'the schedule cannot be read';
    open();
    expect(
      await screen.findByText('the schedule cannot be read')
    ).toBeVisible();
    expect(screen.getByText('Kept: until you delete it')).toBeVisible();
    fireEvent.click(button('Back up now'));
    await waitFor(() => expect(server.bodies).toEqual([{}]));
  });

  it('judges what it reads once open, never what an earlier dialog left', async () => {
    const client = newClient();
    client.setQueryData(['om', 'operations'], []);
    server.summaries = [
      aSummary({ running: { type: 'restore', status: 'running' } }),
    ];
    const first = open(undefined, client);
    expect(await screen.findByTestId('om-backup-refusal')).toHaveTextContent(
      'running a restore'
    );
    first.unmount();

    server.summaries = [aSummary()];
    open(undefined, client);
    expect(screen.queryByTestId('om-backup-refusal')).toBeNull();
    expect(button('Back up now')).toBeDisabled();
    await waitFor(() => expect(button('Back up now')).toBeEnabled());
  });

  it('lets the server judge when the state cannot be read', async () => {
    server.failing['/clusters/pbmSummaries'] = 'summaries are down';
    open();
    expect(await screen.findByText('summaries are down')).toBeVisible();
    expect(button('Back up now')).toBeEnabled();
  });

  it('clears a refusal once the settings change', async () => {
    vi.useFakeTimers();
    server.settings = [];
    open();
    await act(() => vi.advanceTimersByTimeAsync(10));
    expect(screen.getByTestId('om-backup-refusal')).toHaveTextContent(
      'not enabled'
    );
    server.settings = BACKUP_ON;
    await act(() => vi.advanceTimersByTimeAsync(30_010));
    expect(screen.queryByTestId('om-backup-refusal')).toBeNull();
    expect(button('Back up now')).toBeEnabled();
  });

  it('reads the settings again after a refusal', async () => {
    server.failing[`/clusters/${CLUSTER}:runBackup`] = 'backup is off';
    open();
    await waitFor(() => expect(button('Back up now')).toBeEnabled());
    server.settings = [];
    fireEvent.click(button('Back up now'));
    expect(await screen.findByTestId('om-backup-refusal')).toHaveTextContent(
      'not enabled'
    );
  });

  it('leads to the failed backup that is in the way', async () => {
    failedRun('backup_stalled');
    open();
    fireEvent.click(await screen.findByRole('button', { name: 'Show backup' }));
    expect(await screen.findByRole('button', { name: 'Resume' })).toBeVisible();
  });

  it('shows a refusal and can be tried again', async () => {
    server.failing[`/clusters/${CLUSTER}:runBackup`] = 'PBM is busy';
    open();
    await waitFor(() => expect(button('Back up now')).toBeEnabled());
    fireEvent.click(button('Back up now'));
    expect(await screen.findByText('PBM is busy')).toBeVisible();
    await waitFor(() => expect(button('Back up now')).toBeEnabled());
  });

  it('is sent at once or not at all, and says when PMM did not answer', async () => {
    server.failing[`/clusters/${CLUSTER}:runBackup`] = 'gateway timeout';
    server.unanswered = [`/clusters/${CLUSTER}:runBackup`];
    open();
    await waitFor(() => expect(button('Back up now')).toBeEnabled());
    onlineManager.setOnline(false);
    fireEvent.click(button('Back up now'));
    expect(
      await screen.findByText(
        'PMM did not answer, so it is not known whether the backup started.'
      )
    ).toBeVisible();
    expect(server.writes).toEqual([`POST /clusters/${CLUSTER}:runBackup`]);
  });

  it('reads the cluster again after a refusal', async () => {
    server.failing[`/clusters/${CLUSTER}:runBackup`] = 'PBM is busy';
    open();
    await waitFor(() => expect(button('Back up now')).toBeEnabled());
    server.summaries = [
      aSummary({ running: { type: 'restore', status: 'running' } }),
    ];
    fireEvent.click(button('Back up now'));
    expect(await screen.findByTestId('om-backup-refusal')).toHaveTextContent(
      'running a restore'
    );
  });
});

describe('RunBackupDialog following a backup', () => {
  it('shows a running one its step and no way to stop it', async () => {
    server.operations = [
      anOperation({ started_at: new Date(Date.now() - 65_000).toISOString() }),
    ];
    server.steps = [
      aStep('backup_preflight', 'succeeded'),
      aStep('backup_start', 'succeeded'),
      aStep('backup_observe', 'running'),
    ];
    open('op-1');
    expect(
      await screen.findByText(/Waiting for PBM to finish the backup….*1m/)
    ).toBeVisible();
    expect(screen.getByText(/cannot be stopped from PMM yet/)).toBeVisible();
    noButton('Cancel backup');
    noButton('Resume');
    noButton('Abandon');
  });

  it('shows the new count once the operation succeeded, without a reload', async () => {
    const client = newClient();
    const Count = () => (
      <p>{useClusterPbmSummaries().data?.[0]?.backup_count} in storage</p>
    );
    server.summaries = [aSummary({ backup_count: 1 })];
    server.operations = [anOperation({ started_at: '2026-12-24T10:00:00Z' })];
    server.steps = [
      aStep('backup_preflight', 'succeeded'),
      aStep('backup_start', 'succeeded'),
      aStep('backup_observe', 'succeeded'),
      aStep('backup_manifest', 'succeeded'),
      aStep('refresh_backup_state', 'running'),
    ];
    renderWithClient(
      <>
        <Count />
        <RunBackupDialog
          clusterId={CLUSTER}
          clusterName="orders"
          operationId="op-1"
          onClose={onClose}
        />
      </>,
      client
    );
    expect(await screen.findByText('1 in storage')).toBeVisible();
    expect(
      await screen.findByText(/Refreshing the backup state….*Running for/)
    ).toBeVisible();

    server.summaries = [aSummary({ backup_count: 2 })];
    server.operations = [anOperation({ status: 'succeeded', version: 9 })];
    await act(() => client.invalidateQueries({ queryKey: OPERATIONS_KEY }));
    expect(await screen.findByText('2 in storage')).toBeVisible();
  });

  it('counts only the steps an earlier backup had once it succeeded', async () => {
    const steps = [
      'backup_preflight',
      'backup_start',
      'backup_observe',
      'backup_manifest',
    ].map((step) => aStep(step, 'succeeded'));
    const progress = (status: OmOperation['status']) => (
      <PbmProgress
        clusterId={CLUSTER}
        operation={anOperation({ status })}
        steps={steps}
      />
    );
    const { unmount } = renderWithClient(progress('running'));
    expect(await screen.findByText('4 of 5 steps done.')).toBeVisible();
    unmount();
    renderWithClient(progress('succeeded'));
    expect(await screen.findByText('4 of 4 steps done.')).toBeVisible();
  });

  it.each(['backup_failed', 'backup_cancelled'])(
    'offers only Dismiss after %s',
    async (reason) => {
      failedRun(reason);
      open('op-1');
      expect(await screen.findByTestId('om-backup-failure')).toHaveTextContent(
        /did not finish.*the cause in words/
      );
      await waitFor(() => expect(button('Dismiss')).toBeEnabled());
      noButton('Resume');
      noButton('Abandon');
      fireEvent.click(button('Dismiss'));
      await waitFor(() => expect(onClose).toHaveBeenCalled());
      expect(server.writes).toEqual(['POST /operations/op-1:abandon']);
    }
  );

  it.each(['start_ambiguous', 'namespaces_missing'])(
    'neither offers nor names a Resume after %s',
    async (reason) => {
      failedRun(reason);
      open('op-1');
      await waitFor(() => expect(button('Abandon')).toBeEnabled());
      noButton('Resume');
      expect(screen.getByTestId('om-backup-failure')).toHaveTextContent(
        /Until you abandon it/
      );
      expect(screen.getByRole('dialog')).not.toHaveTextContent(/resume/i);
    }
  );

  it('asks before it abandons a backup that may still run', async () => {
    failedRun('backup_stalled');
    server.onWrite = () => {
      server.operations = [anOperation({ status: 'abandoned', version: 5 })];
      return {};
    };
    open('op-1');
    expect(await screen.findByTestId('om-backup-failure')).toHaveTextContent(
      /PMM stopped watching.*Until you resume or abandon it/
    );
    await waitFor(() => expect(button('Abandon')).toBeEnabled());
    fireEvent.click(button('Abandon'));
    expect(server.writes).toEqual([]);
    expect(
      screen.getByText(
        'PBM may still be running this backup; PMM stops watching it.'
      )
    ).toBeVisible();
    fireEvent.click(button('Confirm abandon'));
    expect(
      await screen.findByText(
        /goes on without PMM watching it, and another one can start once it ends/
      )
    ).toBeVisible();
    expect(server.writes).toEqual(['POST /operations/op-1:abandon']);
  });

  it('resumes, and holds its buttons until the operation has moved on', async () => {
    failedRun('backup_stalled');
    open('op-1');
    await waitFor(() => expect(button('Resume')).toBeEnabled());
    fireEvent.click(button('Resume'));
    await waitFor(() => expect(button('Resuming…')).toBeDisabled());
    expect(button('Abandon')).toBeDisabled();
    expect(server.writes).toEqual(['POST /operations/op-1:resume']);
  });

  /** Reads the operation again, as its next poll does. */
  const moveTo = async (
    client: QueryClient,
    overrides: Partial<OmOperation>
  ) => {
    server.operations = [anOperation(overrides)];
    await act(() => client.invalidateQueries());
  };

  const refuse = async (label: string, verb: string, text: string) => {
    server.failing[`/operations/op-1:${verb}`] = text;
    await waitFor(() => expect(button(label)).toBeEnabled());
    fireEvent.click(button(label));
    if (label === 'Abandon') {
      fireEvent.click(button('Confirm abandon'));
    }
    expect(await screen.findByText(text)).toBeVisible();
  };

  it.each([
    ['Resume', 'resume', 'backup_stalled'],
    ['Abandon', 'abandon', 'backup_stalled'],
    ['Dismiss', 'abandon', 'backup_failed'],
  ])(
    'keeps the refusal of %s while the operation runs, and drops it once that fails',
    async (label, verb, reason) => {
      const client = newClient();
      failedRun(reason);
      open('op-1', client);
      await waitFor(() => expect(button(label)).toBeEnabled());
      onClose.mockClear();
      await refuse(label, verb, 'the operation has changed');

      await moveTo(client, { status: 'queued', version: 5 });
      expect(await screen.findByText(RUNNING_NOTE)).toBeVisible();
      await moveTo(client, {
        status: 'running',
        version: 6,
        started_at: '2026-12-24T10:00:00Z',
      });
      expect(await screen.findByText(/Running for/)).toBeVisible();
      expect(screen.getByText('the operation has changed')).toBeVisible();
      expect(
        screen.getByText(new RegExp(`Could not ${verb} the operation`))
      ).toBeVisible();

      await moveTo(client, {
        status: 'failed',
        version: 7,
        failure_reason: reason,
      });
      expect(await screen.findByTestId('om-backup-failure')).toBeVisible();
      expect(screen.queryByText('the operation has changed')).toBeNull();
      expect(button(label)).toBeEnabled();
      expect(onClose).not.toHaveBeenCalled();
    }
  );

  it.each([
    ['Cancel backup', 'cancel', 'cancelled'],
    ['Cancel backup', 'cancel', 'succeeded'],
    ['Abandon', 'abandon', 'abandoned'],
    ['Resume', 'resume', 'succeeded'],
  ] as const)(
    'shows no refusal of %s (%s) on an operation that is %s',
    async (label, verb, status) => {
      const client = newClient();
      if (verb === 'cancel') {
        server.operations = [anOperation({ status: 'checking' })];
      } else {
        failedRun('backup_stalled');
      }
      open('op-1', client);
      await refuse(label, verb, 'the operation has changed');
      await moveTo(client, { status, version: 9 });
      await waitFor(() => noButton(label));
      expect(screen.queryByText('the operation has changed')).toBeNull();
    }
  );

  it('keeps the refusal of a cancel while the backup runs, and drops it once it succeeded', async () => {
    const client = newClient();
    server.operations = [anOperation({ status: 'checking' })];
    open('op-1', client);
    await waitFor(() => expect(button('Cancel backup')).toBeEnabled());
    onClose.mockClear();
    await refuse('Cancel backup', 'cancel', 'it already runs');
    await moveTo(client, { version: 2 });
    expect(await screen.findByText(RUNNING_NOTE)).toBeVisible();
    expect(screen.getByText('it already runs')).toBeVisible();
    await moveTo(client, { status: 'succeeded', version: 3 });
    await waitFor(() => expect(screen.queryByText(RUNNING_NOTE)).toBeNull());
    expect(screen.queryByText('it already runs')).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('reads the operation again after a refused cancel', async () => {
    server.operations = [anOperation({ status: 'checking' })];
    open('op-1');
    await waitFor(() => expect(button('Cancel backup')).toBeEnabled());
    server.operations = [anOperation({ version: 2 })];
    await refuse('Cancel backup', 'cancel', 'it already runs');
    expect(await screen.findByText(RUNNING_NOTE)).toBeVisible();
  });

  it('drops a refusal when the operation failed again without a read of it running', async () => {
    const client = newClient();
    failedRun('backup_stalled');
    open('op-1', client);
    await refuse('Resume', 'resume', 'someone resumed it');
    const failAgain = async (version: number, detail: string) => {
      await moveTo(client, {
        status: 'failed',
        version,
        failure_reason: 'backup_stalled',
        error_detail: detail,
      });
      expect(await screen.findByText(new RegExp(detail))).toBeVisible();
    };
    await failAgain(6, 'the second cause');
    expect(screen.getByText('someone resumed it')).toBeVisible();
    await failAgain(8, 'the third cause');
    expect(screen.queryByText('someone resumed it')).toBeNull();
  });

  it('says nothing of an action refused after a later one was accepted', async () => {
    const client = newClient();
    failedRun('backup_stalled');
    open('op-1', client);
    await waitFor(() => expect(button('Resume')).toBeEnabled());
    const answer = globalThis.fetch;
    let refuseResume = () => {};
    vi.stubGlobal('fetch', (input: string, init?: RequestInit) =>
      input.endsWith(':resume')
        ? new Promise<Response>((resolve) => {
            refuseResume = () =>
              resolve(
                new Response(JSON.stringify({ message: 'too late' }), {
                  status: 409,
                })
              );
          })
        : answer(input, init)
    );
    fireEvent.click(button('Resume'));
    await waitFor(() => expect(button('Resuming…')).toBeDisabled());

    await moveTo(client, {
      status: 'failed',
      version: 6,
      failure_reason: 'backup_stalled',
    });
    await waitFor(() => expect(button('Abandon')).toBeEnabled());
    fireEvent.click(button('Abandon'));
    fireEvent.click(button('Confirm abandon'));
    await waitFor(() =>
      expect(server.writes).toEqual(['POST /operations/op-1:abandon'])
    );

    const reads = server.reads.length;
    await act(async () => refuseResume());
    await waitFor(() => expect(server.reads.length).toBeGreaterThan(reads));
    await waitFor(() => expect(button('Resume')).toBeVisible());
    expect(screen.queryByText('too late')).toBeNull();
  });

  it('shows only the refusal of the latest action', async () => {
    failedRun('backup_stalled');
    open('op-1');
    await refuse('Resume', 'resume', 'no resume now');
    await refuse('Abandon', 'abandon', 'no abandon now');
    expect(screen.queryByText('no resume now')).toBeNull();

    server.failing = {};
    await waitFor(() => expect(button('Resume')).toBeEnabled());
    fireEvent.click(button('Resume'));
    await waitFor(() =>
      expect(screen.queryByText('no abandon now')).toBeNull()
    );
  });

  it('counts the ready agents without an arbiter', async () => {
    server.summaries = [
      aSummary({
        agents: [
          { host: 'a', version: '', role: 'P', ok: true, storage_error: false },
          { host: 'b', version: '', role: 'A', ok: false, storage_error: true },
        ],
      }),
    ];
    open();
    expect(await screen.findByText(/1 of 1 ready/)).toBeVisible();
  });

  it('offers Resume even when the cluster summary cannot be read', async () => {
    failedRun('backup_stalled');
    server.failing['/clusters/pbmSummaries'] = 'summaries are down';
    open('op-1');
    await waitFor(() => expect(button('Resume')).toBeEnabled());
  });

  it('acts on no state an earlier dialog left', async () => {
    const client = newClient();
    failedRun('backup_stalled');
    const first = open('op-1', client);
    await waitFor(() => expect(button('Resume')).toBeEnabled());
    first.unmount();

    server.operations = [anOperation({ version: 5 })];
    open('op-1', client);
    expect(button('Resume')).toBeDisabled();
    await waitFor(() => noButton('Resume'));
    expect(screen.getByText(/cannot be stopped from PMM yet/)).toBeVisible();
  });

  it.each([
    ['resume', 'running', /cannot be stopped from PMM yet/],
    ['abandon', 'abandoned', /The operation is abandoned/],
  ] as const)('follows a %s made elsewhere', async (_what, status, text) => {
    vi.useFakeTimers();
    failedRun('backup_stalled');
    open('op-1');
    const settle = async (ms: number) => {
      await act(() => vi.advanceTimersByTimeAsync(ms));
      await act(() => vi.advanceTimersByTimeAsync(1));
    };
    await settle(10);
    fireEvent.click(button('Abandon'));
    expect(button('Confirm abandon')).toBeEnabled();

    server.operations = [anOperation({ status, version: 5 })];
    await settle(10_000);
    expect(screen.getByText(text)).toBeVisible();
    noButton('Confirm abandon');
    noButton('Resume');
  });

  it('asks again for an abandon of an operation that failed anew', async () => {
    vi.useFakeTimers();
    failedRun('backup_stalled');
    open('op-1');
    const settle = async (ms: number) => {
      await act(() => vi.advanceTimersByTimeAsync(ms));
      await act(() => vi.advanceTimersByTimeAsync(1));
    };
    await settle(10);
    fireEvent.click(button('Abandon'));
    failedRun('backup_missing', { version: 6 });
    await settle(10_000);
    noButton('Confirm abandon');
    expect(button('Abandon')).toBeEnabled();
  });

  it('says that a read failed above the state it knows, and still acts', async () => {
    const client = newClient();
    failedRun('backup_stalled');
    const first = open('op-1', client);
    await waitFor(() => expect(button('Resume')).toBeEnabled());
    first.unmount();

    server.failing['/operations/op-1'] = 'no answer';
    open('op-1', client);
    const error = await screen.findByText('no answer');
    const failure = screen.getByTestId('om-backup-failure');
    expect(
      error.compareDocumentPosition(failure) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
    expect(button('Resume')).toBeEnabled();
    expect(button('Abandon')).toBeEnabled();
  });

  it('can read an operation again that it could not read', async () => {
    failedRun('backup_stalled');
    server.failing['/operations/op-1'] = 'no answer';
    open('op-1');
    expect(await screen.findByText('no answer')).toBeVisible();
    noButton('Resume');
    server.failing = {};
    fireEvent.click(button('Try again'));
    expect(await screen.findByRole('button', { name: 'Resume' })).toBeVisible();
  });

  it('shows what a member needs when PMM cannot become root', async () => {
    server.operations = [
      anOperation({
        status: 'failed',
        error_code: 'agent_cannot_elevate',
        failure_reason: 'agent_cannot_elevate',
      }),
    ];
    open('op-1');
    await waitFor(() => expect(button('Re-check')).toBeEnabled());
    expect(screen.getByText(/cannot become root/)).toBeVisible();
  });
});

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

import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { RestoreDialog } from '../src/components/RestoreDialog';
import type { OmOperation, OmRestore } from '../src/types';
import { asReadOnlyReader } from './auth';
import {
  CLUSTER,
  aStep,
  aSummary,
  anOperation,
  renderWithClient,
  resetServer,
  server,
} from './backupServer';
import {
  PHRASE,
  RESTORE,
  aComparison,
  aReport,
  aRestore,
  differences,
} from './restoreFixtures';

beforeEach(resetServer);
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const button = (name: string | RegExp) =>
  screen.queryByRole('button', { name });
const press = (name: string) =>
  fireEvent.click(screen.getByRole('button', { name }));

const show = (
  operation: Partial<OmOperation>,
  restore: Partial<OmRestore> = {},
  others: OmOperation[] = []
) => {
  server.operations = [
    ...others,
    anOperation({
      id: RESTORE,
      kind: 'restore.run',
      version: 7,
      started_at: new Date(Date.now() - 4 * 60 * 1000 - 5000).toISOString(),
      ...operation,
    }),
  ];
  server.answers[`/restores/${RESTORE}`] = aRestore(restore);
  const onChooseBackup = vi.fn();
  const { unmount } = renderWithClient(
    <RestoreDialog
      clusterId={CLUSTER}
      clusterName="orders"
      operationId={RESTORE}
      onChooseBackup={onChooseBackup}
      onClose={vi.fn()}
    />
  );
  return { onChooseBackup, unmount };
};

describe('a running restore', () => {
  const running = (restore: Partial<OmRestore> = {}) => {
    server.steps = [
      aStep('restore_guard_on', 'succeeded'),
      aStep('restore_observe', 'running'),
    ];
    show({ status: 'running' }, { state: 'RESTORE_STATE_RUNNING', ...restore });
  };

  it('says what it does and for how long, and cannot be cancelled', async () => {
    running();
    expect(await screen.findByTestId('om-restore-step')).toHaveTextContent(
      /^Waiting for PBM to finish the restore. Running for 4m/
    );
    expect(screen.getByText(/This cannot be cancelled/)).toHaveTextContent(
      /Monitoring of this cluster is off/
    );
    expect(screen.queryByText(/old data is being replaced/)).toBeNull();
    expect(screen.getAllByRole('button').map((b) => b.textContent)).toEqual([
      'Close',
    ]);
  });

  it('warns once data is dropped, and shows clients that connected', async () => {
    running({
      data_dropped: true,
      clients: [{ application: 'web', user: '', connections: 2, active: 1 }],
    });
    expect(await screen.findByText(/old data is being replaced/)).toBeVisible();
    expect(screen.getByTestId('om-restore-clients')).toHaveTextContent(
      /connected during the restore.*web/
    );
  });

  it.each([
    [{ waits_for: 'orders-2' }, /waits for orders-2/],
    [{ silent: true }, /lost sight of the restore/],
  ])('says what it is not sure of: %o', async (restore, text) => {
    running(restore);
    expect(await screen.findByTestId('om-restore-unsure')).toHaveTextContent(
      text
    );
  });

  it('says when PMM does not know whether PBM started it', async () => {
    server.steps = [
      { ...aStep('restore_start', 'unknown'), dispatched_at: null },
    ];
    show(
      { status: 'running' },
      {
        state: 'RESTORE_STATE_SENDING',
        sent_at: new Date(Date.now() - 3 * 60 * 1000).toISOString(),
      }
    );
    expect(await screen.findByTestId('om-restore-unsure')).toHaveTextContent(
      'PMM does not know yet whether PBM started the restore.'
    );
  });

  it('keeps the steps when the restore cannot be read', async () => {
    server.failing[`/restores/${RESTORE}`] = 'no answer';
    running();
    expect(await screen.findByText('no answer')).toBeVisible();
    expect(screen.getByTestId('om-restore-step')).toBeVisible();
    expect(button('Try again')).toBeEnabled();
  });
});

describe('a finished restore', () => {
  const ACCOUNTS = {
    code: 'accounts_not_compared',
    blocking: false,
    text: 'only names',
  };

  it('is plainly done, and always speaks of the users', async () => {
    show(
      { status: 'succeeded' },
      {
        state: 'RESTORE_STATE_DONE',
        data_dropped: true,
        warnings: [ACCOUNTS],
        comparison: aComparison(),
      }
    );
    const done = await screen.findByTestId('om-restore-done');
    expect(done).toHaveTextContent(
      /^The restore is done\. The cluster is back/
    );
    expect(done).toHaveClass('MuiAlert-colorSuccess');
    expect(screen.getByTestId('om-restore-users')).toHaveTextContent(
      /are those of the backup.*Applications can write now: check the users first/
    );
    expect(screen.queryByTestId('om-restore-warnings')).toBeNull();
    expect(screen.queryByTestId('om-restore-clients')).toBeNull();
    expect(screen.getByText(/PMM compared .* not documents\.$/)).toBeVisible();
    expect(document.body.textContent).not.toMatch(/data match/i);
  });

  it('names the applications that were connected meanwhile', async () => {
    show(
      { status: 'succeeded' },
      {
        state: 'RESTORE_STATE_DONE',
        warnings: [
          { code: 'clients_during_restore', blocking: false, text: 'seen' },
        ],
        clients: [
          { application: 'web', user: 'shop', connections: 2, active: 1 },
        ],
      }
    );
    await screen.findByTestId('om-restore-done');
    expect(screen.getByTestId('om-restore-warnings')).toHaveTextContent('seen');
    expect(screen.getByTestId('om-restore-clients')).toHaveTextContent(
      /connected during the restore.*web.*shop/
    );
  });

  it('waits for the read that belongs to its end', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    show({ status: 'running' }, { state: 'RESTORE_STATE_RUNNING' });
    await screen.findByTestId('om-restore-step');
    let release = (_restore: OmRestore) => {};
    server.answers[`/restores/${RESTORE}`] = new Promise<OmRestore>(
      (resolve) => {
        release = resolve;
      }
    );
    server.operations = [
      { ...server.operations[0], status: 'succeeded', version: 8 },
    ];
    await act(() => vi.advanceTimersByTimeAsync(4000));
    expect(
      await screen.findByLabelText('Reading how the restore ended')
    ).toBeVisible();
    expect(screen.queryByTestId('om-restore-done')).toBeNull();
    release(
      aRestore({
        state: 'RESTORE_STATE_DONE',
        warnings: [{ code: 'x', blocking: false, text: 'look here' }],
      })
    );
    expect(await screen.findByText('look here')).toBeVisible();
  });

  it('is not plainly done for an admin who cannot see what to check', async () => {
    server.failing[`/restores/${RESTORE}`] = 'no answer';
    show({ status: 'succeeded' });
    const done = await screen.findByTestId('om-restore-done');
    expect(done).toHaveTextContent(
      'The restore is done, but PMM could not read what to check.'
    );
    expect(done).toHaveClass('MuiAlert-colorWarning');
  });

  it('leaves what to check to an admin when a viewer looks', async () => {
    asReadOnlyReader();
    show({ status: 'succeeded' });
    const done = await screen.findByTestId('om-restore-done');
    expect(done).toHaveTextContent(
      'The restore is done. An admin can see what to check.'
    );
    expect(done).toHaveClass('MuiAlert-colorInfo');
  });

  it('lists what to check, and does not claim that applications can write', async () => {
    show(
      { status: 'succeeded' },
      {
        state: 'RESTORE_STATE_DONE',
        write_block: 'WRITE_BLOCK_STATE_ON',
        warnings: [
          ACCOUNTS,
          { code: 'renames_unknown', blocking: false, text: 'could\u202e not' },
        ],
        comparison: aComparison({
          result: 'RESTORE_COMPARISON_RESULT_DIFFERS',
          namespaces_missing: differences(['shop.a']),
        }),
      }
    );
    const done = await screen.findByTestId('om-restore-done');
    expect(done).toHaveTextContent(/but check the points below/);
    expect(done).toHaveClass('MuiAlert-colorWarning');
    expect(screen.getByTestId('om-restore-warnings')).toHaveTextContent(
      /^couldU\+202E not$/
    );
    expect(screen.getByTestId('om-restore-users')).not.toHaveTextContent(
      /can write now/
    );
    press('Differences');
    expect(screen.getByText('Collections that are missing (1)')).toBeVisible();
  });
});

const WRITING = {
  can_resume: true,
  can_restore_again: true,
  write_block: 'WRITE_BLOCK_STATE_ON',
} as const;

describe('a failed restore', () => {
  it('says what happened, how the data and writes are, and what to do', async () => {
    server.summaries = [
      aSummary({ partly_restored_since: '2026-12-24T10:00:00Z' }),
    ];
    const { onChooseBackup } = show(
      {
        status: 'failed',
        failure_reason: 'restore_failed',
        error_detail: 'PBM stopped',
      },
      {
        ...WRITING,
        can_resume: false,
        state: 'RESTORE_STATE_FAILED',
        data_dropped: true,
        error_namespace: 'shop.a\nb',
      }
    );
    expect(await screen.findByTestId('om-restore-data')).toHaveTextContent(
      /Partly restored: do not use this cluster\.$/
    );
    const what = screen.getByTestId('om-restore-failure');
    expect(what).toHaveTextContent('PBM stopped');
    expect(what).toHaveTextContent('The restore stopped at shop.aU+000Ab.');
    expect(screen.getByTestId('om-restore-writes')).toHaveTextContent(
      /write block is on: applications cannot write, except/
    );
    expect(screen.getByTestId('om-restore-actions')).toHaveTextContent(
      /Restore again: .*Allow writes: .*Abandon: /
    );
    expect(button('Resume')).toBeNull();
    expect(button('Restore again')).toHaveClass('MuiButton-contained');
    await waitFor(() => expect(button('Restore again')).toBeEnabled());
    press('More actions for this restore');
    expect(screen.getByRole('menuitem', { name: 'Abandon' })).toBeVisible();
    fireEvent.keyDown(screen.getByRole('menu'), { key: 'Escape' });
    await waitFor(() => expect(button('Restore again')).toBeVisible());
    press('Restore again');
    expect(onChooseBackup).toHaveBeenCalled();
    expect(server.writes).toEqual([]);
  });

  it.each([
    [
      'may still run',
      { state: 'RESTORE_STATE_UNKNOWN', may_be_writing: true },
      'PMM does not know whether the restore finished.',
    ],
    [
      'finished before the work after it failed',
      { state: 'RESTORE_STATE_DONE', data_dropped: true },
      'The restore itself finished, but the work after it did not.',
    ],
    ['ended', { state: 'RESTORE_STATE_FAILED' }, 'The restore did not finish.'],
    [
      'never started',
      { state: 'RESTORE_STATE_PLANNED' },
      'The restore did not start.',
    ],
  ] as const)('says first that it %s', async (_what, restore, text) => {
    show({ status: 'failed' }, { ...WRITING, ...restore });
    const said = await screen.findByTestId('om-restore-failure');
    expect(said.querySelector('p')).toHaveTextContent(text);
  });

  it('warns that it may still be writing beside Allow writes', async () => {
    show(
      { status: 'failed' },
      { ...WRITING, state: 'RESTORE_STATE_UNKNOWN', may_be_writing: true }
    );
    expect(await screen.findByTestId('om-restore-actions')).toHaveTextContent(
      /does not repair the data\. The restore may still be writing\./
    );
  });

  it('tells a viewer that the cluster is partly restored', async () => {
    asReadOnlyReader();
    server.summaries = [
      aSummary({ partly_restored_since: '2026-12-24T10:10:00Z' }),
    ];
    show({ status: 'failed' }, WRITING);
    expect(await screen.findByTestId('om-restore-data')).toHaveTextContent(
      'Partly restored: do not use this cluster.'
    );
    expect(screen.getByTestId('om-restore-failure')).toHaveTextContent(
      'The restore failed.'
    );
  });

  it('resumes', async () => {
    show(
      { status: 'failed', failure_reason: 'start_unknown' },
      { ...WRITING, state: 'RESTORE_STATE_UNKNOWN', may_be_writing: true }
    );
    await waitFor(() => expect(button('Resume')).toBeEnabled());
    press('Resume');
    await waitFor(() =>
      expect(server.writes).toEqual([`POST /operations/${RESTORE}:resume`])
    );
    expect(server.bodies).toEqual([{ version: 7 }]);
  });

  it('names what blocked the start', async () => {
    server.answers[`/restoreChecks/${RESTORE}`] = aReport({
      findings: [
        { code: 'member_down', blocking: true, text: 'orders-2 is away' },
        { code: 'x', blocking: false, text: 'not this' },
      ],
    });
    show({ status: 'failed', failure_reason: 'restore_not_ready' }, WRITING);
    expect(await screen.findByTestId('om-restore-blocking')).toHaveTextContent(
      /^orders-2 is away$/
    );
  });

  it('names databases made since the check', async () => {
    server.answers[`/restoreChecks/${RESTORE}`] = aReport({
      comparison: aComparison({
        databases_dropped: [{ name: 'late', size_bytes: null }],
      }),
    });
    show({ status: 'failed', failure_reason: 'databases_changed' }, WRITING);
    expect(
      await screen.findByTestId('om-restore-new-databases')
    ).toHaveTextContent('New since the check: late');
  });

  it("waits for PMM's own lift of the write block", async () => {
    show(
      { status: 'failed', failure_reason: 'users_not_restored' },
      { ...WRITING, state: 'RESTORE_STATE_DONE', can_resume: false },
      [
        anOperation({
          id: 'lift',
          kind: 'cluster.allow_writes',
          trigger: 'policy',
        }),
      ]
    );
    await waitFor(() => expect(button('Abandon')).toBeEnabled());
    expect(button('Resume')).toBeDisabled();
    expect(screen.getByTestId('om-restore-actions')).toHaveTextContent(
      /PMM is allowing writes again. Try again in a moment/
    );
  });

  it('leads to a newer restore that holds it up', async () => {
    const newer = anOperation({
      id: 'res-2',
      kind: 'restore.run',
      status: 'running',
      created_at: '2099-01-01T00:00:00Z',
    });
    server.answers['/restores/res-2'] = aRestore({ operation_id: 'res-2' });
    show({ status: 'failed', failure_reason: 'restore_failed' }, WRITING, [
      newer,
    ]);
    expect(await screen.findByTestId('om-restore-other')).toHaveTextContent(
      /newer restore of this cluster is open/
    );
    press('Show');
    expect(await screen.findByTestId('om-restore-step')).toBeVisible();
  });

  it('shows a viewer the state and no action', async () => {
    asReadOnlyReader();
    show({ status: 'failed', error_detail: 'PBM stopped' }, WRITING);
    expect(await screen.findByTestId('om-restore-failure')).toHaveTextContent(
      'PBM stopped'
    );
    expect(screen.queryByTestId('om-restore-actions')).toBeNull();
    expect(screen.getAllByRole('button').map((b) => b.textContent)).toEqual([
      'Close',
    ]);
    expect(server.reads.join()).not.toMatch(/restores|restoreChecks/);
  });
});

describe('an abandon', () => {
  const box = () =>
    screen.queryByRole('checkbox', {
      name: 'Allow applications to write again',
    });
  const openAbandon = async (restore: Partial<OmRestore>) => {
    show(
      { status: 'failed', failure_reason: 'start_unknown' },
      { state: 'RESTORE_STATE_UNKNOWN', can_resume: true, ...restore }
    );
    await waitFor(() => expect(button('Abandon')).toBeEnabled());
    press('Abandon');
  };
  const send = async () => {
    press('Abandon restore');
    await waitFor(() => expect(server.bodies).toHaveLength(1));
    return server.bodies[0];
  };
  const typePhrase = () =>
    fireEvent.change(screen.getByPlaceholderText(PHRASE), {
      target: { value: PHRASE },
    });

  it.each([
    ['unchanged data', {}, /undo anything\.$/],
    [
      'dropped data',
      { data_dropped: true },
      /stays marked as partly restored, and backups stay refused\.$/,
    ],
    [
      'a restore that may go on',
      { may_be_writing: true },
      /anything\. The cluster may be only partly restored, so PMM marks it and refuses backups until a restore succeeds or somebody marks it as repaired\.$/,
    ],
    [
      'dropped data and a restore that may go on',
      { data_dropped: true, may_be_writing: true },
      /stays marked as partly restored, and backups stay refused\.$/,
    ],
  ])('says what it leaves with %s', async (_what, restore, text) => {
    await openAbandon(restore);
    expect(
      screen.getByTestId('om-restore-abandon').querySelector('.MuiAlert-root')
    ).toHaveTextContent(text);
    if ('may_be_writing' in restore) {
      expect(screen.getByTestId('om-restore-restart-agents')).toHaveTextContent(
        /^The restore may go on without PMM\. Restart pbm-agent on every member that holds data right away, and before writes are allowed\./
      );
    } else {
      expect(screen.queryByTestId('om-restore-restart-agents')).toBeNull();
    }
  });

  it('keeps saying to restart pbm-agent once it was abandoned', async () => {
    server.summaries = [
      aSummary({
        partly_restored_since: '2026-12-24T10:10:00Z',
        partly_restored_uncertain: true,
      }),
    ];
    show(
      { status: 'abandoned' },
      { state: 'RESTORE_STATE_UNKNOWN', may_be_writing: true }
    );
    expect(
      await screen.findByTestId('om-restore-restart-agents')
    ).toHaveTextContent(/^Restart pbm-agent on every member/);
    await waitFor(() =>
      expect(screen.getByTestId('om-restore-data')).toHaveTextContent(
        /This cluster may be only partly restored: do not use it\./
      )
    );
  });

  it('starts the box as the server would decide, and sends it', async () => {
    await openAbandon({ ...WRITING, abandon_allows_writes: true });
    expect(box()).toBeChecked();
    expect(button('Abandon restore')).toBeDisabled();
    typePhrase();
    expect(await send()).toEqual({
      version: 7,
      confirm_phrase: PHRASE,
      allow_writes: true,
    });
  });

  it('says why writes stay blocked, and sends that too', async () => {
    await openAbandon({
      ...WRITING,
      write_block_stays_reason: 'data_may_have_changed',
    });
    expect(box()).not.toBeChecked();
    expect(screen.getByText(/write block stays on/)).toHaveTextContent(
      "PMM's write block stays on until somebody allows writes. The data may have changed."
    );
    typePhrase();
    expect(await send()).toMatchObject({ allow_writes: false });
  });

  it.each([
    ['may still write', { may_be_writing: true }, /may still be writing/],
    ['dropped data', { data_dropped: true }, /only partly restored/],
    [
      'did both',
      { may_be_writing: true, data_dropped: true },
      /only partly restored, and the restore may still be writing/,
    ],
  ])('warns about allowed writes when it %s', async (_what, restore, text) => {
    await openAbandon({ ...WRITING, ...restore });
    expect(screen.queryByTestId('om-restore-writes-risk')).toBeNull();
    fireEvent.click(box()!);
    expect(screen.getByTestId('om-restore-writes-risk')).toHaveTextContent(
      text
    );
  });

  it('warns about allowed writes on what an earlier restore left', async () => {
    server.summaries = [
      aSummary({ partly_restored_since: '2026-12-24T10:10:00Z' }),
    ];
    await openAbandon({ ...WRITING, abandon_allows_writes: true });
    await waitFor(() =>
      expect(screen.getByTestId('om-restore-writes-risk')).toHaveTextContent(
        /only partly restored from an earlier restore\.$/
      )
    );
  });

  it('says that a finished restore counts as partly restored', async () => {
    await openAbandon({
      ...WRITING,
      state: 'RESTORE_STATE_DONE',
      data_dropped: true,
      abandon_allows_writes: true,
    });
    expect(screen.getByTestId('om-restore-writes-risk')).toHaveTextContent(
      /counts as partly restored\.$/
    );
  });

  it('does not warn about allowed writes when the data is unchanged', async () => {
    await openAbandon({ ...WRITING, abandon_allows_writes: true });
    expect(screen.queryByTestId('om-restore-writes-risk')).toBeNull();
  });

  it('asks nothing about writes when PMM blocks none, nor a phrase when none is set', async () => {
    await openAbandon({ confirm_phrase: '' });
    expect(box()).toBeNull();
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(await send()).toEqual({ version: 7 });
  });

  it("shows the server's refusal in place", async () => {
    await openAbandon({ confirm_phrase: '' });
    server.failing[`/operations/${RESTORE}:abandon`] = 'a lift is open';
    press('Abandon restore');
    expect(await screen.findByText('a lift is open')).toBeVisible();
    expect(screen.getByTestId('om-restore-abandon')).toBeVisible();
  });

  const abandonWith = async (
    answer: object,
    write_block: OmRestore['write_block']
  ) => {
    await openAbandon({ ...WRITING, confirm_phrase: '' });
    server.onWrite = () => {
      server.operations = [
        { ...server.operations[0], status: 'abandoned', version: 8 },
        ...('allow_writes_operation_id' in answer
          ? [anOperation({ id: 'lift', kind: 'cluster.allow_writes' })]
          : []),
      ];
      server.answers[`/restores/${RESTORE}`] = aRestore({ write_block });
      return { operation: server.operations[0], ...answer };
    };
    press('Abandon restore');
    expect(await screen.findByText(/The restore is abandoned/)).toBeVisible();
  };

  it('asks for a restart of the agents only until the cluster is marked as repaired', async () => {
    const lost: Partial<OmRestore> = {
      state: 'RESTORE_STATE_UNKNOWN',
      may_be_writing: true,
    };
    const abandoned = { status: 'abandoned' } as const;
    const { unmount } = show(abandoned, lost);
    expect(
      await screen.findByTestId('om-restore-restart-agents')
    ).toBeVisible();
    unmount();

    show(abandoned, lost, [
      anOperation({
        id: 'mark',
        kind: 'cluster.mark_repaired',
        status: 'succeeded',
        created_at: '2099-01-01T00:00:00Z',
      }),
    ]);
    expect(
      await screen.findByText(/The cluster was marked as repaired afterwards/)
    ).toBeVisible();
    expect(screen.queryByTestId('om-restore-restart-agents')).toBeNull();
    expect(screen.queryByText(/may still run/)).toBeNull();
  });

  it('follows the lift it started', async () => {
    await abandonWith(
      { allow_writes_operation_id: 'lift' },
      'WRITE_BLOCK_STATE_ON'
    );
    expect(
      await screen.findByText('PMM is allowing writes again.')
    ).toBeVisible();
    expect(button('Allow writes')).toBeNull();
  });

  it('offers to allow writes when the block was kept', async () => {
    await abandonWith({ write_block_kept: true }, 'WRITE_BLOCK_STATE_ON');
    expect(
      await screen.findByText(/write block is on: applications cannot/)
    ).toBeVisible();
    expect(button('Allow writes')).toBeEnabled();
  });

  it('says nothing about writes when there was no block', async () => {
    await abandonWith({}, 'WRITE_BLOCK_STATE_OFF');
    await screen.findByTestId('om-restore-data');
    expect(screen.queryByText(/write/)).toBeNull();
  });

  it('still says why an abandoned restore failed', async () => {
    show({ status: 'abandoned', error_detail: 'PBM refused to start it' });
    expect(await screen.findByTestId('om-pbm-failure-cause')).toHaveTextContent(
      'Cause: PBM refused to start it'
    );
  });

  it('shows the lift of somebody else, and sees when writes are allowed', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    show({ status: 'abandoned' }, { write_block: 'WRITE_BLOCK_STATE_ON' });
    expect(
      await screen.findByText(/write block is on: applications cannot/)
    ).toBeVisible();
    const lift = anOperation({ id: 'lift', kind: 'cluster.allow_writes' });
    server.operations = [lift, ...server.operations];
    await act(() => vi.advanceTimersByTimeAsync(31000));
    expect(
      await screen.findByText('PMM is allowing writes again.')
    ).toBeVisible();
    expect(
      screen.queryByText(/write block is on: applications cannot/)
    ).toBeNull();
    server.operations = [
      { ...lift, status: 'succeeded' },
      server.operations[1],
    ];
    server.answers[`/restores/${RESTORE}`] = aRestore();
    await act(() => vi.advanceTimersByTimeAsync(31000));
    expect(
      screen.queryByText(/write block is on: applications cannot/)
    ).toBeNull();
    expect(button('Allow writes')).toBeNull();
  });

  it.each(['WRITE_BLOCK_STATE_ON', 'WRITE_BLOCK_STATE_UNKNOWN'] as const)(
    'offers to allow writes after a lift that failed, %s',
    async (block) => {
      await abandonWith({ allow_writes_operation_id: 'lift' }, block);
      server.operations = [
        server.operations[0],
        { ...server.operations[1], status: 'abandoned', error_detail: 'why' },
      ];
      expect(
        await screen.findByText(/could not allow writes again/, undefined, {
          timeout: 5000,
        })
      ).toHaveTextContent('why');
      expect(button('Allow writes')).toBeEnabled();
    }
  );

  it('forgets a lift that failed once a later one allowed writes', async () => {
    await abandonWith(
      { allow_writes_operation_id: 'lift' },
      'WRITE_BLOCK_STATE_ON'
    );
    const [abandoned, first] = server.operations;
    const failedLift = { ...first, status: 'abandoned' } as OmOperation;
    server.operations = [abandoned, failedLift];
    await screen.findByText(/could not allow writes again/, undefined, {
      timeout: 5000,
    });
    const second = anOperation({
      id: 'lift-2',
      kind: 'cluster.allow_writes',
      status: 'awaiting_confirmation',
    });
    server.onWrite = (write) => {
      if (write.endsWith(':confirm')) {
        server.operations = [
          { ...second, status: 'succeeded', version: 9 },
          abandoned,
          failedLift,
        ];
        server.answers[`/restores/${RESTORE}`] = aRestore();
        return {};
      }
      server.operations = [second, abandoned, failedLift];
      return { operation_id: 'lift-2', restore_may_be_writing: false };
    };
    press('Allow writes');
    await screen.findByText(/does not repair the data/);
    await waitFor(() => expect(button('Allow writes')).toBeEnabled());
    press('Allow writes');
    await waitFor(() => expect(button('Allow writes')).toBeNull());
    press('Close');
    expect(await screen.findByText('The restore is abandoned.')).toBeVisible();
    await waitFor(() =>
      expect(screen.queryByText(/could not allow writes again/)).toBeNull()
    );
    expect(button('Allow writes')).toBeNull();
  });

  it('says when it cannot read the lift', async () => {
    server.failing['/operations/lift'] = 'no answer';
    await abandonWith(
      { allow_writes_operation_id: 'lift' },
      'WRITE_BLOCK_STATE_ON'
    );
    expect(await screen.findByText('no answer')).toBeVisible();
    expect(screen.queryByText('PMM is allowing writes again.')).toBeNull();
  });

  it('leads to the restore that replaced it', async () => {
    server.answers['/restores/res-2'] = aRestore({ operation_id: 'res-2' });
    show({ status: 'abandoned', superseded_by: 'res-2' }, {}, [
      anOperation({ id: 'res-2', kind: 'restore.run', status: 'running' }),
    ]);
    expect(
      await screen.findByText('Replaced by a newer restore.')
    ).toBeVisible();
    press('Show');
    expect(await screen.findByTestId('om-restore-step')).toBeVisible();
  });
});

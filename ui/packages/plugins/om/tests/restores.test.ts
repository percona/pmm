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

import { describe, expect, it } from 'vitest';
import {
  blockStaysText,
  doneWarnings,
  newDatabases,
  repairedAfter,
  restoreOutcome,
  unsureText,
  writesText,
} from '../src/restores';
import type { OmOperation, OmRestore, OmRestoreState } from '../src/types';
import { anOperation } from './backupServer';
import { aComparison, aReport, aRestore } from './restoreFixtures';

const failed = (failure_reason = 'restore_failed', overrides = {}) =>
  anOperation({
    kind: 'restore.run',
    status: 'failed',
    started_at: '2026-12-24T10:00:00Z',
    failure_reason,
    ...overrides,
  });

/** A restore as the server describes it in a state, with what it then takes. */
const at = (
  state: OmRestoreState,
  { data_dropped = false, ...overrides }: Partial<OmRestore> = {}
) => {
  const over = [
    'RESTORE_STATE_PLANNED',
    'RESTORE_STATE_FAILED',
    'RESTORE_STATE_LOST',
    'RESTORE_STATE_NOT_STARTED',
  ].includes(state);
  const settled = over || state === 'RESTORE_STATE_DONE';
  return aRestore({
    state,
    data_dropped,
    may_be_writing: !settled,
    can_restore_again: settled,
    can_resume: !over,
    write_block: 'WRITE_BLOCK_STATE_ON',
    ...overrides,
  });
};

const labels = (
  operation: OmOperation,
  restore: OmRestore,
  other?: OmOperation
) => {
  const { actions, more } = restoreOutcome(operation, restore, { other });
  return [actions.map((a) => a.label), more.map((a) => a.label)];
};

describe('restoreOutcome', () => {
  const DROPPED = { data_dropped: true };
  const RESUME = ['Resume', 'Abandon'];
  const AGAIN = ['Restore again', 'Abandon'];
  it.each([
    ['PLANNED', 'restore_not_ready', {}, AGAIN, ['Allow writes']],
    ['PLANNED', 'restore_waiting', {}, AGAIN, ['Allow writes']],
    ['PLANNED', 'databases_changed', {}, AGAIN, ['Allow writes']],
    ['NOT_STARTED', 'restore_not_started', {}, AGAIN, ['Allow writes']],
    [
      'FAILED',
      'restore_failed',
      DROPPED,
      ['Restore again', 'Allow writes'],
      ['Abandon'],
    ],
    [
      'LOST',
      'restore_lost',
      DROPPED,
      ['Restore again', 'Allow writes'],
      ['Abandon'],
    ],
    [
      'FAILED',
      'restore_failed',
      {},
      ['Restore again', 'Abandon'],
      ['Allow writes'],
    ],
    ['UNFENCED', 'restore_lost', DROPPED, RESUME, ['Allow writes']],
    ['UNKNOWN', 'start_unknown', {}, RESUME, ['Allow writes']],
    ['SENDING', 'agent_not_ready', {}, RESUME, ['Allow writes']],
    ['RUNNING', 'restore_waiting', DROPPED, RESUME, ['Allow writes']],
    [
      'DONE',
      'restore_check_failed',
      DROPPED,
      ['Restore again', 'Compare again'],
      ['Allow writes', 'Abandon'],
    ],
    [
      'DONE',
      'users_not_restored',
      DROPPED,
      RESUME,
      ['Restore again', 'Allow writes'],
    ],
  ])('%s with %s', (state, reason, overrides, actions, more) => {
    expect(
      labels(
        failed(reason),
        at(`RESTORE_STATE_${state}` as OmRestoreState, overrides)
      )
    ).toEqual([actions, more]);
  });

  it('gives every failure a first action, also one it does not know', () => {
    for (const reason of [
      'login_failed',
      'cluster_unreadable',
      'no_primary',
      'write_block_unavailable',
      'not_primary',
      'restore_refused',
      'start_ambiguous',
      'restore_record_gone',
      'constructor',
      '',
    ]) {
      for (const state of [
        'RESTORE_STATE_PLANNED',
        'RESTORE_STATE_UNKNOWN',
        'RESTORE_STATE_UNSPECIFIED',
      ] as const) {
        const { actions } = restoreOutcome(failed(reason), at(state));
        expect(actions[0].refusal).toBe('');
      }
    }
  });

  it('leaves out what the server would refuse', () => {
    expect(
      labels(
        failed(),
        at('RESTORE_STATE_FAILED', {
          can_restore_again: false,
          write_block: 'WRITE_BLOCK_STATE_OFF',
        })
      )
    ).toEqual([['Abandon'], []]);
    expect(
      labels(failed(), at('RESTORE_STATE_UNKNOWN', { can_resume: false }))
    ).toEqual([['Abandon'], ['Allow writes']]);
  });

  it.each([
    [false, false, false, 'This restore did not change the data.', false],
    [
      false,
      false,
      true,
      'This restore did not change the data. The cluster is still partly restored from an earlier restore.',
      true,
    ],
    [
      false,
      true,
      false,
      'PMM does not know whether the data was changed. The restore may still run.',
      true,
    ],
    [true, false, true, 'Partly restored: do not use this cluster.', true],
    [
      true,
      true,
      true,
      'Partly restored: do not use this cluster. The restore may still be writing.',
      true,
    ],
  ])(
    'data dropped %s, may be writing %s, partly restored %s',
    (data_dropped, may_be_writing, partlyRestored, data, doubtful) => {
      const outcome = restoreOutcome(
        failed(),
        aRestore({ data_dropped, may_be_writing }),
        { partlyRestored }
      );
      expect(outcome.data).toBe(data);
      expect(outcome.dataDoubtful).toBe(doubtful);
    }
  );

  const MAYBE = 'This cluster may be only partly restored: do not use it.';
  it.each([
    [
      {},
      'maybe',
      'This restore did not change the data. The cluster may still be only partly restored from an earlier restore.',
    ],
    [
      { may_be_writing: true },
      'maybe',
      `${MAYBE} PMM does not know whether the data was changed. The restore may still run.`,
    ],
    [
      { data_dropped: true },
      undefined,
      'Partly restored: do not use this cluster.',
    ],
    [
      { may_be_writing: true },
      false,
      'PMM does not know whether the data was changed. The restore may still run.',
    ],
    [
      { state: 'RESTORE_STATE_DONE', data_dropped: true },
      true,
      'PBM finished the restore, but PMM could not complete the work after it. The cluster counts as partly restored until a restore succeeds or somebody marks it as repaired.',
    ],
  ] as const)(
    'says what an abandoned restore left, %o with the mark %s',
    (restore, partlyRestored, data) => {
      const outcome = restoreOutcome(
        failed('restore_failed', { status: 'abandoned' }),
        aRestore(restore),
        { partlyRestored }
      );
      expect(outcome.data).toBe(data);
      expect(outcome.dataDoubtful).toBe(true);
    }
  );

  it.each([
    [
      { may_be_writing: true },
      'PMM does not know whether this restore changed the data.',
    ],
    [
      { data_dropped: true, may_be_writing: true },
      'This restore deleted data and PMM does not know whether it finished.',
    ],
  ])(
    'says that the cluster was marked as repaired after an unknown end, %o',
    (restore, left) => {
      const abandoned = failed('restore_lost', { status: 'abandoned' });
      const { data, dataDoubtful, repairedSince } = restoreOutcome(
        abandoned,
        aRestore(restore),
        { partlyRestored: false, repaired: true }
      );
      expect(data).toBe(
        `${left} The cluster was marked as repaired afterwards.`
      );
      expect(dataDoubtful).toBe(false);
      expect(repairedSince).toBe(true);
      // A later restore can have left the cluster partly restored again.
      expect(
        restoreOutcome(abandoned, aRestore(restore), {
          partlyRestored: 'maybe',
          repaired: true,
        }).repairedSince
      ).toBe(false);
    }
  );

  it('counts only a repair of the same cluster after the restore', () => {
    const restore = anOperation({ created_at: '2026-12-24T09:00:00Z' });
    const repair = (overrides: Partial<OmOperation> = {}) =>
      anOperation({
        id: 'mark',
        kind: 'cluster.mark_repaired',
        status: 'succeeded',
        created_at: '2026-12-24T10:00:00Z',
        ...overrides,
      });
    expect(repairedAfter(restore, [repair(), restore])).toBe(true);
    for (const other of [
      repair({ created_at: '2026-12-24T08:00:00Z' }),
      repair({ cluster_id: 'cluster-2' }),
      repair({ kind: 'cluster.allow_writes' }),
    ]) {
      expect(repairedAfter(restore, [other, restore])).toBe(false);
    }
    expect(repairedAfter(restore, undefined)).toBe(false);
  });

  it('does not doubt a cluster that was marked as repaired', () => {
    for (const state of [
      'RESTORE_STATE_FAILED',
      'RESTORE_STATE_DONE',
    ] as const) {
      const { data, dataDoubtful } = restoreOutcome(
        failed('restore_failed', { status: 'abandoned' }),
        aRestore({ state, data_dropped: true }),
        { partlyRestored: false, repaired: true }
      );
      expect(data).toMatch(/The cluster was marked as repaired afterwards\.$/);
      expect(dataDoubtful).toBe(false);
    }
  });

  it('does not call a finished restore unfinished', () => {
    const { data, dataDoubtful } = restoreOutcome(
      failed('users_not_restored'),
      at('RESTORE_STATE_DONE', { data_dropped: true })
    );
    expect(data).toMatch(/^PBM finished the restore, but PMM could not/);
    expect(dataDoubtful).toBe(true);
  });

  const refusals = (
    operation: OmOperation,
    other: OmOperation,
    restore = at('RESTORE_STATE_DONE', { can_resume: false })
  ) => {
    const { actions, more } = restoreOutcome(operation, restore, { other });
    return Object.fromEntries(
      [...actions, ...more].map(({ name, refusal }) => [name, refusal])
    );
  };
  const lift = (status: OmOperation['status']) =>
    anOperation({ id: 'lift', kind: 'cluster.allow_writes', status });

  it("waits for PMM's own lift of the write block, but can be abandoned", () => {
    const text = 'PMM is allowing writes again. Try again in a moment.';
    expect(refusals(failed(), lift('running'))).toEqual({
      resume: text,
      restore_again: text,
      allow_writes: text,
      abandon: '',
    });
  });

  it('lets an admin confirm a lift that waits', () => {
    expect(refusals(failed(), lift('awaiting_confirmation'))).toMatchObject({
      allow_writes: '',
      resume: expect.stringMatching(/awaits confirmation/),
    });
  });

  it.each(['FAILED', 'LOST', 'PLANNED', 'NOT_STARTED'])(
    'never offers a resume because of other work when the state is %s',
    (state) => {
      expect(
        refusals(
          failed(),
          lift('running'),
          at(`RESTORE_STATE_${state}` as OmRestoreState)
        )
      ).not.toHaveProperty('resume');
    }
  );

  it('says to abandon a restore that never started before PBM or its settings change', () => {
    const abandonText = (state: OmRestoreState) => {
      const { actions, more } = restoreOutcome(failed(), at(state));
      return [...actions, ...more].find(({ name }) => name === 'abandon')?.text;
    };
    const first = /Do this first if you must apply the backup settings/;
    expect(abandonText('RESTORE_STATE_PLANNED')).toMatch(first);
    expect(abandonText('RESTORE_STATE_NOT_STARTED')).toMatch(first);
    expect(abandonText('RESTORE_STATE_UNKNOWN')).not.toMatch(first);
  });

  it('is held up by another restore only as far as the server says', () => {
    const other = (status: OmOperation['status']) =>
      anOperation({ id: 'other', kind: 'restore.run', status });
    const open = 'Another restore of this cluster is open.';
    expect(refusals(failed(), other('running'))).toMatchObject({
      resume: open,
      abandon: open,
      allow_writes: open,
    });
    expect(refusals(failed(), other('failed'))).toMatchObject({
      abandon: open,
      allow_writes: '',
    });
    // One that never started waits for nothing of the earlier one.
    expect(
      restoreOutcome(
        failed('restore_not_ready', { started_at: null }),
        at('RESTORE_STATE_PLANNED'),
        { other: other('failed') }
      ).actions.map(({ refusal }) => refusal)
    ).toEqual(['', '']);
  });
});

describe('the words of a restore', () => {
  it('never takes an unknown write block for one that is off', () => {
    const partial = {
      code: 'write_block_partial',
      blocking: false,
      text: 'the cluster does not enforce authentication',
    };
    expect(
      writesText({ write_block: 'WRITE_BLOCK_STATE_ON', warnings: null })
    ).toBe(
      "PMM's write block is on: applications cannot write, except those that log in to a cluster that does not enforce authentication."
    );
    expect(
      writesText({ write_block: 'WRITE_BLOCK_STATE_ON', warnings: [partial] })
    ).toBe(
      "PMM's write block is on: only applications that log in may still write, as this cluster does not enforce authentication."
    );
    expect(
      writesText({ write_block: 'WRITE_BLOCK_STATE_OFF', warnings: [partial] })
    ).toMatch(/does not block/);
    for (const block of [
      'WRITE_BLOCK_STATE_UNKNOWN',
      'WRITE_BLOCK_STATE_UNSPECIFIED',
    ] as const) {
      expect(writesText({ write_block: block })).toMatch(/does not know/);
    }
  });

  it('explains only the reasons it knows', () => {
    expect(blockStaysText('data_may_have_changed')).toBe(
      'The data may have changed.'
    );
    expect(blockStaysText('block_kept')).toMatch(/was kept on/);
    expect(blockStaysText('earlier_restore_may_run')).toMatch(/earlier/);
    expect(blockStaysText('toString')).toBe('');
    expect(blockStaysText('')).toBe('');
  });

  it('names the databases a restore was not told to drop', () => {
    const report = aReport({
      comparison: aComparison({
        databases_dropped: [
          { name: 'shop', size_bytes: null },
          { name: 'late', size_bytes: null },
        ],
      }),
    });
    expect(newDatabases(aRestore(), report)).toEqual(['late']);
    expect(newDatabases(aRestore(), undefined)).toEqual([]);
  });

  it('puts the most doubtful warnings first, and drops the usual one', () => {
    const warnings = [
      'clients_during_restore',
      'accounts_not_compared',
      'renames_unknown',
      'data_not_confirmed',
    ].map((code) => ({ code, blocking: false, text: code }));
    expect(doneWarnings(aRestore({ warnings })).map((w) => w.code)).toEqual([
      'renames_unknown',
      'data_not_confirmed',
      'clients_during_restore',
    ]);
  });

  it('says what it is not sure of', () => {
    const sent = '2026-12-24T10:00:00Z';
    const after = (minutes: number) => Date.parse(sent) + minutes * 60000;
    const sending = aRestore({ state: 'RESTORE_STATE_SENDING', sent_at: sent });
    expect(unsureText(sending, after(1))).toBe('');
    expect(unsureText(sending, after(3))).toMatch(/does not know yet/);
    expect(unsureText({ ...sending, sent_at: null }, after(3))).toBe('');
    expect(
      unsureText({ ...sending, state: 'RESTORE_STATE_RUNNING' }, after(3))
    ).toBe('');
    expect(
      unsureText(aRestore({ silent: true, waits_for: 'orders-2' }), after(1))
    ).toBe(
      'The restore waits for orders-2. It goes on when that member is back.'
    );
    expect(unsureText(aRestore({ silent: true, updated_at: sent }), 0)).toMatch(
      /lost sight .* may still be running.*last looked .*2026/
    );
  });

  it('names the member that does not answer', () => {
    const since = '2026-12-24T10:00:00Z';
    const waits = { unanswered_host: 'orders-2', unanswered_since: since };
    const text = (over: Partial<OmRestore>) =>
      unsureText(aRestore({ ...waits, ...over }), Date.parse(since));
    expect(text({ state: 'RESTORE_STATE_PLANNED' })).toMatch(
      /^PMM has had no answer from orders-2 since .*2026.*\. Nothing was restored yet\. If the step takes too long, PMM gives up without restoring anything\.$/
    );
    expect(text({ state: 'RESTORE_STATE_RUNNING' })).toMatch(
      /^PMM has had no answer from orders-2 since .*2026.*\. PMM goes on when that member answers\.$/
    );
    expect(text({ silent: true })).toMatch(/lost sight/);
  });
});

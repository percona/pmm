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
import {
  ClusterRestoreChips,
  ClusterRestoreNotices,
} from '../src/components/ClusterRestoreState';
import { asReadOnlyReader } from './auth';
import {
  aSummary,
  anOperation,
  renderWithClient,
  resetServer,
  server,
} from './backupServer';

beforeEach(resetServer);
afterEach(() => vi.unstubAllGlobals());

const PARTLY = { partly_restored_since: '2026-12-24T10:10:00Z' };
const MAYBE_PARTLY = { ...PARTLY, partly_restored_uncertain: true };
const BLOCKED = { writes_blocked_since: '2026-12-24T10:00:00Z' };
const ELSEWHERE = { writes_blocked_elsewhere: true };
const restore = (status: 'failed' | 'running' | 'awaiting_confirmation') =>
  anOperation({ kind: 'restore.run', status });

const chips = () =>
  [...document.querySelectorAll('.MuiChip-label')].map((el) => el.textContent);

describe('ClusterRestoreChips', () => {
  it.each([
    ['om-partly-restored', 'Partly restored', /Do not use this cluster/],
    [
      'om-writes-blocked',
      'Write block on',
      /: applications cannot write, except those that log in/,
    ],
  ])('says since when to a keyboard on %s', async (id, label, text) => {
    renderWithClient(
      <ClusterRestoreChips summary={aSummary({ ...PARTLY, ...BLOCKED })} />
    );
    const chip = await screen.findByTestId(id);
    expect(chip).toHaveAttribute('tabindex', '0');
    expect(chip).not.toHaveAttribute('aria-label');
    expect(chip).toHaveTextContent(label);
    fireEvent.keyDown(document.body, { key: 'Tab' });
    act(() => chip.focus());
    expect(await screen.findByRole('tooltip')).toHaveTextContent(text);
  });

  it('wraps chips that do not fit side by side', async () => {
    renderWithClient(
      <ClusterRestoreChips summary={aSummary({ ...PARTLY, ...BLOCKED })} />
    );
    const chip = await screen.findByTestId('om-writes-blocked');
    expect(chip.parentElement).toHaveStyle({ flexWrap: 'wrap' });
  });

  it.each([
    ['no restore', {}, [], []],
    ['a partly restored cluster', PARTLY, [], ['Partly restored']],
    ['one that may be', MAYBE_PARTLY, [], ['May be partly restored']],
    ['blocked writes', BLOCKED, [], ['Write block on']],
    [
      'both and a failed restore',
      { ...PARTLY, ...BLOCKED },
      [restore('failed')],
      ['Partly restored', 'Write block on', 'Restore failed'],
    ],
    ['writes someone else blocks', ELSEWHERE, [], ['Write block on']],
    ['a running restore', BLOCKED, [restore('running')], ['Restoring']],
    [
      'a running restore after such a block',
      ELSEWHERE,
      [restore('running')],
      ['Restoring'],
    ],
    [
      'a restore nobody confirmed yet',
      {},
      [restore('awaiting_confirmation')],
      ['Restore not started'],
    ],
    [
      'a new restore after a failed one',
      PARTLY,
      [restore('failed'), { ...restore('running'), id: 'op-2' }],
      ['Partly restored', 'Restoring'],
    ],
    ['another kind', {}, [anOperation()], []],
    ...(['cluster.allow_writes', 'restore.check'] as const).map(
      (kind) =>
        [
          `a failed restore beside ${kind}`,
          PARTLY,
          [anOperation({ id: 'op-2', kind }), restore('failed')],
          ['Partly restored', 'Restore failed'],
        ] as [string, object, ReturnType<typeof anOperation>[], string[]]
    ),
  ])('for %s', async (_what, summary, operations, expected) => {
    server.operations = operations;
    renderWithClient(<ClusterRestoreChips summary={aSummary(summary)} />);
    await waitFor(() => expect(server.reads).toEqual(['/operations']));
    await waitFor(() => expect(chips()).toEqual(expected));
  });
});

describe('ClusterRestoreNotices', () => {
  const actions = {
    onRestore: vi.fn(),
    onMarkRepaired: vi.fn(),
    onAllowWrites: vi.fn(),
  };
  const names = () =>
    screen.queryAllByRole('button').map((item) => item.textContent);

  const notices = (
    summary: object,
    open: ReturnType<typeof anOperation> | undefined = undefined,
    openRestore = open?.kind === 'restore.run' ? open : undefined
  ) =>
    renderWithClient(
      <ClusterRestoreNotices
        {...actions}
        summary={aSummary(summary)}
        open={open}
        openRestore={openRestore}
      />
    );

  it('shows nothing for a cluster no restore left behind', () => {
    const { container } = notices({});
    expect(container).toBeEmptyDOMElement();
  });

  it('says since when, and gives an admin the command to allow writes', () => {
    notices({ ...PARTLY, ...BLOCKED }, restore('failed'));
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      /Partly restored since .*2026.*: do not use this cluster/
    );
    expect(screen.getByTestId('om-writes-blocked-notice')).toHaveTextContent(
      /write block is on since a restore on .*2026.*applications cannot write, except those that log in/
    );
    expect(
      screen.getByDisplayValue(/setUserWriteBlockMode: 1, global: false/)
    ).toBeVisible();
  });

  it('says what to do about an abandoned restore that may still run', () => {
    const { unmount } = notices(PARTLY);
    expect(screen.getByTestId('om-error')).not.toHaveTextContent(/pbm-agent/);
    unmount();
    notices(MAYBE_PARTLY);
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      /^May be only partly restored since .*An abandoned restore may still run\. Restart pbm-agent on every member/
    );
  });

  it.each([BLOCKED, ELSEWHERE])(
    'does not call writes blocked while a restore runs, %o',
    (summary) => {
      const { container } = notices(summary, restore('running'));
      expect(container).toBeEmptyDOMElement();
    }
  );

  it.each([
    ['om-writes-blocked-notice', BLOCKED],
    ['om-writes-blocked-elsewhere', ELSEWHERE],
  ])('warns in %s of a failed restore that may still run', (id, summary) => {
    const warning =
      /Do not lift it while a restore may still run\. First click Resume in the failed restore, or restart pbm-agent on every member that holds data\./;
    const { unmount } = notices(summary);
    expect(screen.getByTestId(id)).not.toHaveTextContent(warning);
    unmount();
    notices(summary, restore('failed'));
    expect(screen.getByTestId(id)).toHaveTextContent(warning);
  });

  it('gives the command for a block that is not of PMM, and does not offer to lift it', () => {
    notices(ELSEWHERE, restore('failed'));
    expect(screen.getByTestId('om-writes-blocked-elsewhere')).toHaveTextContent(
      /^Writes are blocked on this cluster, not by PMM: applications cannot write.* PMM does not lift this block\./
    );
    expect(
      screen.getByDisplayValue(/setUserWriteBlockMode: 1, global: false/)
    ).toBeVisible();
    expect(names()).not.toContain('Allow writes');
  });

  it('offers what helps, and to mark as repaired only without an open restore', () => {
    const { unmount } = notices({ ...PARTLY, ...BLOCKED });
    for (const [name, action] of [
      ['Restore a backup', actions.onRestore],
      ['Mark as repaired', actions.onMarkRepaired],
      ['Allow writes', actions.onAllowWrites],
    ] as const) {
      fireEvent.click(screen.getByRole('button', { name }));
      expect(action).toHaveBeenCalledTimes(1);
    }
    unmount();
    notices(
      PARTLY,
      anOperation({ kind: 'cluster.allow_writes' }),
      restore('failed')
    );
    expect(
      screen.getByLabelText('Abandon the failed restore first.')
    ).toBeVisible();
    expect(
      screen.getByRole('button', { name: 'Mark as repaired' })
    ).toBeDisabled();
  });

  it.each(['running', 'awaiting_confirmation'] as const)(
    'offers no lift beside one that is %s',
    (status) => {
      notices(BLOCKED, anOperation({ kind: 'cluster.allow_writes', status }));
      expect(names()).not.toContain('Allow writes');
    }
  );

  it.each(['checking', 'awaiting_confirmation', 'running'] as const)(
    'offers no other restore beside one that is %s',
    (status) => {
      notices(PARTLY, undefined, anOperation({ kind: 'restore.run', status }));
      expect(names()).toEqual(['Mark as repaired']);
    }
  );

  it('gives a viewer the state and no command', () => {
    asReadOnlyReader();
    notices({ ...PARTLY, ...BLOCKED });
    expect(names()).toEqual([]);
    expect(screen.getByTestId('om-writes-blocked-notice')).toBeVisible();
    expect(screen.queryByRole('textbox')).toBeNull();
  });
});

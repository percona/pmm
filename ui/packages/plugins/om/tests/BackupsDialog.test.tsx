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
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BackupsButton, BackupsDialog } from '../src/components/BackupsDialog';
import { RowDialogHost } from '../src/components/RowDialogHost';
import { asAdminWhoCannotMutate, asReadOnlyReader } from './auth';
import {
  BACKUP_ON,
  CLUSTER,
  aBackup,
  aSummary,
  anOperation,
  renderWithClient,
  resetServer,
  server,
} from './backupServer';
import { aRestore } from './restoreFixtures';

beforeEach(resetServer);
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const NAME = '2026-12-24T08:00:00Z';
const open = () =>
  renderWithClient(
    <BackupsDialog clusterId={CLUSTER} clusterName="orders" onClose={vi.fn()} />
  );

const rowOf = async (name = NAME) =>
  (await screen.findByText(name)).closest('tr') as HTMLElement;
const deleteItem = async () => {
  fireEvent.click(
    await screen.findByRole('button', { name: `Actions for backup ${NAME}` })
  );
  return screen.findByRole('menuitem', { name: /delete/i });
};

describe('BackupsDialog', () => {
  it('shows a backup with its status, type, size, duration and origin', async () => {
    server.backups = [
      aBackup(),
      aBackup({
        backup_id: 'b-2',
        name: 'found-one',
        origin: 'BACKUP_ORIGIN_FOUND',
        status: 'BACKUP_STATUS_MISSING',
        size_bytes: null,
      }),
    ];
    open();
    const row = await rowOf();
    for (const text of ['Done', 'Logical', '1.50 GiB', '2m', 'PMM']) {
      expect(within(row).getByText(text)).toBeVisible();
    }
    const found = await rowOf('found-one');
    expect(within(found).getByText('Found in storage')).toBeVisible();
    expect(
      within(found).getByText("Not in PBM's current storage")
    ).toBeVisible();
    expect(screen.queryByText(/retention/i)).toBeNull();
  });

  it('reads a page at a time', async () => {
    server.backups = Array.from({ length: 12 }, (_, i) =>
      aBackup({ backup_id: `b-${i}`, name: `backup-${i}` })
    );
    open();
    await rowOf('backup-0');
    expect(server.reads).toContain(
      `/clusters/${CLUSTER}/backups?page_size=10&page_index=0`
    );
    expect(screen.queryByText('backup-10')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /next page/i }));
    await rowOf('backup-10');
    expect(server.reads).toContain(
      `/clusters/${CLUSTER}/backups?page_size=10&page_index=1`
    );
    expect(screen.queryByText('backup-0')).toBeNull();
  });

  it('says so when there are none, and when they cannot be read', async () => {
    const { unmount } = open();
    expect(
      screen.getByRole('progressbar', { name: 'Reading the backups' })
    ).toBeVisible();
    expect(await screen.findByText('No backups yet')).toBeVisible();
    unmount();

    server.failing[`/clusters/${CLUSTER}/backups`] = 'no such cluster';
    open();
    expect(await screen.findByText('no such cluster')).toBeVisible();
    expect(screen.queryByText('No backups yet')).toBeNull();
    server.failing = {};
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('No backups yet')).toBeVisible();
  });

  it('shows a stalled, adopted or limited backup its warnings and never calls the stalled one failed', async () => {
    server.backups = [
      aBackup({
        status: 'BACKUP_STATUS_FAILED',
        warnings: ['stalled', 'selective', 'incompatible', 'start_adopted'],
      }),
    ];
    open();
    const row = await rowOf();
    expect(await within(row).findByText('Stalled')).toBeVisible();
    expect(within(row).queryByText('Failed')).toBeNull();
    for (const name of [
      /PBM may still be running it/,
      /some namespaces only/,
      /cannot restore this backup/,
      /did not confirm this backup's start/,
    ]) {
      expect(within(row).getByRole('img', { name })).toBeVisible();
    }
    expect(await deleteItem()).not.toHaveAttribute('aria-disabled');
  });

  it.each(['start_ambiguous', 'namespaces_missing'])(
    'tells an admin only to abandon an operation that ended with %s',
    async (failure_reason) => {
      server.backups = [aBackup()];
      server.operations = [anOperation({ status: 'failed', failure_reason })];
      open();
      const notice = await screen.findByTestId('om-backup-open-operation');
      expect(
        await within(notice).findByRole('button', { name: 'Show backup' })
      ).toBeVisible();
      expect(notice).toHaveTextContent(/Abandon it before/);
      expect(notice).not.toHaveTextContent(/resume/i);
    }
  );

  it('never calls a backup that lacks collections done', async () => {
    server.backups = [aBackup({ warnings: ['namespaces_missing'] })];
    open();
    const row = await rowOf();
    expect(within(row).getByText('Incomplete')).toBeVisible();
    expect(within(row).queryByText('Done')).toBeNull();
    expect(
      within(row).getByRole('img', { name: /lacks collections/ })
    ).toBeVisible();
    expect(await deleteItem()).not.toHaveAttribute('aria-disabled');
  });

  it('opens a restore of a backup, and shows an open one to everybody', async () => {
    server.backups = [aBackup()];
    server.onWrite = () => ({ operation_id: 'chk-1' });
    const { unmount } = open();
    await rowOf();
    fireEvent.click(
      screen.getByRole('button', { name: `Actions for backup ${NAME}` })
    );
    fireEvent.click(screen.getByRole('menuitem', { name: 'Restore' }));
    expect(
      await screen.findByRole('dialog', { name: 'Restore orders' })
    ).toBeVisible();
    await waitFor(() =>
      expect(server.writes).toEqual(['POST /backups/b-1:checkRestore'])
    );
    unmount();

    asReadOnlyReader();
    server.reads = [];
    server.operations = [anOperation({ kind: 'restore.run' })];
    open();
    fireEvent.click(
      await screen.findByRole('button', { name: 'Show restore' })
    );
    expect(
      await screen.findByRole('dialog', { name: 'Restore orders' })
    ).toBeVisible();
    expect(server.reads.join()).not.toContain('/restores');
  });

  it('shows an admin the last restore after its end', async () => {
    server.summaries = [aSummary()];
    server.operations = [
      anOperation({
        id: 'res-1',
        kind: 'restore.run',
        status: 'succeeded',
        started_at: '2026-12-24T09:05:00Z',
        finished_at: '2026-12-24T09:15:00Z',
      }),
    ];
    server.answers['/restores/res-1'] = aRestore({
      state: 'RESTORE_STATE_DONE',
    });
    const { unmount } = open();
    fireEvent.click(
      await screen.findByRole('button', { name: 'Show last restore' })
    );
    expect(await screen.findByTestId('om-restore-done')).toBeVisible();
    expect(screen.getByText(/The restore ended .*2026/)).toBeVisible();
    unmount();

    asReadOnlyReader();
    open();
    await screen.findByText('No backups yet');
    expect(
      screen.queryByRole('button', { name: 'Show last restore' })
    ).toBeNull();
  });

  it('does not read a restore against its own dialog', async () => {
    server.operations = [
      anOperation({
        id: 'res-1',
        kind: 'restore.run',
        status: 'failed',
        version: 7,
      }),
    ];
    server.answers['/restores/res-1'] = aRestore();
    open();
    const show = await screen.findByRole('button', { name: 'Show restore' });
    await waitFor(() => expect(server.reads).toContain('/restores/res-1'));
    // The dialog reads the operation itself, and is ahead of a list that cannot be read.
    server.failing['/operations'] = 'no answer';
    server.operations = [{ ...server.operations[0], version: 8 }];
    fireEvent.click(show);
    await screen.findByTestId('om-restore-data');
    const pause = () => new Promise((resolve) => setTimeout(resolve, 200));
    const count = () =>
      server.reads.filter((path) => path === '/restores/res-1').length;
    await pause();
    const settled = count();
    await pause();
    expect(count()).toBe(settled);
  });

  it('opens a lift that waits, though no write was seen blocked', async () => {
    server.operations = [
      anOperation({
        id: 'lift',
        kind: 'cluster.allow_writes',
        status: 'awaiting_confirmation',
      }),
      anOperation({ id: 'res-1', kind: 'restore.run', status: 'failed' }),
    ];
    server.onWrite = () => ({ operation_id: 'lift' });
    open();
    expect(
      await screen.findByRole('button', { name: 'Show restore' })
    ).toBeVisible();
    fireEvent.click(screen.getByRole('button', { name: 'Allow writes' }));
    expect(
      await screen.findByRole('button', { name: 'Cancel it' })
    ).toBeVisible();
  });

  it('holds back a restore while a failed one may write, also beside a check', async () => {
    server.backups = [aBackup()];
    server.operations = [
      anOperation({ id: 'chk', kind: 'restore.check' }),
      anOperation({ id: 'res-1', kind: 'restore.run', status: 'failed' }),
    ];
    server.answers['/restores/res-1'] = aRestore({ may_be_writing: true });
    open();
    await rowOf();
    fireEvent.click(
      screen.getByRole('button', { name: `Actions for backup ${NAME}` })
    );
    await waitFor(() =>
      expect(
        screen.getByLabelText(/An earlier restore may still be running/)
      ).toBeVisible()
    );
  });

  it('leads from a failed restore back to the choice of a backup', async () => {
    server.backups = [aBackup()];
    server.operations = [
      anOperation({ id: 'res-1', kind: 'restore.run', status: 'failed' }),
    ];
    server.answers['/restores/res-1'] = aRestore({
      state: 'RESTORE_STATE_FAILED',
      can_restore_again: true,
    });
    open();
    fireEvent.click(
      await screen.findByRole('button', { name: 'Show restore' })
    );
    const again = await screen.findByRole('button', { name: 'Restore again' });
    await waitFor(() => expect(again).toBeEnabled());
    fireEvent.click(again);
    expect(await screen.findByTestId('om-choose-backup')).toHaveTextContent(
      /The same one is possible/
    );
    await rowOf();
  });

  it('opens the ways out of a partly restored cluster', async () => {
    server.summaries = [
      aSummary({
        partly_restored_since: '2026-12-24T10:10:00Z',
        writes_blocked_since: '2026-12-24T10:00:00Z',
        mark_repaired_phrase: 'REPAIRED orders 1',
      }),
    ];
    const { unmount } = open();
    fireEvent.click(
      await screen.findByRole('button', { name: 'Mark as repaired' })
    );
    expect(screen.getByPlaceholderText('REPAIRED orders 1')).toBeVisible();
    unmount();
    open();
    fireEvent.click(
      await screen.findByRole('button', { name: 'Allow writes' })
    );
    expect(
      await screen.findByRole('dialog', { name: 'Allow writes on orders' })
    ).toBeVisible();
  });

  it.each([true, false])(
    'warns in the marking of a restore that may still run, uncertain mark %s',
    async (uncertain) => {
      server.summaries = [
        aSummary({
          partly_restored_since: '2026-12-24T10:10:00Z',
          partly_restored_uncertain: uncertain,
          mark_repaired_phrase: 'REPAIRED orders 1',
        }),
      ];
      open();
      fireEvent.click(
        await screen.findByRole('button', { name: 'Mark as repaired' })
      );
      expect(screen.getByTestId('om-repair-restart-agents')).toHaveTextContent(
        uncertain ? /^A restore was abandoned/ : /^If a restore was abandoned/
      );
    }
  );

  it('holds back a restore while a failed one may still write', async () => {
    server.backups = [aBackup()];
    server.operations = [
      anOperation({ id: 'res-1', kind: 'restore.run', status: 'failed' }),
    ];
    server.answers['/restores/res-1'] = { may_be_writing: true };
    open();
    await rowOf();
    await waitFor(() => expect(server.reads).toContain('/restores/res-1'));
    fireEvent.click(
      screen.getByRole('button', { name: `Actions for backup ${NAME}` })
    );
    await waitFor(() =>
      expect(screen.getByRole('menuitem', { name: 'Restore' })).toHaveAttribute(
        'aria-disabled',
        'true'
      )
    );
  });

  it('names the collections at risk to an admin only', async () => {
    server.backups = [aBackup({ warnings: ['restore_may_stop'] })];
    server.answers['/backupRisks/b-1'] = {
      namespaces_at_risk_known: false,
      restore_may_stop_known: true,
      restore_may_stop: ['shop.orders'],
    };
    const { unmount } = open();
    const row = await rowOf();
    expect(
      within(row).getByRole('img', {
        name: /after the current data is deleted/,
      })
    ).toBeVisible();
    expect(screen.queryByText('shop.orders')).toBeNull();
    fireEvent.click(
      screen.getByRole('button', { name: `Actions for backup ${NAME}` })
    );
    fireEvent.click(
      screen.getByRole('menuitem', { name: 'Show collections at risk' })
    );
    expect(await screen.findByText('shop.orders')).toBeVisible();
    expect(screen.getByTestId('om-risk-may-lack')).toHaveTextContent(
      /could not tell/
    );
    unmount();

    asReadOnlyReader();
    server.reads = [];
    open();
    await rowOf();
    expect(screen.queryByRole('button', { name: /Actions/ })).toBeNull();
    expect(server.reads.join()).not.toContain('/backupRisks');
  });

  it('warns of a partly restored cluster and takes no backup of it', async () => {
    server.summaries = [
      aSummary({ partly_restored_since: '2026-12-24T10:00:00Z' }),
    ];
    open();
    expect(await screen.findByText(/Partly restored since/)).toBeVisible();
    expect(screen.getByTestId('om-backup-refusal')).toHaveTextContent(
      'only partly restored'
    );
    expect(screen.getByRole('button', { name: 'Back up now' })).toBeDisabled();
  });

  it('leads an admin to the failed backup before anything else', async () => {
    server.backups = [aBackup()];
    server.operations = [
      anOperation({ status: 'failed', failure_reason: 'backup_stalled' }),
    ];
    open();
    const notice = await screen.findByTestId('om-backup-open-operation');
    expect(notice).toHaveTextContent(/Resume or abandon it/);
    expect(screen.getByRole('button', { name: 'Back up now' })).toBeDisabled();
    fireEvent.click(
      await within(notice).findByRole('button', { name: 'Resume backup' })
    );
    expect(
      screen.getByRole('dialog', { name: 'Back up orders' })
    ).toBeVisible();
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(
      screen.getByRole('dialog', { name: 'Backups of orders' })
    ).toBeVisible();
  });

  it('says why no backup can start', async () => {
    server.settings = [];
    open();
    expect(await screen.findByTestId('om-backup-refusal')).toHaveTextContent(
      'not enabled'
    );
    expect(screen.getByRole('button', { name: 'Back up now' })).toBeDisabled();
  });

  it.each([
    ['ends', []],
    ['fails', [anOperation({ status: 'failed', version: 2 })]],
  ])('reads the list again when the open operation %s', async (_how, next) => {
    vi.useFakeTimers();
    const settle = async (ms: number) => {
      await act(() => vi.advanceTimersByTimeAsync(ms));
      await act(() => vi.advanceTimersByTimeAsync(1));
    };
    const listReads = () =>
      server.reads.filter((path) => path.includes('/backups')).length;
    server.operations = [anOperation()];
    open();
    await settle(10);
    expect(listReads()).toBe(1);
    server.backups = [aBackup()];
    server.operations = next;
    // Before the list's own poll.
    await settle(15_000);
    expect(screen.getByText(NAME)).toBeVisible();
    expect(listReads()).toBe(2);
  });

  it('knows at once that a configure applied the settings', async () => {
    vi.useFakeTimers();
    const settle = async (ms: number) => {
      await act(() => vi.advanceTimersByTimeAsync(ms));
      await act(() => vi.advanceTimersByTimeAsync(1));
    };
    server.summaries = [
      aSummary({ configure: { state: 'applying', operation_id: 'op-1' } }),
    ];
    server.operations = [anOperation({ kind: 'pbm.configure' })];
    open();
    await settle(10);
    expect(screen.getByTestId('om-backup-open-operation')).toBeVisible();

    server.summaries = [aSummary()];
    server.operations = [];
    // Before the summaries' own poll.
    await settle(15_000);
    expect(screen.queryByTestId('om-backup-refusal')).toBeNull();
    expect(screen.getByRole('button', { name: 'Back up now' })).toBeEnabled();
  });

  it('reads the list again after a cancel', async () => {
    server.backups = [aBackup({ open_operation_id: 'op-del' })];
    server.operations = [
      anOperation({ id: 'op-del', kind: 'backup.delete', status: 'checking' }),
    ];
    server.onWrite = () => {
      server.backups = [aBackup()];
      server.operations = [];
      return {};
    };
    open();
    fireEvent.click(await deleteItem());
    const cancel = await screen.findByRole('button', { name: 'Cancel delete' });
    await waitFor(() => expect(cancel).toBeEnabled());
    fireEvent.click(cancel);
    await screen.findByRole('dialog', { name: 'Backups of orders' });
    await waitFor(() => expect(screen.queryByText('Deleting')).toBeNull());
    expect(await deleteItem()).toHaveTextContent('Delete backup');
  });

  it('clears a refusal once the settings change', async () => {
    vi.useFakeTimers();
    server.settings = [];
    open();
    await act(() => vi.advanceTimersByTimeAsync(10));
    expect(screen.getByTestId('om-backup-refusal')).toBeVisible();
    server.settings = BACKUP_ON;
    await act(() => vi.advanceTimersByTimeAsync(30_010));
    expect(screen.queryByTestId('om-backup-refusal')).toBeNull();
  });

  it('opens the delete of a backup, and holds back one that cannot go', async () => {
    server.backups = [aBackup({ type: 'incremental' })];
    const { unmount } = open();
    expect(await deleteItem()).toHaveAttribute('aria-disabled', 'true');
    unmount();

    server.backups = [aBackup()];
    open();
    fireEvent.click(await deleteItem());
    expect(
      screen.getByRole('dialog', { name: 'Delete a backup of orders' })
    ).toHaveTextContent(NAME);
  });

  it('shows the open delete of a backup', async () => {
    server.backups = [aBackup({ open_operation_id: 'op-del' })];
    server.operations = [anOperation({ id: 'op-del', kind: 'backup.delete' })];
    open();
    expect(await screen.findByText('Deleting')).toBeVisible();
    const item = await deleteItem();
    expect(item).toHaveTextContent('Show delete');
    fireEvent.click(item);
    expect(
      await screen.findByText(/PMM goes on with the delete/)
    ).toBeVisible();
    expect(server.writes).toEqual([]);
  });

  it('goes back to the last page when a delete empties the one shown', async () => {
    server.backups = Array.from({ length: 11 }, (_, i) =>
      aBackup({ backup_id: `b-${i}`, name: `backup-${i}` })
    );
    server.onWrite = () => {
      server.backups = server.backups.slice(0, 10);
      server.operations = [
        anOperation({
          id: 'op-del',
          kind: 'backup.delete',
          status: 'succeeded',
        }),
      ];
      return { operation_id: 'op-del' };
    };
    open();
    await rowOf('backup-0');
    fireEvent.click(screen.getByRole('button', { name: /next page/i }));
    fireEvent.click(
      await screen.findByRole('button', {
        name: 'Actions for backup backup-10',
      })
    );
    fireEvent.click(screen.getByRole('menuitem', { name: 'Delete backup' }));
    fireEvent.click(screen.getByRole('button', { name: 'Delete backup' }));
    await screen.findByText('Backup backup-10 is deleted.');
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(await screen.findByText('backup-0')).toBeVisible();
  });

  it.each([
    ['a viewer', asReadOnlyReader],
    ['an admin who cannot change anything', asAdminWhoCannotMutate],
  ])('shows %s the list and no action', async (_who, as) => {
    as();
    server.backups = [aBackup()];
    server.operations = [
      anOperation({ status: 'failed', failure_reason: 'backup_stalled' }),
    ];
    open();
    await rowOf();
    await screen.findByTestId('om-backup-open-operation');
    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: /Back up|Actions|Resume/ })
      ).toBeNull()
    );
    expect(server.reads.join()).toContain('/settings?');
    expect(server.reads.join()).not.toContain('/adminSettings');
    expect(server.writes).toEqual([]);
  });
});

describe('BackupsButton', () => {
  const renderButton = (summary = aSummary({ backup_count: 3 })) =>
    render(
      <RowDialogHost>
        <BackupsButton summary={summary} clusterName="orders" />
      </RowDialogHost>
    );

  it('counts what PBM listed, for a viewer too', () => {
    asReadOnlyReader();
    renderButton();
    expect(
      screen.getByRole('button', { name: 'Backups of orders (3)' })
    ).toBeVisible();
  });

  it('gives no count before the first read', () => {
    renderButton(aSummary({ read_at: null }));
    expect(
      screen.getByRole('button', { name: 'Backups of orders' })
    ).toBeVisible();
  });
});

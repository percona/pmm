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
import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DeleteBackupDialog } from '../src/components/DeleteBackupDialog';
import type { OmBackup } from '../src/types';
import {
  CLUSTER,
  aBackup,
  aStep,
  anOperation,
  newClient,
  renderWithClient,
  resetServer,
  server,
} from './backupServer';

beforeEach(resetServer);
afterEach(() => {
  onlineManager.setOnline(true);
  vi.unstubAllGlobals();
});

const open = (
  props: {
    backup?: OmBackup;
    operationId?: string;
    onClose?: () => void;
  },
  client = newClient()
) =>
  renderWithClient(
    <DeleteBackupDialog
      clusterId={CLUSTER}
      clusterName="orders"
      onClose={vi.fn()}
      {...props}
    />,
    client
  );

const button = (name: string) => screen.getByRole('button', { name });
const aDelete = (overrides: Parameters<typeof anOperation>[0] = {}) =>
  anOperation({ id: 'op-del', kind: 'backup.delete', ...overrides });

describe('DeleteBackupDialog', () => {
  it('names the backup, its size and that it cannot be undone', () => {
    open({
      backup: aBackup({
        origin: 'BACKUP_ORIGIN_SCHEDULED',
        rule_id: 'rule-1',
        rule_name: 'daily',
      }),
    });
    expect(
      screen.getByText('Taken by: PMM, on schedule (rule daily)')
    ).toBeVisible();
    expect(screen.getByRole('dialog')).toHaveTextContent(
      /Delete backup 2026-12-24T08:00:00Z\? PBM removes it from the storage\. It cannot be undone\./
    );
    expect(screen.getByText('Size: 1.50 GiB')).toBeVisible();
    expect(screen.queryByTestId('om-backup-found-warning')).toBeNull();
    expect(server.writes).toEqual([]);
  });

  it("warns that a found backup may be another cluster's", () => {
    open({ backup: aBackup({ origin: 'BACKUP_ORIGIN_FOUND' }) });
    expect(screen.getByTestId('om-backup-found-warning')).toHaveTextContent(
      /PMM did not take this backup\. It may belong to another cluster: PMM cannot see every storage/
    );
  });

  it('deletes once confirmed and follows it to its end', async () => {
    server.onWrite = () => {
      server.operations = [aDelete({ status: 'succeeded' })];
      return { operation_id: 'op-del' };
    };
    open({ backup: aBackup() });
    fireEvent.click(button('Delete backup'));
    expect(
      await screen.findByText('Backup 2026-12-24T08:00:00Z is deleted.')
    ).toBeVisible();
    expect(server.writes).toEqual(['DELETE /backups/b-1']);
  });

  it('is sent at once or not at all, and says when PMM did not answer', async () => {
    server.failing['/backups/b-1'] = 'gateway timeout';
    server.unanswered = ['/backups/b-1'];
    open({ backup: aBackup() });
    onlineManager.setOnline(false);
    fireEvent.click(button('Delete backup'));
    expect(
      await screen.findByText(
        'PMM did not answer, so it is not known whether the delete started.'
      )
    ).toBeVisible();
    expect(server.writes).toEqual(['DELETE /backups/b-1']);
  });

  it('names the backup of a delete opened by its operation', async () => {
    server.operations = [
      aDelete({ status: 'failed', failure_reason: 'delete_not_done' }),
    ];
    server.steps = [
      aStep('backup_delete', 'succeeded'),
      aStep('backup_delete_verify', 'failed'),
    ];
    server.backups = [aBackup({ open_operation_id: 'op-del' })];
    open({ operationId: 'op-del' });
    expect(await screen.findByText('2026-12-24T08:00:00Z')).toBeVisible();
    await waitFor(() => expect(button('Resume')).toBeEnabled());
    fireEvent.click(button('Abandon'));
    expect(
      screen.getByText(/PBM may still be deleting this backup/)
    ).toBeVisible();
  });

  it('abandons without a warning a delete that PBM refused', async () => {
    server.operations = [
      aDelete({ status: 'failed', failure_reason: 'delete_refused' }),
    ];
    server.steps = [aStep('backup_delete', 'failed')];
    open({ backup: aBackup(), operationId: 'op-del' });
    await waitFor(() => expect(button('Abandon')).toBeEnabled());
    fireEvent.click(button('Abandon'));
    expect(button('Confirm abandon')).toBeEnabled();
    expect(screen.queryByText(/PBM may still be deleting/)).toBeNull();
  });

  it('offers no Resume for a backup that is no longer the one confirmed', async () => {
    server.operations = [
      aDelete({ status: 'failed', failure_reason: 'backup_record_changed' }),
    ];
    open({ backup: aBackup(), operationId: 'op-del' });
    await waitFor(() => expect(button('Abandon')).toBeEnabled());
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
  });

  it('warns that PBM may still delete a backup whose record changed after the delete was sent', async () => {
    const cause =
      "the backup or every member to read PBM through is no longer this cluster's, so PMM cannot tell whether PBM deleted it";
    server.operations = [
      aDelete({
        status: 'failed',
        failure_reason: 'backup_record_changed',
        error_detail: cause,
      }),
    ];
    server.steps = [
      aStep('backup_delete_check', 'succeeded'),
      aStep('backup_delete', 'succeeded'),
      aStep('backup_delete_verify', 'failed'),
    ];
    open({ backup: aBackup(), operationId: 'op-del' });
    await waitFor(() => expect(button('Abandon')).toBeEnabled());
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
    expect(screen.getByText(`Cause: ${cause}`)).toBeVisible();
    fireEvent.click(button('Abandon'));
    expect(
      screen.getByText(/PBM may still be deleting this backup/)
    ).toBeVisible();
    expect(screen.getByRole('dialog')).not.toHaveTextContent(
      /not deleted|nothing/i
    );
  });

  it('shows a refused delete, and keeps a refused cancel on screen', async () => {
    server.failing['/backups/b-1'] = 'the cluster is busy';
    const onClose = vi.fn();
    const client = newClient();
    open({ backup: aBackup(), onClose }, client);
    fireEvent.click(button('Delete backup'));
    expect(await screen.findByText('the cluster is busy')).toBeVisible();
    expect(button('Delete backup')).toBeEnabled();

    server.failing = { '/operations/op-del:cancel': 'it already runs' };
    server.onWrite = () => ({ operation_id: 'op-del' });
    server.operations = [aDelete({ status: 'checking' })];
    fireEvent.click(button('Delete backup'));
    const cancel = await screen.findByRole('button', { name: 'Cancel delete' });
    await waitFor(() => expect(cancel).toBeEnabled());
    fireEvent.click(cancel);
    expect(await screen.findByText('it already runs')).toBeVisible();

    server.operations = [aDelete({ version: 2 })];
    await act(() => client.invalidateQueries());
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Cancel delete' })).toBeNull()
    );
    expect(screen.getByText('it already runs')).toBeVisible();
    expect(onClose).not.toHaveBeenCalled();
  });
});

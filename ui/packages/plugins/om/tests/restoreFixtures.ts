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

import type {
  OmRestore,
  OmRestoreComparison,
  OmRestoreDifferences,
  OmRestoreReport,
} from '../src/types';

export const CHECK = 'chk-1';
export const RESTORE = 'res-1';
export const PHRASE = 'RESTORE orders 1a2b3c4d';

export const differences = (
  names: string[],
  total = names.length
): OmRestoreDifferences => ({
  items: names.map((name) => ({ name, index: '', fields: [] })),
  total,
});

export const aComparison = (
  overrides: Partial<OmRestoreComparison> = {}
): OmRestoreComparison => ({
  result: 'RESTORE_COMPARISON_RESULT_MATCHES_COMPARED',
  databases_dropped: [{ name: 'shop', size_bytes: '1073741824' }],
  not_compared: [],
  ...overrides,
});

/** A report of a backup that can be restored to a cluster nobody is connected to. */
export const aReport = (
  overrides: Partial<OmRestoreReport> = {}
): OmRestoreReport => ({
  operation_id: CHECK,
  backup_id: 'b-1',
  cluster_id: 'cluster-1',
  backup_name: '2026-12-24T08:00:00Z',
  captured_at: new Date().toISOString(),
  restorable: true,
  findings: [],
  comparison: aComparison(),
  clients: [],
  client_connections: 0,
  clients_truncated: false,
  restore_to: '2026-12-24T08:01:50Z',
  last_write: '2026-12-24T11:00:00Z',
  ...overrides,
});

/** A restore that awaits its confirmation. */
export const aRestore = (overrides: Partial<OmRestore> = {}): OmRestore => ({
  operation_id: RESTORE,
  cluster_id: 'cluster-1',
  backup_id: 'b-1',
  backup_name: '2026-12-24T08:00:00Z',
  confirm_phrase: PHRASE,
  databases: [{ name: 'shop', size_bytes: '1073741824' }],
  notices: [
    { code: 'stop_applications', blocking: false, text: 'Stop every app.' },
    { code: 'users_go_back', blocking: false, text: 'All users go back.' },
  ],
  state: 'RESTORE_STATE_PLANNED',
  data_dropped: false,
  silent: false,
  waits_for: '',
  error_namespace: '',
  may_be_writing: false,
  can_restore_again: false,
  write_block: 'WRITE_BLOCK_STATE_OFF',
  can_resume: false,
  abandon_allows_writes: false,
  write_block_stays_reason: '',
  check_operation_id: CHECK,
  ...overrides,
});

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

import { createElement, type ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import {
  PBM_KEY,
  openConfigureOf,
  pbmByClusterId,
  pbmConfigureReason,
  pbmSummaryOf,
  unencryptedPbmMembers,
  useRefreshPbmAfterOperation,
} from '../src/pbmHooks';
import { BACKUP_KEYS } from '../src/backupHooks';
import {
  PBM_STATE_OPTIONS,
  PBM_STATE_ORDER,
  pbmStateRank,
} from '../src/constants';
import type {
  OmOperation,
  OmOperationStatus,
  OmPbmState,
  OmPbmSummary,
} from '../src/types';

const summary = (clusterId: string): OmPbmSummary => ({
  cluster_id: clusterId,
  state: 'read',
  reason: '',
  storage_type: 's3',
  backup_count: 0,
  stale: false,
});

describe('pbmByClusterId', () => {
  it('indexes summaries by cluster id', () => {
    const map = pbmByClusterId([summary('a'), summary('b')]);
    expect(map.get('a')?.cluster_id).toBe('a');
    expect(map.get('b')?.cluster_id).toBe('b');
    expect(map.get('missing')).toBeUndefined();
  });

  it('returns an empty map for no summaries', () => {
    expect(pbmByClusterId(undefined).size).toBe(0);
  });
});

describe('pbmSummaryOf', () => {
  const map = pbmByClusterId([summary('a')]);

  it('finds a managed cluster its summary', () => {
    expect(pbmSummaryOf('a', map)?.cluster_id).toBe('a');
  });

  it('is undefined for a monitored cluster with no managed id', () => {
    expect(pbmSummaryOf(null, map)).toBeUndefined();
    expect(pbmSummaryOf(undefined, map)).toBeUndefined();
  });
});

describe('pbmStateRank', () => {
  it('ranks worst first, Configured last', () => {
    const states: OmPbmState[] = [
      'read',
      'unreadable',
      'not_configured',
      'unknown',
    ];
    const sorted = [...states].sort(
      (a, b) => pbmStateRank(a) - pbmStateRank(b)
    );
    expect(sorted).toEqual(['unreadable', 'not_configured', 'unknown', 'read']);
  });

  it('offers a filter option per state, in the sort order', () => {
    expect(PBM_STATE_OPTIONS.map((option) => option.value)).toEqual(
      PBM_STATE_ORDER
    );
  });
});

describe('unencryptedPbmMembers', () => {
  const member = (
    host: string,
    form?: 'encrypted' | 'load_credential' | 'group_file'
  ) => ({
    member_id: host,
    host,
    installed: true,
    uri_on_command_line: false,
    seen: true,
    connection_form: form,
  });

  it('names the members whose connection file is not encrypted', () => {
    const members = unencryptedPbmMembers({
      ...summary('a'),
      members: [
        member('node00', 'encrypted'),
        member('node01', 'load_credential'),
        member('node02', 'group_file'),
        member('node03'),
      ],
    });
    expect(members.map((m) => m.host)).toEqual(['node01', 'node02']);
  });

  it('is empty without a summary', () => {
    expect(unencryptedPbmMembers(undefined)).toEqual([]);
  });
});

describe('useRefreshPbmAfterOperation', () => {
  const op = (status: OmOperationStatus, version: number): OmOperation => ({
    id: 'op-1',
    kind: 'pbm.install',
    kind_version: 1,
    cluster_id: 'cluster-1',
    status,
    version,
    params_revision: 1,
    trigger: 'user',
    created_at: '2026-12-21T10:00:00Z',
    residual_hosts: [],
  });

  it('re-reads each time the operation settles, a resumed one that fails again too', () => {
    const client = new QueryClient();
    const invalidate = vi.spyOn(client, 'invalidateQueries');
    const wrapper = ({ children }: { children: ReactNode }) =>
      createElement(QueryClientProvider, { client }, children);
    const { rerender } = renderHook(
      ({ operation }: { operation: OmOperation }) =>
        useRefreshPbmAfterOperation(operation),
      { wrapper, initialProps: { operation: op('running', 1) } }
    );
    expect(invalidate).not.toHaveBeenCalled();

    rerender({ operation: op('failed', 2) });
    rerender({ operation: op('failed', 2) });
    expect(invalidate).toHaveBeenCalledTimes(1);

    rerender({ operation: op('running', 3) });
    rerender({ operation: op('failed', 4) });
    expect(invalidate).toHaveBeenCalledTimes(2);
    expect(invalidate).toHaveBeenLastCalledWith({ queryKey: PBM_KEY });
  });

  it('re-reads the backups and their schedule too once a backup settles', () => {
    const client = new QueryClient();
    const invalidate = vi.spyOn(client, 'invalidateQueries');
    renderHook(
      () => useRefreshPbmAfterOperation(op('succeeded', 1), BACKUP_KEYS),
      {
        wrapper: ({ children }: { children: ReactNode }) =>
          createElement(QueryClientProvider, { client }, children),
      }
    );
    expect(invalidate.mock.calls.map(([filters]) => filters?.queryKey)).toEqual(
      [
        PBM_KEY,
        ['om:backups'],
        ['om:backup-schedule'],
        ['om:scheduled-backups'],
      ]
    );
  });
});

describe('openConfigureOf', () => {
  it.each(['checking', 'awaiting_approval', 'applying', 'failed'])(
    'names the operation of a %s configure as open',
    (state) => {
      expect(openConfigureOf({ state, operation_id: 'op-cfg' })).toBe('op-cfg');
    }
  );

  it.each(['none', 'applied', 'pending_apply', 'cannot_apply', 'unknown'])(
    'names no open operation for %s',
    (state) => {
      expect(openConfigureOf({ state, operation_id: 'op-cfg' })).toBeNull();
    }
  );

  it('names none without a configure or its id', () => {
    expect(openConfigureOf(undefined)).toBeNull();
    expect(openConfigureOf({ state: 'failed', operation_id: '' })).toBeNull();
  });
});

describe('pbmConfigureReason', () => {
  it('gives the detail, and never a bare code', () => {
    const cannot = { state: 'cannot_apply', operation_id: '' };
    expect(
      pbmConfigureReason({
        ...cannot,
        reason: 'typed_keys_closed',
        detail: 'typed storage keys are not available',
      })
    ).toBe('typed storage keys are not available');
    expect(
      pbmConfigureReason({ ...cannot, reason: 'not_renderable', detail: '' })
    ).toBe('');
    expect(pbmConfigureReason({ ...cannot, reason: '', detail: '' })).toBe('');
  });
});

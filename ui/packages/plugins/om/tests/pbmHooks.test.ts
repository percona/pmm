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
import { pbmByClusterId, pbmSummaryOf } from '../src/pbmHooks';
import {
  PBM_STATE_OPTIONS,
  PBM_STATE_ORDER,
  pbmStateRank,
} from '../src/constants';
import type { OmPbmState, OmPbmSummary } from '../src/types';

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

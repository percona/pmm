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
import { toClusterRows } from '../topology';
import { service, shardedCluster, topology } from '../../tests/fixtures';
import { isHot, shardBalanceRows, shardInsight } from './ClusterDetails.shards';

const sharded = toClusterRows(
  topology([{ env_name: 'production', clusters: [shardedCluster()] }])
)[0];

/** A cluster of three single-member shards, s1 to s3. */
const threeShards = toClusterRows(
  topology([
    {
      env_name: 'production',
      clusters: [
        shardedCluster({
          services: ['s1', 's2', 's3'].map((name) =>
            service({
              service_id: `${name}-id`,
              service_name: name,
              replication_set: name,
              process_role: 'PROCESS_ROLE_SHARDSVR',
            })
          ),
        }),
      ],
    },
  ])
)[0];

describe('isHot', () => {
  it('needs 1.5 times the data share and 15 points above it', () => {
    expect(isHot(0.52, 0.34)).toBe(true);
    // 1.5 times, but only 10 points above.
    expect(isHot(0.3, 0.2)).toBe(false);
    // 20 points above, but under 1.5 times.
    expect(isHot(0.7, 0.5)).toBe(false);
    expect(isHot(undefined, 0.3)).toBe(false);
    expect(isHot(0.9, undefined)).toBe(false);
  });
});

describe('shardBalanceRows', () => {
  it('shares each reading across the shards, in shard order, and flags the hot load', () => {
    const rows = shardBalanceRows(sharded, {
      'rs-a': { sizeBytes: 300, writesPerSecond: 90, readsPerSecond: 10 },
      'rs-b': { sizeBytes: 100, writesPerSecond: 10, readsPerSecond: 10 },
      configRS: { sizeBytes: 999, writesPerSecond: 999 },
    });

    expect(rows.map((entry) => entry.name)).toEqual(['rs-a', 'rs-b']);
    expect(rows[0]).toEqual({
      name: 'rs-a',
      size: { value: 300, share: 0.75 },
      writes: { value: 90, share: 0.9 },
      reads: { value: 10, share: 0.5 },
      hot: [],
    });
    expect(rows[1].hot).toEqual(['reads']);
  });

  it('flags only the shard taking the most of a load', () => {
    // Untargeted reads spread evenly: the small shards pass the ratio but lead nothing.
    const even = shardBalanceRows(threeShards, {
      s1: { sizeBytes: 83, writesPerSecond: 84, readsPerSecond: 37 },
      s2: { sizeBytes: 9, writesPerSecond: 9, readsPerSecond: 32 },
      s3: { sizeBytes: 8, writesPerSecond: 7, readsPerSecond: 31 },
    });
    expect(even.map((row) => row.hot)).toEqual([[], [], []]);

    const hotKey = shardBalanceRows(threeShards, {
      s1: { sizeBytes: 39, writesPerSecond: 28 },
      s2: { sizeBytes: 34, writesPerSecond: 52 },
      s3: { sizeBytes: 27, writesPerSecond: 20 },
    });
    expect(hotKey.map((row) => row.hot)).toEqual([[], ['writes'], []]);
  });

  it('flags nothing while the shards together take under 10 commands per second', () => {
    const load = (writes: number, reads: number) =>
      shardBalanceRows(sharded, {
        'rs-a': {
          sizeBytes: 100,
          writesPerSecond: writes,
          readsPerSecond: reads,
        },
        'rs-b': { sizeBytes: 300, writesPerSecond: 0, readsPerSecond: 0 },
      })[0];

    expect(load(9.9, 0.3).hot).toEqual([]);
    expect(load(10, 0.3).hot).toEqual(['writes']);
    expect(load(0.3, 10).hot).toEqual(['reads']);
  });

  it('orders a shard’s hot loads by how far they exceed its data share', () => {
    const [row] = shardBalanceRows(sharded, {
      'rs-a': { sizeBytes: 100, writesPerSecond: 60, readsPerSecond: 90 },
      'rs-b': { sizeBytes: 300, writesPerSecond: 40, readsPerSecond: 10 },
    });
    expect(row.hot).toEqual(['reads', 'writes']);
  });

  it('shares no data, and flags nothing hot, while a shard reports no size', () => {
    const rows = shardBalanceRows(threeShards, {
      s1: { writesPerSecond: 10 },
      s2: { sizeBytes: 50, writesPerSecond: 80 },
      s3: { sizeBytes: 50, writesPerSecond: 10 },
    });
    expect(rows.map((row) => row.size.share)).toEqual([
      undefined,
      undefined,
      undefined,
    ]);
    expect(rows[1].size.value).toBe(50);
    expect(rows.flatMap((row) => row.hot)).toEqual([]);
  });

  it('leaves shares out when a reading or every shard’s total is missing', () => {
    const [row] = shardBalanceRows(sharded, {
      'rs-a': { writesPerSecond: 0 },
      'rs-b': { writesPerSecond: 0 },
    });
    expect(row.size).toEqual({ value: undefined, share: undefined });
    expect(row.writes).toEqual({ value: 0, share: undefined });
    expect(row.hot).toEqual([]);
  });
});

describe('shardInsight', () => {
  it('names the hot shard taking the most beyond its data share', () => {
    const rows = shardBalanceRows(sharded, {
      'rs-a': { sizeBytes: 100, writesPerSecond: 80, readsPerSecond: 50 },
      'rs-b': { sizeBytes: 300, writesPerSecond: 20, readsPerSecond: 50 },
    });
    expect(shardInsight(rows)).toEqual({
      shard: 'rs-a',
      load: 'writes',
      loadShare: 0.8,
      dataShare: 0.25,
    });
  });

  it('has nothing to say when the workload follows the data', () => {
    const rows = shardBalanceRows(sharded, {
      'rs-a': { sizeBytes: 100, writesPerSecond: 10, readsPerSecond: 10 },
      'rs-b': { sizeBytes: 100, writesPerSecond: 10, readsPerSecond: 10 },
    });
    expect(shardInsight(rows)).toBeNull();
  });
});

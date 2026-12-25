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

import type { OmClusterRow } from '../types';
import {
  HOT_SHARD_MIN_EXCESS,
  HOT_SHARD_MIN_RATE,
  HOT_SHARD_RATIO,
} from './ClusterDetails.constants';
import type { ShardMetrics } from './ClusterDetails.types';
import { shardNames } from './ClusterDetails.utils';

export type ShardLoad = 'writes' | 'reads';

/** A reading and its part of the sum across the shards, from 0 to 1. */
export interface ShardShare {
  value?: number;
  share?: number;
}

export interface ShardBalanceRow {
  name: string;
  size: ShardShare;
  writes: ShardShare;
  reads: ShardShare;
  /** The load it takes well beyond its part of the data, most excessive first. */
  hot: ShardLoad[];
}

export interface ShardInsight {
  shard: string;
  load: ShardLoad;
  loadShare: number;
  dataShare: number;
}

/** Each reading's part of the total; with `complete`, none at all once any reading is missing. */
const shares = (
  values: (number | undefined)[],
  complete = false
): ShardShare[] => {
  const missing = complete && values.some((value) => value === undefined);
  const total = values.reduce<number>((sum, value) => sum + (value ?? 0), 0);
  return values.map((value) => ({
    value,
    share:
      missing || value === undefined || total <= 0 ? undefined : value / total,
  }));
};

/** Takes much more of a load than of the data: at least 1.5 times its data share, and 15 points above it. */
export const isHot = (loadShare?: number, dataShare?: number) =>
  loadShare !== undefined &&
  dataShare !== undefined &&
  loadShare >= dataShare * HOT_SHARD_RATIO &&
  loadShare - dataShare >= HOT_SHARD_MIN_EXCESS;

/** The largest share any shard takes of each load. */
const leadingShares = (loads: Record<ShardLoad, ShardShare[]>) =>
  Object.fromEntries(
    Object.entries(loads).map(([load, readings]) => [
      load,
      Math.max(...readings.map((reading) => reading.share ?? 0)),
    ])
  ) as Record<ShardLoad, number>;

const totalRate = (readings: ShardShare[]) =>
  readings.reduce((sum, { value }) => sum + (value ?? 0), 0);

const excess = (row: ShardBalanceRow, load: ShardLoad) =>
  (row[load].share ?? 0) - (row.size.share ?? 0);

export const shardBalanceRows = (
  cluster: OmClusterRow,
  shards: Record<string, ShardMetrics> | undefined
): ShardBalanceRow[] => {
  const names = shardNames(cluster);
  const readings = names.map((name) => shards?.[name]);
  // A shard without a primary reports no size; shares of the rest would overstate their data.
  const size = shares(
    readings.map((reading) => reading?.sizeBytes),
    true
  );
  const writes = shares(readings.map((reading) => reading?.writesPerSecond));
  const reads = shares(readings.map((reading) => reading?.readsPerSecond));
  const leading = leadingShares({ writes, reads });
  const loads = (['writes', 'reads'] as const).filter(
    (load) => totalRate({ writes, reads }[load]) >= HOT_SHARD_MIN_RATE
  );
  return names.map((name, index) => {
    const row: ShardBalanceRow = {
      name,
      size: size[index],
      writes: writes[index],
      reads: reads[index],
      hot: [],
    };
    // Untargeted reads reach every shard alike, so a small shard can pass the ratio without leading.
    row.hot = loads
      .filter(
        (load) =>
          row[load].share === leading[load] &&
          isHot(row[load].share, row.size.share)
      )
      .sort((a, b) => excess(row, b) - excess(row, a));
    return row;
  });
};

/** The hot shard taking the most beyond its data share, if any. */
export const shardInsight = (rows: ShardBalanceRow[]): ShardInsight | null => {
  let best: ShardInsight | null = null;
  for (const row of rows) {
    const [load] = row.hot;
    if (
      load &&
      (!best || excess(row, load) > best.loadShare - best.dataShare)
    ) {
      best = {
        shard: row.name,
        load,
        loadShare: row[load].share ?? 0,
        dataShare: row.size.share ?? 0,
      };
    }
  }
  return best;
};

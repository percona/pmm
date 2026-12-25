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
import { queryLabel, topQueryRequest, toTopQuery } from './ClusterDetails.qan';

const row = (fingerprint: string, load?: number, dimension?: string) => ({
  fingerprint,
  dimension,
  metrics: { load: { stats: { sum_per_sec: load } } },
});

describe('topQueryRequest', () => {
  it('asks QAN for the one query with the most load on the services in the last hour', () => {
    expect(
      topQueryRequest(
        ['catalog-sh1-1', 'catalog-mongos-1'],
        Date.UTC(2026, 11, 17, 12)
      )
    ).toEqual({
      period_start_from: '2026-12-17T11:00:00.000Z',
      period_start_to: '2026-12-17T12:00:00.000Z',
      group_by: 'queryid',
      order_by: '-load',
      main_metric: 'load',
      columns: ['load'],
      labels: [
        { key: 'service_name', value: ['catalog-sh1-1', 'catalog-mongos-1'] },
      ],
      limit: 1,
    });
  });
});

describe('toTopQuery', () => {
  it('takes the first query after the TOTAL row, with its share of the load', () => {
    expect(
      toTopQuery({
        rows: [
          row('TOTAL', 0.04),
          row('db.load.insert(?)', 0.01, 'e0f2'),
          row('db.other.find(?)', 0.005, 'bf9a'),
        ],
      })
    ).toEqual({
      label: 'load.insert',
      fingerprint: 'db.load.insert(?)',
      loadShare: 0.25,
    });
  });

  it('leaves the share out without a total, and finds nothing without queries', () => {
    expect(toTopQuery({ rows: [row('db.x.find(?)', 0.01, 'a1')] })).toEqual({
      label: 'x.find',
      fingerprint: 'db.x.find(?)',
      loadShare: undefined,
    });
    expect(toTopQuery({ rows: [row('TOTAL', 0)] })).toBeNull();
    expect(toTopQuery({})).toBeNull();
  });
});

describe('queryLabel', () => {
  it('names a query by its collection and operation', () => {
    expect(
      queryLabel('db.orders.updateOne({"customer_id":"?"},{"$set":"?"})')
    ).toBe('orders.updateOne');
    expect(queryLabel('db.fs.chunks.find({"files_id":"?"})')).toBe(
      'fs.chunks.find'
    );
    expect(queryLabel('db.runCommand({"$audit":{"db":"?"}})')).toBe(
      'runCommand'
    );
  });

  it('cuts any other fingerprint short', () => {
    const label = queryLabel(`aggregate ${'x'.repeat(80)}`);
    expect(label).toHaveLength(40);
    expect(label.endsWith('…')).toBe(true);
  });

  it('cuts the hover text of a long fingerprint at 200 characters', () => {
    const long = `db.big.find(${'"?",'.repeat(100)})`;
    const top = toTopQuery({
      rows: [{ fingerprint: long, dimension: 'a', metrics: {} }],
    });
    expect(top?.fingerprint).toHaveLength(200);
    expect(top?.label).toBe('big.find');
  });
});

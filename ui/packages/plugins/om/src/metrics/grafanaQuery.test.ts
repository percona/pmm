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

import { afterEach, describe, expect, it, vi } from 'vitest';
import { OmApiError } from '../api';
import {
  fetchMetricsDatasourceUid,
  queryInstant,
  queryRange,
} from './grafanaQuery';

const respond = (body: unknown, status = 200) =>
  vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValue(new Response(JSON.stringify(body), { status }));

afterEach(() => {
  vi.restoreAllMocks();
});

describe('fetchMetricsDatasourceUid', () => {
  it('reads the uid Grafana gave the Metrics data source', async () => {
    respond({ datasources: { Metrics: { uid: 'PA58DA' } } });

    await expect(fetchMetricsDatasourceUid()).resolves.toBe('PA58DA');
  });

  it('fails when there is no Metrics data source', async () => {
    respond({ datasources: {} });

    await expect(fetchMetricsDatasourceUid()).rejects.toBeInstanceOf(
      OmApiError
    );
  });
});

describe('queryInstant', () => {
  it('runs every query in one request and answers by key', async () => {
    const fetch = respond({
      results: {
        ops: {
          frames: [
            {
              schema: { fields: [{}, { labels: { service_id: 's1' } }] },
              data: { values: [[1], [5]] },
            },
          ],
        },
        fcv: { error: 'bad query' },
      },
    });

    const result = await queryInstant('uid', { ops: 'up', fcv: 'fcv' });

    expect(result).toEqual({
      ops: [{ labels: { service_id: 's1' }, value: 5 }],
      fcv: [],
    });
    const [url, init] = fetch.mock.calls[0];
    expect(url).toBe('/graph/api/ds/query');
    expect(JSON.parse(init?.body as string).queries).toEqual([
      expect.objectContaining({
        refId: 'ops',
        expr: 'up',
        instant: true,
        datasource: { uid: 'uid', type: 'prometheus' },
      }),
      expect.objectContaining({ refId: 'fcv', expr: 'fcv' }),
    ]);
  });

  it('reads each frame’s newest value, and skips frames with none', async () => {
    respond({
      results: {
        ops: {
          frames: [
            {
              schema: { fields: [{}, { labels: { service_id: 's1' } }] },
              data: {
                values: [
                  [1, 2],
                  [10, 20],
                ],
              },
            },
            { data: { values: [[1], [null]] } },
            { data: { values: [[1], [Number.NaN]] } },
            {},
          ],
        },
      },
    });

    await expect(queryInstant('uid', { ops: 'up' })).resolves.toEqual({
      ops: [{ labels: { service_id: 's1' }, value: 20 }],
    });
  });

  it('sends no query that has no expression', async () => {
    const fetch = respond({ results: {} });

    await queryInstant('uid', { ops: 'up', memory: undefined });

    const [, init] = fetch.mock.calls[0];
    expect(
      JSON.parse(init?.body as string).queries.map(
        (query: { refId: string }) => query.refId
      )
    ).toEqual(['ops']);
  });

  it('fails with the status when Grafana refuses', async () => {
    respond({ message: 'Forbidden' }, 403);

    await expect(queryInstant('uid', { ops: 'up' })).rejects.toMatchObject({
      status: 403,
      message: 'Forbidden',
    });
  });
});

describe('queryRange', () => {
  it('asks for one point per step and keeps every numeric point', async () => {
    const fetch = respond({
      results: {
        lag: {
          frames: [
            {
              schema: { fields: [{}, { labels: {} }] },
              data: {
                values: [
                  [1000, 2000, 3000],
                  [4, null, 6],
                ],
              },
            },
          ],
        },
      },
    });

    const result = await queryRange(
      'uid',
      { lag: 'max(lag)' },
      { from: 'now-7d', stepSeconds: 3600 }
    );

    expect(result).toEqual({
      lag: [
        {
          labels: {},
          points: [
            { timestamp: 1000, value: 4 },
            { timestamp: 3000, value: 6 },
          ],
        },
      ],
    });
    const body = JSON.parse(fetch.mock.calls[0][1]?.body as string);
    expect(body).toMatchObject({ from: 'now-7d', to: 'now' });
    expect(body.queries[0]).toMatchObject({
      refId: 'lag',
      range: true,
      instant: false,
      interval: '3600s',
      intervalMs: 3_600_000,
      maxDataPoints: 11_000,
    });
  });
});

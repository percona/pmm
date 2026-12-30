import { describe, expect, it } from 'vitest';
import type { BlockSnapshot } from './blocks.types';
import { parseSnapshot } from './parseSnapshot';

const common = {
  title: 'A block',
  from: '2026-12-30T10:00:00.000Z',
  to: '2026-12-30T11:00:00.000Z',
  fetchedAt: '2026-12-30T11:00:01.123Z',
};
const numbers = { fingerprint: 'SELECT ?', load: 0.1, count: 7, latency: 0.02 };

const snapshots: BlockSnapshot[] = [
  {
    ...common,
    type: 'timeseries',
    unit: 'percent',
    queries: [{ expr: 'up', legend: 'Up' }, { expr: 'down' }],
    threshold: { expr: 'max_connections', label: 'Limit' },
    data: {
      series: [
        {
          name: 'Up',
          points: [
            [1, 2],
            [2, -3.5],
          ],
        },
      ],
      leftOut: 1,
      step: 15,
      threshold: { value: 90, label: 'Limit' },
    },
  },
  {
    ...common,
    type: 'stat',
    query: 'up',
    data: { value: 1, points: [], step: 15 },
  },
  {
    ...common,
    type: 'bars',
    unit: 'bytes',
    query: 'up',
    labelName: 'service_name',
    limit: 10,
    data: { bars: [{ label: 'db1', value: 3 }], leftOut: 0 },
  },
  {
    ...common,
    type: 'top_queries',
    serviceName: 'db1',
    orderBy: 'load',
    limit: 5,
    data: { queries: [{ queryid: 'Q1', ...numbers }], total: 9 },
  },
  {
    ...common,
    type: 'query',
    serviceName: 'db1',
    queryid: 'Q1',
    data: { ...numbers, rowsExamined: 10, rowsSent: 1 },
  },
  {
    ...common,
    type: 'problems',
    serviceName: undefined,
    limit: 5,
    data: {
      problems: [
        {
          severity: 'critical',
          source: 'alert',
          what: 'db1 is down',
          serviceName: 'db1',
          nodeName: 'n1',
          since: '2026-12-30T09:00:00Z',
          queryid: 'Q1',
          pmmUrl: 'https://pmm.example/graph/alerting/list',
        },
      ],
      total: 1,
      skipped: [{ source: 'health', reason: 'timeout' }],
    },
  },
];

const byType = (type: BlockSnapshot['type']) => {
  const snapshot = snapshots.find((snapshot) => snapshot.type === type);
  return JSON.parse(JSON.stringify(snapshot));
};

describe('parseSnapshot', () => {
  it.each(snapshots.map((snapshot) => [snapshot.type, snapshot] as const))(
    'keeps a %s block that went through JSON',
    (_type, snapshot) => {
      expect(parseSnapshot(JSON.parse(JSON.stringify(snapshot)))).toEqual(
        snapshot
      );
    }
  );

  it('keeps the longest period that a block has', () => {
    const week = { ...byType('stat'), from: '2026-12-23T11:00:00.000Z' };

    expect(parseSnapshot(week)).toEqual(week);
  });

  it.each([
    ['no object', '[result left out to save space]'],
    ['no value', undefined],
    ['an unknown type', { ...byType('stat'), type: 'pie' }],
    ['no data', { ...byType('stat'), data: undefined }],
    [
      'a series without points',
      {
        ...byType('timeseries'),
        data: {
          ...byType('timeseries').data,
          series: [{ name: 'a', points: [] }],
        },
      },
    ],
    ['a time that is none', { ...byType('stat'), from: 'yesterday' }],
    [
      'a step that never ends',
      { ...byType('stat'), data: { ...byType('stat').data, step: 0 } },
    ],
    [
      'an unknown severity',
      {
        ...byType('problems'),
        data: {
          ...byType('problems').data,
          problems: [{ severity: 'fatal', source: 'alert', what: 'x' }],
        },
      },
    ],
    [
      'a period that ends before it starts',
      { ...byType('stat'), from: common.to, to: common.from },
    ],
    [
      'a period that is longer than any block has',
      { ...byType('timeseries'), from: '1970-01-01T00:00:00Z' },
    ],
    [
      'more points than any block has',
      {
        ...byType('stat'),
        data: { value: 1, step: 15, points: Array(501).fill([1, 2]) },
      },
    ],
    [
      'more series than any block has',
      {
        ...byType('timeseries'),
        data: {
          ...byType('timeseries').data,
          series: Array(11).fill(byType('timeseries').data.series[0]),
        },
      },
    ],
    [
      'more bars than any block has',
      {
        ...byType('bars'),
        data: { leftOut: 0, bars: Array(51).fill({ label: 'a', value: 1 }) },
      },
    ],
  ])('refuses %s', (_name, value) => {
    expect(parseSnapshot(value)).toBeUndefined();
  });
});

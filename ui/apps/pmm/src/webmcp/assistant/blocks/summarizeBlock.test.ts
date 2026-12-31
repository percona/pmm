import { expect, it } from 'vitest';
import type { MetricPoint } from 'types/metrics.types';
import { summarizeBlock } from './summarizeBlock';
import { timeseries } from './testSnapshots';

const START = Date.parse('2026-12-30T08:05:00Z') / 1000;
const pointsOf = (valueAt: (i: number) => number) =>
  Array.from(
    { length: 60 },
    (_, i): MetricPoint => [START + i * 60, valueAt(i)]
  );

it('tells the model when the level of a series changed', () => {
  const summary = summarizeBlock({
    ...timeseries,
    data: {
      ...timeseries.data,
      leftOut: 0,
      threshold: undefined,
      series: [
        { name: 'db1', points: pointsOf((i) => (i < 30 ? 5 : 12)) },
        { name: 'db2', points: pointsOf(() => 7) },
      ],
    },
  });

  expect(summary.split('\n').slice(1, 3)).toEqual([
    '- db1: min 5 ops/s, avg 8.5 ops/s, max 12 ops/s, last 12 ops/s; level changed at 2026-12-30T08:35:00.000Z from 5 ops/s to 12 ops/s',
    '- db2: min 7 ops/s, avg 7 ops/s, max 7 ops/s, last 7 ops/s',
  ]);
});

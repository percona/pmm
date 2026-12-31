import type { MetricPoint } from 'types/metrics.types';
import { describe, expect, it } from 'vitest';
import { seriesStats } from './seriesStats';

const START = 1_798_600_000;
const STEP = 60;

// Between -1 and 1, the same in every run.
const noise = (i: number) => {
  const x = Math.sin(i * 12.9898) * 43758.5453;
  return 2 * (x - Math.floor(x)) - 1;
};

const seriesOf = (count: number, valueAt: (i: number) => number) =>
  Array.from(
    { length: count },
    (_, i): MetricPoint => [START + i * STEP, valueAt(i)]
  );

const changeOf = (count: number, valueAt: (i: number) => number) =>
  seriesStats(seriesOf(count, valueAt)).change;

describe('seriesStats', () => {
  it('has the lowest, average, highest and last value', () => {
    expect(
      seriesStats([
        [1, 3],
        [2, -1],
        [3, 10],
        [4, 4],
      ])
    ).toEqual({ min: -1, avg: 4, max: 10, last: 4, change: undefined });
  });

  it.each([
    ['up', 5, 12, 120],
    ['down', 12, 5, 120],
    ['from nothing', 0, 0.5, 120],
    ['near the start', 5, 12, 20],
    ['near the end', 5, 12, 280],
  ])('finds a step %s', (_, before, after, index) => {
    expect(changeOf(300, (i) => (i < index ? before : after))).toEqual({
      at: START + index * STEP,
      before,
      after,
    });
  });

  it('finds a step in noise, and gives the typical value of each side', () => {
    const change = changeOf(300, (i) => (i < 120 ? 5 : 12) + 1.5 * noise(i));

    expect(change?.at).toBe(START + 120 * STEP);
    expect(change?.before).toBeCloseTo(5, 0);
    expect(change?.after).toBeCloseTo(12, 0);
  });

  it('finds a step next to spikes that are far higher', () => {
    expect(
      changeOf(300, (i) => (i % 60 === 7 ? 1000 : i < 120 ? 5 : 12))
    ).toEqual({ at: START + 120 * STEP, before: 5, after: 12 });
  });

  it('finds a step that a rate spreads over a few points', () => {
    const change = changeOf(240, (i) => {
      const share = Math.min(Math.max((i - 100) / 20, 0), 1);
      return 5 + 7 * share;
    });

    expect(change).toMatchObject({ before: 5, after: 12 });
    expect(change?.at).toBeGreaterThan(START + 100 * STEP);
    expect(change?.at).toBeLessThan(START + 120 * STEP);
  });

  it('takes the first point after a gap, however the points are spaced', () => {
    const points: MetricPoint[] = [
      ...Array.from({ length: 40 }, (_, i): MetricPoint => [i * 15, 5]),
      ...Array.from({ length: 12 }, (_, i): MetricPoint => [5000 + i * 90, 12]),
    ];

    expect(seriesStats(points).change).toEqual({
      at: 5000,
      before: 5,
      after: 12,
    });
  });

  it.each<[string, (i: number) => number]>([
    ['a flat series', () => 7],
    ['a series of zeros', () => 0],
    ['noise', (i) => 10 + 5 * noise(i)],
    ['noise of a few whole numbers', (i) => Math.round(1.5 + noise(i))],
    ['a spike', (i) => (i >= 150 && i < 160 ? 100 : 5 + noise(i))],
    ['a short spike at the end', (i) => (i >= 297 ? 100 : 5 + noise(i))],
    ['a slow drift', (i) => i],
    ['a slow drift in noise', (i) => i + 10 * noise(i)],
    ['growth that speeds up', (i) => Math.exp(i / 60)],
    ['a rise that levels off', (i) => Math.min(i, 150)],
    ['a step that is small for the values', (i) => (i < 120 ? 100 : 110)],
  ])('reports no change for %s', (_, valueAt) => {
    expect(changeOf(300, valueAt)).toBeUndefined();
  });

  const sine = (x: number) => 10 + 8 * Math.sin(2 * Math.PI * x);
  // Rises, then drops at once.
  const saw = (x: number) => 10 + 100 * (x % 1);
  const pulse = (x: number) => (x % 1 < 0.1 ? 40 : 5);
  const square = (x: number) => (x % 1 < 0.5 ? 40 : 5);

  it.each([
    ['half a wave', sine, 0.5],
    ['one wave', sine, 1],
    ['a few waves', sine, 3],
    ['many waves', sine, 24],
    ['a value that fills up and is emptied', saw, 2],
    ['short jobs', pulse, 3],
    ['long jobs', square, 3],
  ])('reports no change for %s, wherever it starts', (_, wave, periods) => {
    for (let phase = 0; phase < 1; phase += 0.05) {
      expect(
        changeOf(300, (i) => wave((periods * i) / 300 + phase))
      ).toBeUndefined();
    }
  });

  it('needs enough points on both sides', () => {
    const step = (i: number) => (i < 5 ? 5 : 12);

    expect(changeOf(9, step)).toBeUndefined();
    expect(changeOf(10, step)).toBeDefined();
    expect(seriesStats([[START, 5]])).toEqual({
      min: 5,
      avg: 5,
      max: 5,
      last: 5,
      change: undefined,
    });
  });
});

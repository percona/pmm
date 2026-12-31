import type { MetricPoint } from 'types/metrics.types';

// A change from one level to another that lasts, with the typical value of each side.
export interface LevelChange {
  // Unix seconds, of the first point of the new level.
  at: number;
  before: number;
  after: number;
}

export interface SeriesStats {
  min: number;
  avg: number;
  max: number;
  last: number;
  change?: LevelChange;
}

// Each level lasts for at least this share of the points, and this many.
const MIN_SHARE = 0.05;
const MIN_POINTS = 5;
// Below MIN_SHARE, so that a spike is cut and the shortest level is not.
const CLIPPED_SHARE = 0.03;
// The change is at least this share of the higher level.
const MIN_CHANGE = 0.2;
// The values of the two sides are at least this share of the change apart. Those of a drift or a wave stay under 0.3.
const MIN_GAP = 0.4;
// Each side can have this many outliers, as a share of the points of the shorter one.
const OUTLIERS = 0.1;

const quantile = (sorted: number[], share: number) =>
  sorted[Math.round((sorted.length - 1) * share)];

const sum = (values: number[]) =>
  values.reduce((total, value) => total + value, 0);

const sort = (values: number[]) => [...values].sort((a, b) => a - b);

// Where to cut the values in two, so that each side is as close to its own average as possible.
const bestSplit = (values: number[], minPoints: number) => {
  const total = sum(values);
  let left = sum(values.slice(0, minPoints));
  let best = { index: minPoints, gain: -1 };
  for (let index = minPoints; index <= values.length - minPoints; index++) {
    const rest = values.length - index;
    const gain = index * rest * (left / index - (total - left) / rest) ** 2;
    if (gain > best.gain) {
      best = { index, gain };
    }
    left += values[index];
  }
  return best.index;
};

// The largest lasting change of a series: a spike, noise, a wave or a slow drift is none.
const findChange = (
  points: MetricPoint[],
  values: number[]
): LevelChange | undefined => {
  const minPoints = Math.max(MIN_POINTS, Math.ceil(values.length * MIN_SHARE));
  if (values.length < 2 * minPoints) {
    return undefined;
  }
  const sorted = sort(values);
  const lowest = quantile(sorted, CLIPPED_SHARE);
  const highest = quantile(sorted, 1 - CLIPPED_SHARE);
  const index = bestSplit(
    values.map((value) => Math.min(Math.max(value, lowest), highest)),
    minPoints
  );
  const left = sort(values.slice(0, index));
  const right = sort(values.slice(index));
  const [before, after] = [left, right].map((side) => quantile(side, 0.5));
  const [low, high] = before < after ? [left, right] : [right, left];
  const outliers = Math.floor(Math.min(low.length, high.length) * OUTLIERS);
  const gap = high[outliers] - low[low.length - 1 - outliers];
  const change = Math.abs(after - before);
  return change > 0 &&
    change >= MIN_CHANGE * Math.max(Math.abs(before), Math.abs(after)) &&
    gap >= MIN_GAP * change
    ? { at: points[index][0], before, after }
    : undefined;
};

// The numbers of a series that say most about it. A series has at least one point.
export const seriesStats = (points: MetricPoint[]): SeriesStats => {
  const values = points.map(([, value]) => value);
  return {
    min: Math.min(...values),
    avg: sum(values) / values.length,
    max: Math.max(...values),
    last: values[values.length - 1],
    change: findChange(points, values),
  };
};

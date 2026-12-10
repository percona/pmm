import {
  DAY_MS,
  MINUTE_MS,
  TIME_SERIES_CHART_DAY_STEPS,
  TIME_SERIES_CHART_GAP_SPACINGS,
  TIME_SERIES_CHART_GAP_STEPS,
  TIME_SERIES_CHART_MINUTE_STEPS,
  TIME_SERIES_CHART_OFFSET_BUCKET_MS,
  TIME_SERIES_CHART_TICKS,
  TIME_SERIES_CHART_TIME_TICKS,
} from './time-series-chart.constants';
import type { TimeSeriesChartSeries } from './time-series-chart.types';

const toMs = (timestamp: Date | number | string) =>
  typeof timestamp === 'number' ? timestamp : new Date(timestamp).getTime();

const median = (numbers: number[]) => {
  const sorted = [...numbers].sort((a, b) => a - b);
  return sorted[Math.floor(sorted.length / 2)];
};

// Adds one time with no value inside each gap, so no line is drawn across it.
export const alignSeries = (series: TimeSeriesChartSeries[], step?: number) => {
  const byTime = series.map(
    ({ data }) =>
      new Map(data.map((point) => [toMs(point.timestamp), point.value]))
  );
  const sampled = [
    ...new Set(byTime.flatMap((points) => [...points.keys()])),
  ].sort((a, b) => a - b);
  const spacing =
    step ??
    median(sampled.slice(1).map((time, index) => time - sampled[index]));
  const gap =
    spacing *
    (step ? TIME_SERIES_CHART_GAP_STEPS : TIME_SERIES_CHART_GAP_SPACINGS);
  const times = sampled.flatMap((time, index) =>
    index > 0 && time - sampled[index - 1] > gap
      ? [sampled[index - 1] + spacing, time]
      : [time]
  );
  return {
    times: times.map((time) => new Date(time)),
    values: byTime.map((points) =>
      times.map((time) => {
        const value = points.get(time);
        return value !== undefined && Number.isFinite(value) ? value : null;
      })
    ),
  };
};

const roundFloat = (value: number) => Number(value.toPrecision(12));

const niceStep = (span: number) => {
  const magnitude = 10 ** Math.floor(Math.log10(span));
  const ratio = span / magnitude;
  return (ratio <= 1 ? 1 : ratio <= 2 ? 2 : ratio <= 5 ? 5 : 10) * magnitude;
};

// Starts at 0 so areas sit on a baseline; explicit ticks keep one at the top of the range.
export const valueRange = (values: (number | null)[][], threshold?: number) => {
  let min = Math.min(0, threshold ?? 0);
  let max = Math.max(0, threshold ?? 0);
  for (const row of values) {
    for (const value of row) {
      if (value !== null) {
        min = Math.min(min, value);
        max = Math.max(max, value);
      }
    }
  }
  const flat = min === max;
  if (flat) {
    max = 1;
  }
  const step = niceStep((max - min) / TIME_SERIES_CHART_TICKS);
  const first = Math.floor(roundFloat(min / step));
  const top = roundFloat(max / step);
  // A maximum on the top tick would sit on the plot's edge, half clipped.
  const last =
    Math.ceil(top) + (!flat && max > 0 && Number.isInteger(top) ? 1 : 0);
  const tickInterval = Array.from({ length: last - first + 1 }, (_, index) =>
    roundFloat((first + index) * step)
  );
  return {
    min: tickInterval[0],
    max: tickInterval[tickInterval.length - 1],
    tickInterval,
  };
};

export const spansDays = (start: Date, end: Date) =>
  end.getTime() - start.getTime() > DAY_MS;

// The zone's offset from UTC at an instant; offsets change only at daylight-saving transitions, which fall on quarter hours.
const zoneOffset = (timeZone: string) => {
  if (timeZone === 'UTC') {
    return () => 0;
  }
  const wallClock = new Intl.DateTimeFormat('en-US', {
    timeZone,
    hourCycle: 'h23',
    year: 'numeric',
    month: 'numeric',
    day: 'numeric',
    hour: 'numeric',
    minute: 'numeric',
    second: 'numeric',
  });
  const offsets = new Map<number, number>();
  return (time: number) => {
    const bucket = Math.floor(time / TIME_SERIES_CHART_OFFSET_BUCKET_MS);
    let offset = offsets.get(bucket);
    if (offset === undefined) {
      const parts = Object.fromEntries(
        wallClock
          .formatToParts(time)
          .map(({ type, value }) => [type, Number(value)])
      );
      offset =
        Date.UTC(
          parts.year,
          parts.month - 1,
          parts.day,
          parts.hour,
          parts.minute,
          parts.second
        ) -
        Math.floor(time / 1000) * 1000;
      offsets.set(bucket, offset);
    }
    return offset;
  };
};

// Instants of the zone's midnights, or of its whole minutes at a step, between two instants.
export const zoneTicks = (
  start: Date,
  end: Date,
  timeZone: string,
  days: boolean
) => {
  const offsetAt = zoneOffset(timeZone);
  const from = start.getTime();
  const to = end.getTime();
  const span = (to - from) / TIME_SERIES_CHART_TIME_TICKS;
  const steps = days
    ? TIME_SERIES_CHART_DAY_STEPS.map((step) => step * DAY_MS)
    : TIME_SERIES_CHART_MINUTE_STEPS.map((step) => step * MINUTE_MS);
  const step = steps.find((size) => size >= span) ?? steps[steps.length - 1];
  const ticks = new Set<number>();
  for (
    let wall = Math.ceil((from + offsetAt(from)) / step) * step;
    wall <= to + offsetAt(to);
    wall += step
  ) {
    // A wall time skipped by daylight saving resolves to a neighbour, which the set drops.
    const time = wall - offsetAt(wall - offsetAt(wall));
    if (time >= from && time <= to) {
      ticks.add(time);
    }
  }
  return ticks.size > 0 ? [...ticks].map((time) => new Date(time)) : [start];
};

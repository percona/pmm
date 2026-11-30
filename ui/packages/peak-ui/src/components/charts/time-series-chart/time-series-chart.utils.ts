import {
  DAY_MS,
  TIME_SERIES_CHART_DATE_FORMAT,
  TIME_SERIES_CHART_TICKS,
  TIME_SERIES_CHART_TIME_FORMAT,
} from './time-series-chart.constants';
import type { TimeSeriesChartSeries } from './time-series-chart.types';

const toMs = (timestamp: Date | number | string) =>
  typeof timestamp === 'number' ? timestamp : new Date(timestamp).getTime();

export const alignSeries = (series: TimeSeriesChartSeries[]) => {
  const byTime = series.map(
    ({ data }) =>
      new Map(data.map((point) => [toMs(point.timestamp), point.value]))
  );
  const times = [
    ...new Set(byTime.flatMap((points) => [...points.keys()])),
  ].sort((a, b) => a - b);
  return {
    times: times.map((time) => new Date(time)),
    values: byTime.map((points) =>
      times.map((time) => points.get(time) ?? null)
    ),
  };
};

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
  if (min === max) {
    max = 1;
  }
  const step = niceStep((max - min) / TIME_SERIES_CHART_TICKS);
  const first = Math.floor(min / step);
  const tickInterval = Array.from(
    { length: Math.ceil(max / step) - first + 1 },
    (_, index) => Number(((first + index) * step).toPrecision(12))
  );
  return {
    min: tickInterval[0],
    max: tickInterval[tickInterval.length - 1],
    tickInterval,
  };
};

export const spansDays = (times: Date[]) =>
  times.length > 1 &&
  times[times.length - 1].getTime() - times[0].getTime() > DAY_MS;

export const formatTick = (time: Date, days: boolean) =>
  (days ? TIME_SERIES_CHART_DATE_FORMAT : TIME_SERIES_CHART_TIME_FORMAT).format(
    time
  );

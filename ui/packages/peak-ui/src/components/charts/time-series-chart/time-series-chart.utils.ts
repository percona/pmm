import {
  DAY_MS,
  TIME_SERIES_CHART_TICK_FORMATS,
  TIME_SERIES_CHART_TICKS,
} from './time-series-chart.constants';
import type {
  TimeSeriesChartSeries,
  TimeSeriesChartTimeZone,
} from './time-series-chart.types';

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

export const spansDays = (times: Date[]) =>
  times.length > 1 &&
  times[times.length - 1].getTime() - times[0].getTime() > DAY_MS;

export const formatTick = (time: Date, days: boolean, zoned: boolean) => {
  const formats = TIME_SERIES_CHART_TICK_FORMATS[zoned ? 'zoned' : 'local'];
  return (days ? formats.date : formats.time).format(time);
};

export const resolveTimeZone = (timeZone: TimeSeriesChartTimeZone) => {
  if (timeZone === 'local') {
    return undefined;
  }
  const zone = timeZone === 'utc' ? 'UTC' : timeZone;
  try {
    return new Intl.DateTimeFormat(undefined, {
      timeZone: zone,
    }).resolvedOptions().timeZone;
  } catch {
    return undefined;
  }
};

const wallClockFormats = new Map<string, Intl.DateTimeFormat>();

const wallClockFormat = (timeZone: string) => {
  let format = wallClockFormats.get(timeZone);
  if (!format) {
    format = new Intl.DateTimeFormat('en-US', {
      timeZone,
      hourCycle: 'h23',
      year: 'numeric',
      month: 'numeric',
      day: 'numeric',
      hour: 'numeric',
      minute: 'numeric',
      second: 'numeric',
    });
    wallClockFormats.set(timeZone, format);
  }
  return format;
};

// How far the zone's wall clock is ahead of UTC at that moment, daylight saving included.
export const zoneOffsetMs = (time: number, timeZone: string) => {
  const parts = Object.fromEntries(
    wallClockFormat(timeZone)
      .formatToParts(time)
      .map(({ type, value }) => [type, Number(value)])
  );
  const wallClock = Date.UTC(
    parts.year,
    parts.month - 1,
    parts.day,
    parts.hour,
    parts.minute,
    parts.second
  );
  return wallClock - (time - (((time % 1000) + 1000) % 1000));
};

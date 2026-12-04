import {
  DAY_MS,
  TIME_SERIES_CHART_DATE_FORMAT,
  TIME_SERIES_CHART_OFFSET_BUCKET_MS,
  TIME_SERIES_CHART_TICKS,
  TIME_SERIES_CHART_TIME_FORMAT,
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

export const formatTick = (time: Date, days: boolean) =>
  (days ? TIME_SERIES_CHART_DATE_FORMAT : TIME_SERIES_CHART_TIME_FORMAT).format(
    time
  );

export const resolveTimeZone = (timeZone: TimeSeriesChartTimeZone) => {
  const local = Intl.DateTimeFormat().resolvedOptions().timeZone;
  if (timeZone === 'local') {
    return local;
  }
  try {
    return new Intl.DateTimeFormat(undefined, {
      timeZone,
    }).resolvedOptions().timeZone;
  } catch {
    return local;
  }
};

// Moves each time by the zone's offset at that moment, so a UTC scale shows the zone's wall clock.
export const shiftToZone = (times: Date[], timeZone: string) => {
  if (timeZone === 'UTC') {
    return times;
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
  // Offsets change only at daylight-saving transitions, which fall on quarter hours.
  const offsets = new Map<number, number>();
  const offsetAt = (time: number) => {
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
  return times.map(
    (time) => new Date(time.getTime() + offsetAt(time.getTime()))
  );
};

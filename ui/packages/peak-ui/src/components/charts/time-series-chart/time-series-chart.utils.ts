import type { TypographyStyle } from '@mui/material/styles';
import {
  DAY_MS,
  MINUTE_MS,
  TIME_SERIES_CHART_DAY_STEPS,
  TIME_SERIES_CHART_GAP_SPACINGS,
  TIME_SERIES_CHART_GAP_STEPS,
  TIME_SERIES_CHART_LABEL_FONT_SIZE,
  TIME_SERIES_CHART_LABEL_SPACE,
  TIME_SERIES_CHART_MINUTE_STEPS,
  TIME_SERIES_CHART_OFFSET_BUCKET_MS,
  TIME_SERIES_CHART_TICKS,
  TIME_SERIES_CHART_TIME_TICKS,
} from './time-series-chart.constants';
import type { TimeSeriesChartSeries } from './time-series-chart.types';

const toMs = (timestamp: Date | number | string) =>
  typeof timestamp === 'number' ? timestamp : new Date(timestamp).getTime();

export const median = (numbers: number[]) => {
  const sorted = [...numbers].sort((a, b) => a - b);
  const middle = Math.floor(sorted.length / 2);
  return sorted.length % 2 === 0
    ? (sorted[middle - 1] + sorted[middle]) / 2
    : sorted[middle];
};

// Puts every series on one time list. A series breaks only at gaps in its own samples; between
// two of its samples it is interpolated at other series' times, marked as not measured.
export const alignSeries = (series: TimeSeriesChartSeries[], step?: number) => {
  const samples = series.map(({ data }) =>
    [
      ...new Map(
        data.map((point) => [toMs(point.timestamp), point.value])
      ).entries(),
    ]
      .map(([time, value]) => ({ time, value }))
      .sort((a, b) => a.time - b.time)
  );
  const spacings = samples.map(
    (points) =>
      step ??
      median(
        points.slice(1).map((point, index) => point.time - points[index].time)
      )
  );
  const gaps = spacings.map(
    (spacing) =>
      spacing *
      (step ? TIME_SERIES_CHART_GAP_STEPS : TIME_SERIES_CHART_GAP_SPACINGS)
  );
  const times = [
    ...new Set([
      ...samples.flatMap((points) => points.map(({ time }) => time)),
      ...samples.flatMap((points, index) =>
        points
          .slice(1)
          .flatMap((point, at) =>
            point.time - points[at].time > gaps[index]
              ? [points[at].time + spacings[index]]
              : []
          )
      ),
    ]),
  ].sort((a, b) => a - b);
  const aligned = samples.map((points, index) => {
    let next = 0;
    return times.map((time) => {
      while (next < points.length && points[next].time < time) {
        next += 1;
      }
      const after = points[next];
      if (after?.time === time) {
        return Number.isFinite(after.value)
          ? { value: after.value, measured: true }
          : { value: null, measured: false };
      }
      const before = points[next - 1];
      if (
        !before ||
        !after ||
        after.time - before.time > gaps[index] ||
        !Number.isFinite(before.value) ||
        !Number.isFinite(after.value)
      ) {
        return { value: null, measured: false };
      }
      const share = (time - before.time) / (after.time - before.time);
      return {
        value: before.value + (after.value - before.value) * share,
        measured: false,
      };
    });
  });
  return {
    times: times.map((time) => new Date(time)),
    values: aligned.map((row) => row.map(({ value }) => value)),
    measured: aligned.map((row) => row.map(({ measured }) => measured)),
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

// x-charts' own 'auto' fits only the lowest and the highest label, and cuts a longer one between them.
export const valueAxisWidth = (
  labels: string[],
  { fontFamily, fontWeight, letterSpacing }: TypographyStyle
) => {
  const probe = document.createElement('span');
  Object.assign(probe.style, {
    position: 'absolute',
    visibility: 'hidden',
    whiteSpace: 'pre',
    fontSize: `${TIME_SERIES_CHART_LABEL_FONT_SIZE}px`,
    fontFamily,
    fontWeight,
    letterSpacing,
  });
  probe.textContent = labels.join('\n');
  document.body.append(probe);
  const { width } = probe.getBoundingClientRect();
  probe.remove();
  return width > 0 ? Math.ceil(width) + TIME_SERIES_CHART_LABEL_SPACE : 'auto';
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
  const edges = [offsetAt(from), offsetAt(to)];
  const ticks = new Set<number>();
  for (
    let wall = Math.ceil((from + Math.min(...edges)) / step) * step;
    wall <= to + Math.max(...edges);
    wall += step
  ) {
    // A wall time repeated at fall-back has two instants, one skipped at spring-forward has none.
    const near = wall - offsetAt(wall);
    for (const offset of [
      offsetAt(near - DAY_MS / 2),
      offsetAt(near + DAY_MS / 2),
    ]) {
      const time = wall - offset;
      if (time >= from && time <= to && offsetAt(time) === offset) {
        ticks.add(time);
      }
    }
  }
  return ticks.size > 0
    ? [...ticks].sort((a, b) => a - b).map((time) => new Date(time))
    : [start];
};

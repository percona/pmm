import { tz } from '@date-fns/tz';
import { format, formatDuration, isSameDay } from 'date-fns';
import { HOME_PATH } from 'lib/constants';
import type { MetricPoint } from 'types/metrics.types';
import { qanQueryPath } from '../../uiState';
import type { PmmPage } from '../pmmPage';
import { Messages } from './blocks.messages';
import type { BlockSnapshot, Unit } from './blocks.types';

type Scale = [factor: number, suffix: string][];

const SECONDS: Scale = [
  [86400, ' d'],
  [3600, ' h'],
  [60, ' min'],
  [1, ' s'],
  [1e-3, ' ms'],
  [1e-6, ' µs'],
];
const BYTES: Scale = [
  [1024 ** 4, ' TiB'],
  [1024 ** 3, ' GiB'],
  [1024 ** 2, ' MiB'],
  [1024, ' KiB'],
  [1, ' B'],
];
const SHORT: Scale = [
  [1e12, 'T'],
  [1e9, 'B'],
  [1e6, 'M'],
  [1e3, 'k'],
  [1, ''],
];

// At most two decimals, and three significant digits for what they would round to 0.
const trim = (value: number) =>
  String(
    Number(Math.abs(value) < 0.01 ? value.toPrecision(3) : value.toFixed(2))
  );

const scaled = (value: number, scale: Scale) => {
  const [factor, suffix] =
    scale.find(([factor]) =>
      value === 0 ? factor === 1 : Math.abs(value) >= factor
    ) ?? scale[scale.length - 1];
  return `${trim(value / factor)}${suffix}`;
};

export const formatValue = (value: number, unit?: Unit): string => {
  switch (unit) {
    case 's':
      return scaled(value, SECONDS);
    case 'ms':
      return scaled(value / 1000, SECONDS);
    case 'percent':
      return `${trim(value)}%`;
    case 'percentunit':
      return `${trim(value * 100)}%`;
    case 'bytes':
      return scaled(value, BYTES);
    case 'ops':
      return `${scaled(value, SHORT)} ops/s`;
    default:
      return scaled(value, SHORT);
  }
};

export const toChartPoints = (points: MetricPoint[]) =>
  points.map(([time, value]) => ({ timestamp: time * 1000, value }));

// Query Analytics over the block's period: one query, or the ranking of the service without a query ID.
export const qanPath = (
  {
    serviceName,
    from,
    to,
  }: Pick<BlockSnapshot<'top_queries'>, 'serviceName' | 'from' | 'to'>,
  queryid?: string
) =>
  qanQueryPath({
    queryid,
    serviceName,
    from: String(Date.parse(from)),
    to: String(Date.parse(to)),
  });

// The page of PMM with the block's data.
export const blockPage = (snapshot: BlockSnapshot): PmmPage => {
  const { from, to } = snapshot;
  switch (snapshot.type) {
    case 'top_queries':
      return { label: Messages.openInQan, path: qanPath(snapshot) };
    case 'query':
      return {
        label: Messages.openInQan,
        path: qanPath(snapshot, snapshot.queryid),
      };
    case 'problems':
      return { label: Messages.openProblems, path: HOME_PATH };
    case 'timeseries':
      return {
        label: Messages.openInExplore,
        explore: { exprs: snapshot.queries.map(({ expr }) => expr), from, to },
      };
    default:
      return {
        label: Messages.openInExplore,
        explore: {
          exprs: [snapshot.query],
          from,
          to,
          instant: snapshot.type === 'bars',
        },
      };
  }
};

const MINUTE_MS = 60_000;

// The time of day, with the date unless it is today's.
export const formatTime = (time: string, timezone: string, now: Date) => {
  const zone = { in: tz(timezone) };
  return format(
    time,
    isSameDay(time, now, zone) ? 'HH:mm' : 'MMM d, HH:mm',
    zone
  );
};

// For paper, which is read on other days and in other places.
export const formatFullTime = (time: string, timezone: string) =>
  `${format(time, 'MMM d, yyyy, HH:mm', { in: tz(timezone) })} (${timezone})`;

interface ShownPeriod {
  from: string;
  to: string;
  fetchedAt?: string;
}

// Whether the period ended when its data was read.
export const endedNow = ({ to, fetchedAt }: ShownPeriod) =>
  fetchedAt !== undefined && Date.parse(fetchedAt) - Date.parse(to) < MINUTE_MS;

// The period in words, such as "Last 6 hours, until 14:05"; one that ended before the answer shows both ends.
export const formatPeriod = (
  period: ShownPeriod,
  timezone: string,
  now: Date
) => {
  const { from, to } = period;
  if (from === to) {
    return Messages.at(formatTime(to, timezone, now));
  }
  const minutes = Math.round((Date.parse(to) - Date.parse(from)) / MINUTE_MS);
  if (!endedNow(period) || minutes < 1) {
    return Messages.period(
      formatTime(from, timezone, now),
      formatTime(to, timezone, now)
    );
  }
  return Messages.lastPeriod(
    formatDuration({
      days: Math.floor(minutes / 1440),
      hours: Math.floor((minutes % 1440) / 60),
      minutes: minutes % 60,
    }),
    formatTime(to, timezone, now)
  );
};

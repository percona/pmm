import { lineClasses } from '@mui/x-charts/LineChart';
import { defaultTimeFormatter } from '../charts.utils';
import type { TimeSeriesChartTimeZone } from './time-series-chart.types';

export const TIME_SERIES_CHART_DEFAULT_HEIGHT = 200;
export const TIME_SERIES_CHART_TICKS = 5;
export const DAY_MS = 24 * 60 * 60 * 1000;
export const TIME_SERIES_CHART_MARGIN = {
  top: 8,
  right: 8,
  bottom: 0,
  left: 0,
};
const tickFormats = (timeZone?: string) => ({
  date: new Intl.DateTimeFormat(undefined, {
    month: 'short',
    day: 'numeric',
    timeZone,
  }),
  time: new Intl.DateTimeFormat(undefined, {
    hour: '2-digit',
    minute: '2-digit',
    timeZone,
  }),
});
export const TIME_SERIES_CHART_TICK_FORMATS: Record<
  TimeSeriesChartTimeZone,
  ReturnType<typeof tickFormats>
> = { local: tickFormats(), utc: tickFormats('UTC') };
export const TIME_SERIES_CHART_TIME_FORMATTERS: Record<
  TimeSeriesChartTimeZone,
  (time: Date) => string
> = {
  local: defaultTimeFormatter,
  utc: (time) => time.toLocaleString(undefined, { timeZone: 'UTC' }),
};
export const TIME_SERIES_CHART_AREA_SX = {
  [`& .${lineClasses.area}`]: { fillOpacity: 0.2 },
};

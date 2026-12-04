import { lineClasses } from '@mui/x-charts/LineChart';

export const TIME_SERIES_CHART_DEFAULT_HEIGHT = 200;
export const TIME_SERIES_CHART_TICKS = 5;
export const DAY_MS = 24 * 60 * 60 * 1000;
export const TIME_SERIES_CHART_MARGIN = {
  top: 8,
  right: 8,
  bottom: 0,
  left: 0,
};
// Ticks are shifted onto the UTC scale, so their wall-clock time reads in UTC.
export const TIME_SERIES_CHART_DATE_FORMAT = new Intl.DateTimeFormat(
  undefined,
  { month: 'short', day: 'numeric', timeZone: 'UTC' }
);
export const TIME_SERIES_CHART_TIME_FORMAT = new Intl.DateTimeFormat(
  undefined,
  { hour: '2-digit', minute: '2-digit', timeZone: 'UTC' }
);
export const TIME_SERIES_CHART_TOOLTIP_TIME = {
  year: 'numeric',
  month: 'numeric',
  day: 'numeric',
  hour: 'numeric',
  minute: '2-digit',
  second: '2-digit',
} as const;
export const TIME_SERIES_CHART_OFFSET_BUCKET_MS = 15 * 60 * 1000;
export const TIME_SERIES_CHART_AREA_SX = {
  [`& .${lineClasses.area}`]: { fillOpacity: 0.2 },
};

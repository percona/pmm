import { lineClasses } from '@mui/x-charts/LineChart';

export const TIME_SERIES_CHART_DEFAULT_HEIGHT = 200;
export const TIME_SERIES_CHART_TICKS = 5;
// The font size of x-charts' axis labels, and the space its automatic width keeps beside them.
export const TIME_SERIES_CHART_LABEL_FONT_SIZE = 12;
export const TIME_SERIES_CHART_LABEL_SPACE = 12;
export const DAY_MS = 24 * 60 * 60 * 1000;
// The right side has room for half the label of a tick at the end of the time axis, which x-charts cuts otherwise.
export const TIME_SERIES_CHART_MARGIN = {
  top: 8,
  right: 24,
  bottom: 0,
  left: 0,
};
export const MINUTE_MS = 60 * 1000;
export const TIME_SERIES_CHART_TIME_TICKS = 8;
export const TIME_SERIES_CHART_DAY_STEPS = [1, 2, 7, 14, 28];
export const TIME_SERIES_CHART_MINUTE_STEPS = [
  1, 5, 10, 15, 30, 60, 120, 180, 360, 720,
];
export const TIME_SERIES_CHART_DATE_TICK = {
  month: 'short',
  day: 'numeric',
} as const;
export const TIME_SERIES_CHART_TIME_TICK = {
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
} as const;
export const TIME_SERIES_CHART_GAP_STEPS = 1.5;
export const TIME_SERIES_CHART_GAP_SPACINGS = 2;
export const TIME_SERIES_CHART_OFFSET_BUCKET_MS = 15 * 60 * 1000;
export const TIME_SERIES_CHART_AREA_SX = {
  [`& .${lineClasses.area}`]: { fillOpacity: 0.2 },
};

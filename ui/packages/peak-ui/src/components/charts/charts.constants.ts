import type { Theme } from '@mui/material/styles';

export const SPARKLINE_DEFAULT_HEIGHT = 48;

export const CHARTS_EMPTY_TEXT = 'No data';

export const TABULAR_NUMS = { fontVariantNumeric: 'tabular-nums' } as const;

export const CHARTS_NUMBER_FORMAT = new Intl.NumberFormat(undefined, {
  maximumFractionDigits: 2,
});

export const CHARTS_TOOLTIP_TIME = {
  year: 'numeric',
  month: 'numeric',
  day: 'numeric',
  hour: 'numeric',
  minute: '2-digit',
  second: '2-digit',
  hourCycle: 'h23',
} as const;

export const CHART_FOCUS_RING = (theme: Theme) => ({
  borderRadius: `${theme.shape.borderRadiusXs}px`,
  '&:has(:focus-visible)': {
    outline: `2px solid ${theme.palette.primary.main}`,
    outlineOffset: 2,
  },
});

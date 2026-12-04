import type { BoxProps } from '@mui/material/Box';
import type { ReactNode } from 'react';
import type { ChartColor } from '../../../design/chart-colors';
import type { SparklinePoint } from '../sparkline';

export interface TimeSeriesChartSeries {
  /** Name of the series, shown in the legend and the tooltip. */
  label: string;
  /** The points to draw, oldest first; the same point shape as a sparkline's. */
  data: SparklinePoint[];
  /**
   * Theme color of the line: `primary` or a `palette.charts` key.
   * @default the series' position in `palette.charts`: `chart1`, `chart2`, …
   */
  color?: ChartColor;
  /** Fills the area under the line, for a level over time. */
  area?: boolean;
}

/** Where the time axis puts days and hours: `local` for the viewer's time zone, `utc`, or an IANA zone such as "Europe/Prague". */
export type TimeSeriesChartTimeZone = 'local' | 'utc' | (string & {});

export interface TimeSeriesChartThreshold {
  /** The value the dashed reference line marks, such as a target or a limit. */
  value: number;
  /** Names the line in the legend, such as "1 h target". */
  label: string;
}

export interface TimeSeriesChartProps extends Omit<
  BoxProps,
  'children' | 'color' | 'height' | 'width' | 'title' | 'ref'
> {
  /** The lines to draw over one shared time axis. */
  series: TimeSeriesChartSeries[];
  /** Heading above the chart, next to the legend; it also names the chart for screen readers unless `ariaLabel` is set. */
  title?: ReactNode;
  /** A dashed horizontal line, named in the legend, such as a target the values should stay above. */
  threshold?: TimeSeriesChartThreshold;
  /**
   * Height of the chart with its axes, in pixels; the title and legend sit above it.
   * @default 200
   */
  height?: number;
  /** Fixed width in pixels; without it the chart fills its container. */
  width?: number;
  /** Turns a value into the text on the value axis and in the tooltip, such as "2 h"; pass values in a unit whose round numbers read well. */
  valueFormatter?: (value: number) => string;
  /** Turns a point's time into the text shown in the tooltip; keep it in the chart's `timeZone`. */
  timeFormatter?: (time: Date) => string;
  /**
   * The time zone of the axis ticks and the default tooltip time: the viewer's, UTC, or an IANA zone such as the user's PMM preference; an unknown zone falls back to the viewer's.
   * @default 'local'
   */
  timeZone?: TimeSeriesChartTimeZone;
  /** What screen readers announce for the chart. */
  ariaLabel?: string;
  /** Shows a placeholder while the data loads. */
  loading?: boolean;
  /**
   * What shows in place of the chart when no series has points.
   * @default 'No data'
   */
  emptyText?: ReactNode;
}

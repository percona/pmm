import { forwardRef, useId, useMemo } from 'react';
import Box from '@mui/material/Box';
import Skeleton from '@mui/material/Skeleton';
import Typography from '@mui/material/Typography';
import { useTheme } from '@mui/material/styles';
import { ChartsReferenceLine } from '@mui/x-charts/ChartsReferenceLine';
import { LineChart } from '@mui/x-charts/LineChart';
import type {
  AxisValueFormatterContext,
  XAxis,
  YAxis,
} from '@mui/x-charts/models';
import {
  CHART_SERIES_COLORS,
  getChartColor,
} from '../../../design/chart-colors';
import { CHART_FOCUS_RING, CHARTS_EMPTY_TEXT } from '../charts.constants';
import { defaultValueFormatter } from '../charts.utils';
import TimeSeriesChartLegend, {
  type LegendItem,
} from './time-series-chart-legend';
import {
  DAY_MS,
  TIME_SERIES_CHART_AREA_SX,
  TIME_SERIES_CHART_DEFAULT_HEIGHT,
  TIME_SERIES_CHART_MARGIN,
} from './time-series-chart.constants';
import type { TimeSeriesChartProps } from './time-series-chart.types';
import {
  alignSeries,
  formatTick,
  resolveTimeZone,
  spansDays,
  valueRange,
  zoneOffsetMs,
} from './time-series-chart.utils';

const TimeSeriesChart = forwardRef<HTMLDivElement, TimeSeriesChartProps>(
  (
    {
      series,
      title,
      threshold,
      height = TIME_SERIES_CHART_DEFAULT_HEIGHT,
      width,
      valueFormatter = defaultValueFormatter,
      timeZone = 'local',
      timeFormatter,
      ariaLabel,
      loading = false,
      emptyText = CHARTS_EMPTY_TEXT,
      sx,
      ...rest
    },
    ref
  ) => {
    const theme = useTheme();
    const titleId = useId();
    const thresholdColor = theme.palette.text.secondary;
    const { times, values } = useMemo(() => alignSeries(series), [series]);
    const days = spansDays(times);
    const zone = useMemo(() => resolveTimeZone(timeZone), [timeZone]);
    const axisTimes = useMemo(
      () =>
        zone
          ? times.map(
              (time) =>
                new Date(time.getTime() + zoneOffsetMs(time.getTime(), zone))
            )
          : times,
      [times, zone]
    );
    const formatTime = useMemo(() => {
      const realTimes = new Map(
        axisTimes.map((time, index) => [time.getTime(), times[index]])
      );
      const format =
        timeFormatter ??
        ((time: Date) => time.toLocaleString(undefined, { timeZone: zone }));
      return (axisTime: Date) =>
        format(realTimes.get(axisTime.getTime()) ?? axisTime);
    }, [axisTimes, times, timeFormatter, zone]);
    const colors = useMemo(
      () =>
        series.map((item, index) =>
          getChartColor(
            theme,
            item.color ??
              CHART_SERIES_COLORS[index % CHART_SERIES_COLORS.length]
          )
        ),
      [series, theme]
    );

    const xAxis = useMemo<XAxis<'time' | 'utc'>[]>(
      () => [
        {
          scaleType: zone ? 'utc' : 'time',
          data: axisTimes,
          tickMinStep: days ? DAY_MS : undefined,
          disableLine: true,
          disableTicks: true,
          valueFormatter: (time: Date, context: AxisValueFormatterContext) =>
            context.location === 'tick'
              ? formatTick(time, days, Boolean(zone))
              : formatTime(time),
        },
      ],
      [axisTimes, days, zone, formatTime]
    );

    const thresholdValue = threshold?.value;
    const range = useMemo(
      () => valueRange(values, thresholdValue),
      [values, thresholdValue]
    );
    const yAxis = useMemo<YAxis<'linear'>[]>(
      () => [
        {
          ...range,
          width: 'auto',
          disableLine: true,
          disableTicks: true,
          valueFormatter,
        },
      ],
      [range, valueFormatter]
    );

    const chartSeries = useMemo(
      () =>
        series.map((item, index) => ({
          label: item.label,
          data: values[index],
          color: colors[index],
          area: item.area,
          showMark:
            values[index].filter((value) => value !== null).length === 1,
          connectNulls: true,
          valueFormatter: (value: number | null) =>
            value === null ? '' : valueFormatter(value),
        })),
      [series, values, colors, valueFormatter]
    );

    const legend: LegendItem[] = [
      ...series.map(({ label }, index) => ({ label, color: colors[index] })),
      ...(threshold
        ? [{ label: threshold.label, color: thresholdColor, dashed: true }]
        : []),
    ];
    const showLegend = legend.length > 1;

    const renderBody = () => {
      if (loading) {
        return <Skeleton variant="rounded" height={height} />;
      }
      if (times.length === 0) {
        return (
          <Box
            height={height}
            display="flex"
            alignItems="center"
            justifyContent="center"
          >
            <Typography variant="caption">{emptyText}</Typography>
          </Box>
        );
      }
      return (
        <LineChart
          series={chartSeries}
          xAxis={xAxis}
          yAxis={yAxis}
          height={height}
          width={width}
          margin={TIME_SERIES_CHART_MARGIN}
          grid={{ horizontal: true }}
          hideLegend
          sx={TIME_SERIES_CHART_AREA_SX}
        >
          {threshold && (
            <ChartsReferenceLine
              y={threshold.value}
              lineStyle={{ stroke: thresholdColor, strokeDasharray: '4 4' }}
            />
          )}
        </LineChart>
      );
    };

    return (
      <Box
        ref={ref}
        role="group"
        aria-label={ariaLabel}
        aria-labelledby={!ariaLabel && title ? titleId : undefined}
        aria-busy={loading}
        width={width}
        minWidth={0}
        display="flex"
        flexDirection="column"
        gap={1}
        {...rest}
        sx={[CHART_FOCUS_RING, ...(Array.isArray(sx) ? sx : [sx])]}
      >
        {(title || showLegend) && (
          <Box
            display="flex"
            flexWrap="wrap"
            alignItems="baseline"
            justifyContent="space-between"
            columnGap={2}
            rowGap={0.5}
          >
            {title && (
              <Typography id={titleId} variant="subtitle2" component="p">
                {title}
              </Typography>
            )}
            {showLegend && <TimeSeriesChartLegend items={legend} />}
          </Box>
        )}
        {renderBody()}
      </Box>
    );
  }
);

TimeSeriesChart.displayName = 'TimeSeriesChart';

export default TimeSeriesChart;

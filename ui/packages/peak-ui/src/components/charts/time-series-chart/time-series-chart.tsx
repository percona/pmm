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
import {
  CHART_FOCUS_RING,
  CHARTS_EMPTY_TEXT,
  CHARTS_TOOLTIP_TIME,
} from '../charts.constants';
import { defaultValueFormatter, resolveTimeZone } from '../charts.utils';
import TimeSeriesChartLegend, {
  type LegendItem,
} from './time-series-chart-legend';
import {
  TIME_SERIES_CHART_AREA_SX,
  TIME_SERIES_CHART_DATE_TICK,
  TIME_SERIES_CHART_DEFAULT_HEIGHT,
  TIME_SERIES_CHART_MARGIN,
  TIME_SERIES_CHART_TIME_TICK,
} from './time-series-chart.constants';
import type { TimeSeriesChartProps } from './time-series-chart.types';
import {
  alignSeries,
  spansDays,
  valueAxisWidth,
  valueRange,
  zoneTicks,
} from './time-series-chart.utils';

const TimeSeriesChart = forwardRef<HTMLDivElement, TimeSeriesChartProps>(
  (
    {
      series,
      title,
      threshold,
      step,
      from,
      to,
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
    const { times, values, measured } = useMemo(
      () => alignSeries(series, step),
      [series, step]
    );
    const fromTime = from === undefined ? undefined : new Date(from).getTime();
    const toTime = to === undefined ? undefined : new Date(to).getTime();
    const timeRange = useMemo(
      () =>
        times.length === 0
          ? undefined
          : {
              start: new Date(fromTime ?? times[0].getTime()),
              end: new Date(toTime ?? times[times.length - 1].getTime()),
            },
      [times, fromTime, toTime]
    );
    const days = timeRange ? spansDays(timeRange.start, timeRange.end) : false;
    const zone = useMemo(() => resolveTimeZone(timeZone), [timeZone]);
    const ticks = useMemo(
      () =>
        timeRange ? zoneTicks(timeRange.start, timeRange.end, zone, days) : [],
      [timeRange, zone, days]
    );
    const formatTick = useMemo(
      () =>
        new Intl.DateTimeFormat(undefined, {
          ...(days ? TIME_SERIES_CHART_DATE_TICK : TIME_SERIES_CHART_TIME_TICK),
          timeZone: zone,
        }).format,
      [days, zone]
    );
    const formatTime = useMemo(
      () =>
        timeFormatter ??
        new Intl.DateTimeFormat(undefined, {
          ...CHARTS_TOOLTIP_TIME,
          timeZone: zone,
        }).format,
      [timeFormatter, zone]
    );
    const colors = useMemo(
      () =>
        series.map((item, index) =>
          getChartColor(
            theme,
            item.color ??
              (series.length === 1
                ? 'primary'
                : CHART_SERIES_COLORS[index % CHART_SERIES_COLORS.length])
          )
        ),
      [series, theme]
    );

    const xAxis = useMemo<XAxis<'time'>[]>(
      () => [
        {
          scaleType: 'time',
          data: times,
          min: fromTime === undefined ? undefined : timeRange?.start,
          max: toTime === undefined ? undefined : timeRange?.end,
          tickInterval: ticks,
          disableLine: true,
          disableTicks: true,
          valueFormatter: (time: Date, context: AxisValueFormatterContext) =>
            context.location === 'tick' ? formatTick(time) : formatTime(time),
        },
      ],
      [times, timeRange, fromTime, toTime, ticks, formatTick, formatTime]
    );

    const thresholdValue = threshold?.value;
    const valueAxis = useMemo(
      () => valueRange(values, thresholdValue),
      [values, thresholdValue]
    );
    const yAxis = useMemo<YAxis<'linear'>[]>(
      () => [
        {
          ...valueAxis,
          width: valueAxisWidth(
            valueAxis.tickInterval.map((value) => valueFormatter(value)),
            theme.typography.caption
          ),
          disableLine: true,
          disableTicks: true,
          valueFormatter,
        },
      ],
      [valueAxis, valueFormatter, theme]
    );

    const chartSeries = useMemo(
      () =>
        series.map((item, index) => ({
          label: item.label,
          data: values[index],
          color: colors[index],
          area: item.area,
          showMark: ({ index: point }: { index: number }) =>
            measured[index][point] &&
            (values[index][point - 1] ?? null) === null &&
            (values[index][point + 1] ?? null) === null,
          connectNulls: false,
          valueFormatter: (
            value: number | null,
            { dataIndex }: { dataIndex: number }
          ) =>
            value === null || !measured[index][dataIndex]
              ? null
              : valueFormatter(value),
        })),
      [series, values, measured, colors, valueFormatter]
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

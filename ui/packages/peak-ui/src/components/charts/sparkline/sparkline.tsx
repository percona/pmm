import { forwardRef, useCallback, useMemo } from 'react';
import Box from '@mui/material/Box';
import { alpha, useTheme } from '@mui/material/styles';
import { lineClasses } from '@mui/x-charts/LineChart';
import { SparkLineChart } from '@mui/x-charts/SparkLineChart';
import { getChartColor } from '../../../design/chart-colors';
import {
  CHART_FOCUS_RING,
  CHARTS_EMPTY_TEXT,
  CHARTS_TOOLTIP_TIME,
  SPARKLINE_DEFAULT_HEIGHT,
} from '../charts.constants';
import { defaultValueFormatter, resolveTimeZone } from '../charts.utils';
import {
  SPARKLINE_FLAT_SX,
  SPARKLINE_FLAT_Y_AXIS,
  SPARKLINE_HIDDEN,
  SPARKLINE_MARGIN,
  SPARKLINE_SLOTS,
} from './sparkline.constants';
import SparklineIsolatedPoints from './sparkline-isolated-points';
import type { SparklineProps } from './sparkline.types';
import { summarize } from './sparkline.utils';

const Sparkline = forwardRef<HTMLDivElement, SparklineProps>(
  (
    {
      data: rawData,
      variant = 'bar',
      height = SPARKLINE_DEFAULT_HEIGHT,
      width,
      color = 'primary',
      valueFormatter = defaultValueFormatter,
      timeFormatter,
      timeZone = 'local',
      ariaLabel,
      connectGaps = false,
      decorative = false,
      sx,
      ...rest
    },
    ref
  ) => {
    const theme = useTheme();
    const measured = useMemo(
      () => rawData.filter((point) => Number.isFinite(point.value)),
      [rawData]
    );
    const plotted = connectGaps ? measured : rawData;
    const markColor = getChartColor(theme, color);
    const a11y = decorative
      ? SPARKLINE_HIDDEN
      : { 'aria-label': ariaLabel ?? summarize(measured, valueFormatter) };

    // A single point has no time span for a line, so it is drawn as one bar.
    const bars = variant === 'bar' || plotted.length === 1;
    const values = useMemo(
      () =>
        plotted.map((point) =>
          Number.isFinite(point.value) ? point.value : null
        ),
      [plotted]
    );
    const times = useMemo(
      () => plotted.map((point) => new Date(point.timestamp)),
      [plotted]
    );
    const isolated = useMemo(
      () =>
        bars
          ? []
          : values.flatMap((value, index) =>
              value !== null &&
              (values[index - 1] ?? null) === null &&
              (values[index + 1] ?? null) === null
                ? [{ time: times[index], value }]
                : []
            ),
      [bars, values, times]
    );
    const formatTime = useMemo(
      () =>
        timeFormatter ??
        new Intl.DateTimeFormat(undefined, {
          ...CHARTS_TOOLTIP_TIME,
          timeZone: resolveTimeZone(timeZone),
        }).format,
      [timeFormatter, timeZone]
    );
    const xAxis = useMemo(
      () => ({
        scaleType: bars ? ('band' as const) : ('time' as const),
        data: times,
        valueFormatter: formatTime,
      }),
      [times, bars, formatTime]
    );
    const chartValueFormatter = useCallback(
      (value: number | null) =>
        value === null ? CHARTS_EMPTY_TEXT : valueFormatter(value),
      [valueFormatter]
    );

    if (measured.length === 0) {
      return (
        <Box
          ref={ref}
          height={height}
          width={width}
          {...(decorative ? a11y : { role: 'img', ...a11y })}
          {...rest}
          sx={sx}
        />
      );
    }

    const flat = measured.every((point) => point.value === 0);
    const baseline = (
      <Box
        data-flat
        position="absolute"
        left={0}
        right={0}
        bottom={0}
        borderBottom={`2px dotted ${markColor}`}
      />
    );

    if (flat && decorative) {
      return (
        <Box
          ref={ref}
          height={height}
          width={width}
          position="relative"
          {...a11y}
          {...rest}
          sx={sx}
        >
          {baseline}
        </Box>
      );
    }

    return (
      <Box
        ref={ref}
        width={width}
        minWidth={0}
        position="relative"
        {...(decorative ? a11y : { role: 'group', ...a11y })}
        {...rest}
        sx={[CHART_FOCUS_RING, ...(Array.isArray(sx) ? sx : [sx])]}
      >
        <SparkLineChart
          // It draws null as a gap, though its type lists only numbers.
          data={values as number[]}
          height={height}
          width={width}
          color={markColor}
          margin={SPARKLINE_MARGIN}
          showTooltip
          slots={SPARKLINE_SLOTS}
          showHighlight
          skipAnimation
          disableKeyboardNavigation={decorative}
          valueFormatter={chartValueFormatter}
          xAxis={xAxis}
          plotType={bars ? 'bar' : 'line'}
          area={!bars}
          curve="linear"
          yAxis={flat ? SPARKLINE_FLAT_Y_AXIS : undefined}
          sx={
            flat
              ? SPARKLINE_FLAT_SX
              : bars
                ? undefined
                : {
                    [`& .${lineClasses.area}`]: {
                      fill: alpha(markColor, 0.2),
                    },
                  }
          }
        >
          {!flat && isolated.length > 0 && (
            <SparklineIsolatedPoints points={isolated} color={markColor} />
          )}
        </SparkLineChart>
        {flat && baseline}
      </Box>
    );
  }
);

Sparkline.displayName = 'Sparkline';

export default Sparkline;

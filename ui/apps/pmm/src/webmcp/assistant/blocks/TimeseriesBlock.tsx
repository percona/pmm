import Typography from '@mui/material/Typography';
import { type ChartColor, TimeSeriesChart } from '@percona/peak-ui';
import { useTimezone } from 'hooks/utils/useTimezone';
import { type FC, useMemo } from 'react';
import { Messages } from './blocks.messages';
import type { BlockProps } from './blocks.types';
import { formatTime, formatValue, toChartPoints } from './blocks.utils';
import { seriesStats } from './seriesStats';
import { SeriesTable } from './SeriesTable';

// A line further above the series than this many times their highest value would flatten them.
const FAR_THRESHOLD = 4;
// Those of peak-ui: chart1, chart2 and so on.
const SERIES_COLORS = 7;

export const TimeseriesBlock: FC<BlockProps<'timeseries'>> = ({
  snapshot: { title, unit, from, to, data },
  expanded = false,
}) => {
  const timeZone = useTimezone();
  const series = useMemo(
    () =>
      data.series.map(({ name, points }, i) => ({
        name,
        stats: seriesStats(points),
        points: toChartPoints(points),
        // Set here, so that the chart and the table have the same.
        color: (data.series.length === 1
          ? 'primary'
          : `chart${(i % SERIES_COLORS) + 1}`) as ChartColor,
      })),
    [data.series]
  );
  const lines = useMemo(
    () =>
      series.map(({ name, points, color }) => ({
        label: name,
        data: points,
        color,
      })),
    [series]
  );
  const { threshold } = data;
  const isFar =
    threshold !== undefined &&
    series.every(({ stats }) => stats.max * FAR_THRESHOLD < threshold.value);

  const notes = [
    ...series.flatMap(({ name, stats: { change } }) =>
      change
        ? [
            Messages.changed(
              formatTime(
                new Date(change.at * 1000).toISOString(),
                timeZone,
                new Date()
              ),
              formatValue(change.before, unit),
              formatValue(change.after, unit),
              series.length > 1 ? name : undefined
            ),
          ]
        : []
    ),
    ...(threshold
      ? [
          (isFar ? Messages.farThreshold : Messages.threshold)(
            threshold.label,
            formatValue(threshold.value, unit)
          ),
        ]
      : []),
    ...(data.leftOut > 0
      ? [
          Messages.highestSeries(
            data.series.length,
            data.series.length + data.leftOut
          ),
        ]
      : []),
  ];

  return (
    <>
      <TimeSeriesChart
        series={lines}
        threshold={isFar ? undefined : threshold}
        step={data.step * 1000}
        from={Date.parse(from)}
        to={Date.parse(to)}
        height={expanded ? 360 : 180}
        valueFormatter={(value) => formatValue(value, unit)}
        timeZone={timeZone}
        ariaLabel={title}
        // The table below takes the place of the legend.
        sx={{ gap: 0, '& ul': { display: 'none' } }}
      />
      <SeriesTable series={series} unit={unit} />
      {notes.length > 0 && (
        <div>
          {notes.map((note, i) => (
            <Typography
              key={i}
              variant="caption"
              color="text.secondary"
              component="p"
              sx={{ overflowWrap: 'anywhere' }}
            >
              {note}
            </Typography>
          ))}
        </div>
      )}
    </>
  );
};

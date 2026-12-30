import Typography from '@mui/material/Typography';
import { TimeSeriesChart } from '@percona/peak-ui';
import { useTimezone } from 'hooks/utils/useTimezone';
import { type FC, useMemo } from 'react';
import { Messages } from './blocks.messages';
import type { BlockProps } from './blocks.types';
import { formatValue, toChartPoints } from './blocks.utils';

// A line further above the series than this many times their highest value would flatten them.
const FAR_THRESHOLD = 4;

export const TimeseriesBlock: FC<BlockProps<'timeseries'>> = ({
  snapshot: { title, unit, from, to, data },
  expanded = false,
}) => {
  const timeZone = useTimezone();
  const series = useMemo(
    () =>
      data.series.map(({ name, points }) => ({
        label: name,
        data: toChartPoints(points),
      })),
    [data.series]
  );
  const { threshold } = data;
  const isFar =
    threshold !== undefined &&
    data.series.every(({ points }) =>
      points.every(([, value]) => value * FAR_THRESHOLD < threshold.value)
    );

  return (
    <>
      <TimeSeriesChart
        series={series}
        threshold={isFar ? undefined : threshold}
        step={data.step * 1000}
        from={Date.parse(from)}
        to={Date.parse(to)}
        height={expanded ? 360 : 180}
        valueFormatter={(value) => formatValue(value, unit)}
        timeZone={timeZone}
        ariaLabel={title}
        sx={{
          // The legend goes below the chart.
          flexDirection: 'column-reverse',
          '& ul': { columnGap: 2, rowGap: 0.5 },
          '& li': { minWidth: 0, overflowWrap: 'anywhere' },
        }}
      />
      {isFar && (
        <Typography variant="caption" color="text.secondary" component="p">
          {Messages.farThreshold(
            threshold.label,
            formatValue(threshold.value, unit)
          )}
        </Typography>
      )}
      {data.leftOut > 0 && (
        <Typography variant="caption" color="text.secondary" component="p">
          {Messages.highestSeries(
            data.series.length,
            data.series.length + data.leftOut
          )}
        </Typography>
      )}
    </>
  );
};

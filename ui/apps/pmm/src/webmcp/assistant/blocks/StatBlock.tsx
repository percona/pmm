import { StatTile } from '@percona/peak-ui';
import { useTimezone } from 'hooks/utils/useTimezone';
import type { FC } from 'react';
import { Messages } from './blocks.messages';
import type { BlockProps } from './blocks.types';
import { formatValue, toChartPoints } from './blocks.utils';

export const StatBlock: FC<BlockProps<'stat'>> = ({
  snapshot: {
    unit,
    data: { value, points },
  },
}) => {
  const timeZone = useTimezone();
  const valueFormatter = (value: number) => formatValue(value, unit);

  return (
    <StatTile
      label={Messages.lastValue}
      value={valueFormatter(value)}
      sparkline={
        points.length > 1
          ? { data: toChartPoints(points), valueFormatter, timeZone }
          : undefined
      }
      sx={{ p: 0, border: 0, bgcolor: 'transparent' }}
    />
  );
};

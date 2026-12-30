import Typography from '@mui/material/Typography';
import { BarList } from '@percona/peak-ui';
import type { FC } from 'react';
import { Messages } from './blocks.messages';
import type { BlockProps } from './blocks.types';
import { formatValue } from './blocks.utils';

export const BarsBlock: FC<BlockProps<'bars'>> = ({
  snapshot: {
    unit,
    data: { bars, leftOut },
  },
}) => (
  <>
    <BarList
      items={bars}
      valueFormatter={(value) => formatValue(value, unit)}
      // The list shows these in place of a 0.
      emptyLabel={formatValue(0, unit)}
      emptyText={formatValue(0, unit)}
      gridTemplateColumns="fit-content(40%) 1fr"
      sx={{ '& dt': { overflowWrap: 'anywhere' } }}
    />
    {leftOut > 0 && (
      <Typography variant="caption" color="text.secondary" component="p">
        {Messages.highestBars(bars.length, bars.length + leftOut)}
      </Typography>
    )}
  </>
);

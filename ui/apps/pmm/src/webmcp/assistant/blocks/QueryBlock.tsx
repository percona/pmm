import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import type { FC } from 'react';
import { Messages } from './blocks.messages';
import type { BlockProps } from './blocks.types';
import { formatValue } from './blocks.utils';
import { QueryText } from './QueryText';

export const QueryBlock: FC<BlockProps<'query'>> = ({
  snapshot: {
    data: { fingerprint, latency, count, load, rowsExamined, rowsSent },
  },
  expanded = false,
}) => {
  const numbers = [
    [Messages.latency, formatValue(latency, 's')],
    [Messages.count, formatValue(count)],
    [Messages.load, formatValue(load)],
    ...(rowsExamined === undefined
      ? []
      : [[Messages.rowsExamined, formatValue(rowsExamined)]]),
    ...(rowsSent === undefined
      ? []
      : [[Messages.rowsSent, formatValue(rowsSent)]]),
  ];

  return (
    <>
      <QueryText maxLines={expanded ? undefined : 4}>{fingerprint}</QueryText>
      <Box
        component="dl"
        sx={{
          m: 0,
          display: 'flex',
          flexWrap: 'wrap',
          columnGap: 3,
          rowGap: 1,
        }}
      >
        {numbers.map(([label, value]) => (
          <div key={label}>
            <Typography component="dt" variant="caption" color="text.secondary">
              {label}
            </Typography>
            <Typography component="dd" variant="body2" sx={{ m: 0 }}>
              {value}
            </Typography>
          </div>
        ))}
      </Box>
    </>
  );
};

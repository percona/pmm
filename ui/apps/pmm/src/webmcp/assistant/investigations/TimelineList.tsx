import { tz } from '@date-fns/tz';
import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import { format } from 'date-fns';
import { useTimezone } from 'hooks/utils/useTimezone';
import type { FC } from 'react';
import type { TimelineEvent } from 'types/assistant.types';
import { formatFullTime } from '../blocks/blocks.utils';
import { Messages } from './investigations.messages';

// The events of an investigation, the oldest first. Their texts are plain text.
export const TimelineList: FC<{ events: TimelineEvent[] }> = ({ events }) => {
  const timezone = useTimezone();

  return (
    <Box
      component="ol"
      aria-label={Messages.fields.timeline}
      sx={{
        m: 0,
        p: 0,
        listStyle: 'none',
        display: 'flex',
        flexDirection: 'column',
        gap: 1,
      }}
    >
      {events.map(({ time, text }, i) => (
        <Box
          component="li"
          key={i}
          sx={{
            display: 'flex',
            flexWrap: 'wrap',
            columnGap: 2,
            overflowWrap: 'anywhere',
          }}
        >
          <Typography
            component="time"
            variant="body2"
            color="text.secondary"
            dateTime={time}
            title={formatFullTime(time, timezone)}
            sx={{ width: 130, fontVariantNumeric: 'tabular-nums' }}
          >
            {format(time, 'MMM d, yyyy, HH:mm', { in: tz(timezone) })}
          </Typography>
          <Typography
            component="span"
            variant="body2"
            // Goes under the time when there is no room next to it.
            sx={{ flex: '1 1 200px', minWidth: 0 }}
          >
            {text}
          </Typography>
        </Box>
      ))}
    </Box>
  );
};

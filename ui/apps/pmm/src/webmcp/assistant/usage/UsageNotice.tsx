import Typography from '@mui/material/Typography';
import { useAssistantSettings, useMyUsage } from 'hooks/api/useAssistant';
import { useTimezone } from 'hooks/utils/useTimezone';
import type { FC } from 'react';
import type { MyUsage } from 'types/assistant.types';
import { useAssistant } from '../assistantContext';
import { formatTime } from '../blocks/blocks.utils';
import { DAY_MS } from '../blocks/parseBlock';
import { Messages } from './usage.messages';
import { formatTokens } from './usage.utils';

// The start of the UTC day after the one of a time.
const nextUtcDay = (time: number) =>
  new Date((Math.floor(time / DAY_MS) + 1) * DAY_MS).toISOString();

const noticeText = (
  { tokensToday, dailyTokenLimit, enforced }: MyUsage,
  readAt: number,
  timezone: string
) => {
  if (dailyTokenLimit === 0 || tokensToday < dailyTokenLimit) {
    return undefined;
  }
  const limit = formatTokens(dailyTokenLimit);
  if (!enforced) {
    return Messages.overLimit(formatTokens(tokensToday), limit);
  }
  const restart = nextUtcDay(readAt);
  const [utcTime, localTime] = ['UTC', timezone].map((zone) =>
    formatTime(restart, zone, new Date(readAt))
  );
  return Messages.refused(limit, localTime === utcTime ? undefined : localTime);
};

// Tells a user who reached the daily token limit, before the next question.
export const UsageNotice: FC = () => {
  const { open } = useAssistant();
  const timezone = useTimezone();
  const { data: settings } = useAssistantSettings();
  const isLimited = !!settings?.dailyTokenLimit;
  const { data: usage, dataUpdatedAt } = useMyUsage({
    enabled: open && isLimited,
  });
  const text = isLimited && usage && noticeText(usage, dataUpdatedAt, timezone);

  return (
    <div role="status">
      {text && (
        <Typography
          variant="caption"
          color="text.secondary"
          component="p"
          sx={{ px: 2, pt: 1 }}
        >
          {text}
        </Typography>
      )}
    </div>
  );
};

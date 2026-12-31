import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import { useMessageContext } from '@mui/x-chat/headless';
import type { FC } from 'react';
import { answerData } from '../history/modelHistory';
import { Disclosure } from '../steps/Disclosure';
import { Messages } from './usage.messages';
import { formatCost, formatCount, formatTokens } from './usage.utils';

// The tokens and the cost of a finished answer, if the provider sent them.
export const AnswerTokens: FC = () => {
  const { message, streaming } = useMessageContext();
  const { usage, apiMessages } = message ? answerData(message) : {};
  if (streaming || !usage) {
    return null;
  }
  const { inputTokens, cachedTokens, outputTokens, cost } = usage;
  const tokens = inputTokens + outputTokens;
  if (tokens === 0) {
    return null;
  }

  const details = [
    cachedTokens > 0
      ? Messages.inputCached(
          formatCount(inputTokens),
          formatCount(cachedTokens)
        )
      : Messages.input(formatCount(inputTokens)),
    Messages.output(formatCount(outputTokens)),
    ...(apiMessages?.length ? [] : [Messages.unfinished]),
  ];
  return (
    <Box
      // The chat is a live region, and this is no part of the answer.
      aria-live="off"
      // The bubble spaces the text of an answer.
      sx={{ mt: 0.5, '&& p': { m: 0 } }}
    >
      <Disclosure
        label={[
          Messages.tokens(formatTokens(tokens)),
          ...(cost === undefined ? [] : [formatCost(cost)]),
        ].join(' · ')}
      >
        {details.map((detail) => (
          <Typography
            key={detail}
            variant="caption"
            color="text.secondary"
            component="p"
          >
            {detail}
          </Typography>
        ))}
      </Disclosure>
    </Box>
  );
};

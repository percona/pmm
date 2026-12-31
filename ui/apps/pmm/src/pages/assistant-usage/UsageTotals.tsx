import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import { StatTile } from '@percona/peak-ui';
import type { FC } from 'react';
import type { TokenUsage } from 'types/assistant.types';
import {
  formatCost,
  formatCount,
  formatTokens,
} from 'webmcp/assistant/usage/usage.utils';
import { Messages } from './AssistantUsagePage.messages';
import { tokensOf } from './AssistantUsagePage.utils';

const notesOf = ({
  inputTokens,
  cachedTokens,
  outputTokens,
  requestsWithoutCost,
}: TokenUsage) =>
  [
    Messages.input(formatCount(inputTokens), formatCount(cachedTokens)),
    Messages.output(formatCount(outputTokens)),
    ...(requestsWithoutCost > 0
      ? [
          Messages.costUnknown(
            requestsWithoutCost,
            formatCount(requestsWithoutCost)
          ),
        ]
      : []),
  ].join(' ');

// Left out while it loads.
export const UsageTotals: FC<{ total?: TokenUsage }> = ({ total }) => (
  <Box component="section" aria-label={Messages.totals}>
    <Box
      sx={{
        display: 'grid',
        gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, 150px), 1fr))',
        gap: 2,
      }}
    >
      <StatTile
        label={Messages.tokens}
        value={total && formatTokens(tokensOf(total))}
        loading={!total}
      />
      <StatTile
        label={Messages.requests}
        value={total && formatCount(total.requests)}
        loading={!total}
      />
      <StatTile
        label={Messages.cost}
        value={
          total?.cost === undefined ? Messages.unknown : formatCost(total.cost)
        }
        loading={!total}
      />
    </Box>
    {total && (
      <Typography
        variant="caption"
        color="text.secondary"
        component="p"
        sx={{ mt: 1 }}
      >
        {notesOf(total)}
      </Typography>
    )}
  </Box>
);

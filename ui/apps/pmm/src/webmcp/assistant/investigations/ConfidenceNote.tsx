import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip } from '@percona/peak-ui';
import type { FC } from 'react';
import type { Investigation } from 'types/assistant.types';
import { Messages } from './investigations.messages';

const COLORS = { low: 'warning', medium: 'info', high: 'success' } as const;

// How sure the author is of the root cause, and why. Nothing when that is not known.
export const ConfidenceNote: FC<
  Pick<Investigation, 'confidence' | 'confidenceReason'>
> = ({ confidence, confidenceReason }) =>
  confidence && (
    <Stack direction="row" flexWrap="wrap" alignItems="flex-start" gap={1}>
      <Chip
        size="small"
        label={Messages.confidence(confidence)}
        color={COLORS[confidence]}
      />
      {confidenceReason && (
        <Typography
          variant="body2"
          sx={{ flex: '1 1 200px', minWidth: 0, overflowWrap: 'anywhere' }}
        >
          {confidenceReason}
        </Typography>
      )}
    </Stack>
  );

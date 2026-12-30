import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import type { FC } from 'react';
import { Messages } from './history.messages';

const ROWS = 3;

export const ConversationsLoading: FC = () => (
  <Stack role="status" aria-label={Messages.loading} gap={1}>
    {Array.from({ length: ROWS }, (_, i) => (
      <Skeleton key={i} variant="rounded" height={44} />
    ))}
  </Stack>
);

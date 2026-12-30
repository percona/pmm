import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { HttpStatusCode } from 'axios';
import type { FC } from 'react';
import { statusOf } from './createChatSaver';
import { Messages } from './history.messages';

// Refusals that another try would not change.
const REFUSED: Partial<Record<number, string>> = {
  [HttpStatusCode.BadRequest]: Messages.notSavedTooLong,
  [HttpStatusCode.Forbidden]: Messages.notSavedNoUser,
};

interface SaveStatusProps {
  error?: Error;
  onRetry: () => void;
}

// Says when the last answers are not on PMM Server; the chat itself goes on.
export const SaveStatus: FC<SaveStatusProps> = ({ error, onRetry }) => {
  const refused = REFUSED[statusOf(error) ?? 0];

  return (
    <div role="status">
      {error && (
        <Stack
          direction="row"
          alignItems="center"
          gap={1}
          sx={{ px: 2, pb: 1 }}
        >
          <Typography variant="caption" color="text.secondary">
            {refused ?? Messages.notSaved}
          </Typography>
          {!refused && (
            <Button size="small" onClick={onRetry}>
              {Messages.retrySave}
            </Button>
          )}
        </Stack>
      )}
    </div>
  );
};

import Typography from '@mui/material/Typography';
import { HttpStatusCode } from 'axios';
import type { FC } from 'react';
import { LoadError } from '../LoadError';
import { statusOf } from './createChatSaver';
import { Messages } from './history.messages';

// Why the list of saved chats is not there.
export const ConversationsError: FC<{ error: Error; onRetry: () => void }> = ({
  error,
  onRetry,
}) =>
  statusOf(error) === HttpStatusCode.Forbidden ? (
    <Typography variant="body2" color="text.secondary">
      {Messages.noUser}
    </Typography>
  ) : (
    <LoadError message={Messages.failed} onRetry={onRetry} />
  );

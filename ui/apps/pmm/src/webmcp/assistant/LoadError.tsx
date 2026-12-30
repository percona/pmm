import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import type { FC } from 'react';
import { Messages } from './Assistant.messages';

export const LoadError: FC<{ message: string; onRetry: () => void }> = ({
  message,
  onRetry,
}) => (
  <Alert
    severity="error"
    action={
      <Button size="small" color="inherit" onClick={onRetry}>
        {Messages.retry}
      </Button>
    }
  >
    {message}
  </Alert>
);

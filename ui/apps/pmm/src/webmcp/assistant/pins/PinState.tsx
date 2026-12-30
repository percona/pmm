import Alert from '@mui/material/Alert';
import Skeleton from '@mui/material/Skeleton';
import Typography from '@mui/material/Typography';
import type { FC } from 'react';
import { NoDataError } from '../blocks/loadBlock';
import { Messages } from './pins.messages';

interface PinStateProps {
  title: string;
  error: Error | null;
  height: number;
}

// What a pin shows while it has no data.
export const PinState: FC<PinStateProps> = ({ title, error, height }) => {
  if (!error) {
    return (
      <Skeleton
        variant="rounded"
        height={height}
        role="status"
        aria-label={Messages.loadingPin(title)}
      />
    );
  }
  return error instanceof NoDataError ? (
    <Typography variant="body2" color="text.secondary">
      {Messages.noData}
    </Typography>
  ) : (
    <Alert severity="error" sx={{ overflowWrap: 'anywhere' }}>
      {Messages.pinFailed(error.message)}
    </Alert>
  );
};

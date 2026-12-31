import Alert from '@mui/material/Alert';
import CircularProgress from '@mui/material/CircularProgress';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { FC } from 'react';

interface DraftStatusProps {
  isDrafting: boolean;
  drafting: string;
  // Why there is no draft.
  failure?: string;
  ready: string;
}

export const DraftStatus: FC<DraftStatusProps> = ({
  isDrafting,
  drafting,
  failure,
  ready,
}) => {
  if (isDrafting) {
    return (
      <Stack direction="row" alignItems="center" gap={1} role="status">
        <CircularProgress size={16} aria-hidden />
        <Typography variant="body2">{drafting}</Typography>
      </Stack>
    );
  }
  return failure ? (
    <Alert severity="warning">{failure}</Alert>
  ) : (
    <Typography variant="body2" role="status">
      {ready}
    </Typography>
  );
};

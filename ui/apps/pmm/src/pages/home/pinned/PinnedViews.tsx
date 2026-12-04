import { FC } from 'react';
import Alert from '@mui/material/Alert';
import CircularProgress from '@mui/material/CircularProgress';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { usePins } from 'hooks/api/useHome';
import { TimeWindow } from 'types/home.types';
import { PinnedViewCard } from './PinnedViewCard';

interface PinnedViewsProps {
  window: TimeWindow;
  pageRange: string;
  refreshWindow: () => Date;
}

export const PinnedViews: FC<PinnedViewsProps> = ({
  window,
  pageRange,
  refreshWindow,
}) => {
  const { data, isLoading, error } = usePins();

  if (isLoading) {
    return <CircularProgress size={20} />;
  }

  if (error) {
    return <Alert severity="error">{error.message}</Alert>;
  }

  const pins = data?.views ?? [];
  if (pins.length === 0) {
    return (
      <Typography variant="body2" color="text.secondary">
        Answers you pin appear here.
      </Typography>
    );
  }

  return (
    <Stack spacing={2}>
      {pins.map((pin) => (
        <PinnedViewCard
          key={pin.id}
          pin={pin}
          window={window}
          pageRange={pageRange}
          refreshWindow={refreshWindow}
        />
      ))}
    </Stack>
  );
};

import { FC } from 'react';
import Alert from '@mui/material/Alert';
import CircularProgress from '@mui/material/CircularProgress';
import Box from '@mui/material/Box';
import Paper from '@mui/material/Paper';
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
      <Paper variant="dashed" sx={{ p: 2 }}>
        <Typography variant="body2" color="text.secondary">
          Answers you pin appear here.
        </Typography>
      </Paper>
    );
  }

  return (
    <div>
      <Typography
        variant="overline"
        color="text.secondary"
        sx={{ display: 'block', mb: 1 }}
      >
        {`Pinned · ${pins.length}`}
      </Typography>
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: { xs: '1fr', md: '1fr 1fr' },
          gap: 2,
        }}
      >
        {pins.map((pin) => (
          <PinnedViewCard
            key={pin.id}
            pin={pin}
            window={window}
            pageRange={pageRange}
            refreshWindow={refreshWindow}
          />
        ))}
      </Box>
    </div>
  );
};

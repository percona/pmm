import Alert from '@mui/material/Alert';
import Skeleton from '@mui/material/Skeleton';
import Typography from '@mui/material/Typography';
import { useQuery } from '@tanstack/react-query';
import { useSettings } from 'contexts/settings';
import type { FC, ReactNode } from 'react';
import type { Pin } from 'types/assistant.types';
import { BlockCard } from '../blocks/BlockCard';
import { NoDataError } from '../blocks/loadBlock';
import { loadPin } from './loadPin';
import { Messages } from './pins.messages';

export const PINNED_BLOCK_QUERY_KEY = ['assistant:pinned-block'] as const;

interface PinnedBlockProps {
  pin: Pin;
  actions: ReactNode;
}

// A pin with the data of now.
export const PinnedBlock: FC<PinnedBlockProps> = ({
  pin: { title, block },
  actions,
}) => {
  const { settings } = useSettings();
  const datasourceUid = settings?.frontend.datasources?.Metrics?.uid;
  const { data, error } = useQuery({
    queryKey: [...PINNED_BLOCK_QUERY_KEY, block],
    queryFn: ({ signal }) => loadPin(block, datasourceUid, signal),
  });

  const renderState = () => {
    if (!error) {
      return (
        <Skeleton
          variant="rounded"
          height={120}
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

  return (
    <BlockCard
      title={title}
      // Older data would pass for the data of now.
      snapshot={error ? undefined : data?.snapshot}
      note={data?.hasFixedPeriod ? Messages.fixedPeriod : undefined}
      actions={actions}
    >
      {renderState()}
    </BlockCard>
  );
};

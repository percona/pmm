import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useSettings } from 'contexts/settings';
import { loadPin, type PinPeriod } from './loadPin';

export const PINNED_BLOCK_QUERY_KEY = ['assistant:pinned-block'] as const;

// The data of a block in JSON. The last data stays until that of another period is there.
export const usePinnedData = (block: string, { range, end }: PinPeriod) => {
  const { settings } = useSettings();
  const datasourceUid = settings?.frontend.datasources?.Metrics?.uid;

  return useQuery({
    queryKey: [...PINNED_BLOCK_QUERY_KEY, block, range, end.getTime()],
    queryFn: ({ signal }) =>
      loadPin(block, { range, end, datasourceUid, signal }),
    placeholderData: keepPreviousData,
  });
};

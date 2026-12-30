import { queryOptions } from '@tanstack/react-query';
import { getMetricsDatasourceUid } from 'api/metrics';
import { useSettings } from 'contexts/settings';
import { loadPageBlock, pageBlockKey } from './loadPageBlock';
import type { PageBlock, PageRange } from './pageContent';

// Data that a tool or another look at the page read this recently is not read again.
const FRESH_MS = 60_000;

// The query for the data of a block of a page, over the range until now, or until a fixed time in RFC 3339.
export const usePageBlockQuery = (range: PageRange, until?: string) => {
  const { settings } = useSettings();
  const uid = settings?.frontend.datasources?.Metrics?.uid;

  return (item: PageBlock) =>
    queryOptions({
      queryKey: pageBlockKey(item, range, until),
      queryFn: ({ signal }) =>
        loadPageBlock(item, range, {
          signal,
          until,
          getDatasourceUid: async () => uid ?? getMetricsDatasourceUid(),
        }),
      staleTime: FRESH_MS,
    });
};

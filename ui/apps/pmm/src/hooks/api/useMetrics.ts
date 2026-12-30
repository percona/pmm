import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { getMetricsDatasourceUid, queryInstant } from 'api/metrics';
import { useSettings } from 'contexts/settings';

// The number that a MetricsQL expression returned at a time, as the signed-in user; null without data.
export const useMetricValue = (expr: string, at: Date) => {
  const { settings } = useSettings();
  const datasourceUid = settings?.frontend.datasources?.Metrics?.uid;

  return useQuery({
    queryKey: ['metrics:value', expr, at.getTime()],
    queryFn: async ({ signal }) => {
      const [sample] = await queryInstant(
        datasourceUid ?? (await getMetricsDatasourceUid()),
        expr,
        Math.floor(at.getTime() / 1000),
        signal
      );
      return sample?.value ?? null;
    },
    placeholderData: keepPreviousData,
  });
};

import {
  useQueries,
  useQuery,
  UseQueryOptions,
  UseQueryResult,
} from '@tanstack/react-query';
import { getMetricsDatasourceUid, queryInstant, queryRange } from 'api/metrics';
import { ApiError } from 'types/api.types';
import { Sample, Series, TimeWindow } from 'types/home.types';
import { stepFor } from 'pages/home/home.utils';

export interface MetricsQueryResult<T> {
  data: T | undefined;
  isLoading: boolean;
  error: Error | null;
}

export const useMetricsDatasourceUid = (
  options?: Partial<UseQueryOptions<string, ApiError>>
) =>
  useQuery({
    queryKey: ['metrics:datasourceUid'],
    queryFn: () => getMetricsDatasourceUid(),
    staleTime: Infinity,
    ...options,
  });

// A metrics query waits for the datasource UID, so it is loading while the UID is and fails when the UID lookup does.
const withUid = <T>(
  uid: UseQueryResult<string, ApiError>,
  query: UseQueryResult<T, Error>
): MetricsQueryResult<T> => ({
  data: query.data,
  isLoading: uid.isLoading || query.isLoading,
  error: uid.error ?? query.error,
});

export const useRangeQuery = (
  expr: string,
  w: TimeWindow
): MetricsQueryResult<Series[]> => {
  const uid = useMetricsDatasourceUid();
  const query = useQuery({
    queryKey: [
      'metrics:range',
      uid.data,
      expr,
      w.from.getTime(),
      w.to.getTime(),
    ],
    queryFn: () => queryRange(uid.data ?? '', expr, w, stepFor(w)),
    enabled: !!uid.data,
  });
  return withUid(uid, query);
};

export const useInstantQuery = (
  expr: string,
  at: Date,
  enabled = true
): MetricsQueryResult<Sample[]> => {
  const uid = useMetricsDatasourceUid();
  const query = useQuery({
    queryKey: ['metrics:instant', uid.data, expr, at.getTime()],
    queryFn: () => queryInstant(uid.data ?? '', expr, at),
    enabled: !!uid.data && enabled,
  });
  return withUid(uid, query);
};

export const useRangeQueries = (
  exprs: string[],
  w: TimeWindow
): MetricsQueryResult<Series[]>[] => {
  const uid = useMetricsDatasourceUid();
  const queries = useQueries({
    queries: exprs.map((expr) => ({
      queryKey: [
        'metrics:range',
        uid.data,
        expr,
        w.from.getTime(),
        w.to.getTime(),
      ],
      queryFn: () => queryRange(uid.data ?? '', expr, w, stepFor(w)),
      enabled: !!uid.data,
    })),
  });
  return queries.map((query) => withUid(uid, query));
};

import { useQueries, useQuery, UseQueryOptions } from '@tanstack/react-query';
import { getMetricsDatasourceUid, queryInstant, queryRange } from 'api/metrics';
import { ApiError } from 'types/api.types';
import { Sample, Series, TimeWindow } from 'types/home.types';
import { stepFor } from 'pages/home/home.utils';

export const useMetricsDatasourceUid = (
  options?: Partial<UseQueryOptions<string, ApiError>>
) =>
  useQuery({
    queryKey: ['metrics:datasourceUid'],
    queryFn: () => getMetricsDatasourceUid(),
    staleTime: Infinity,
    ...options,
  });

export const useRangeQuery = (
  expr: string,
  w: TimeWindow,
  options?: Partial<UseQueryOptions<Series[], ApiError>>
) => {
  const { data: uid } = useMetricsDatasourceUid();
  return useQuery({
    queryKey: ['metrics:range', uid, expr, w.from.getTime(), w.to.getTime()],
    queryFn: () => queryRange(uid ?? '', expr, w, stepFor(w)),
    enabled: !!uid,
    ...options,
  });
};

export const useInstantQuery = (
  expr: string,
  at: Date,
  options?: Partial<UseQueryOptions<Sample[], ApiError>>
) => {
  const { data: uid } = useMetricsDatasourceUid();
  return useQuery({
    queryKey: ['metrics:instant', uid, expr, at.getTime()],
    queryFn: () => queryInstant(uid ?? '', expr, at),
    enabled: !!uid,
    ...options,
  });
};

export const useRangeQueries = (exprs: string[], w: TimeWindow) => {
  const { data: uid } = useMetricsDatasourceUid();
  return useQueries({
    queries: exprs.map((expr) => ({
      queryKey: ['metrics:range', uid, expr, w.from.getTime(), w.to.getTime()],
      queryFn: () => queryRange(uid ?? '', expr, w, stepFor(w)),
      enabled: !!uid,
    })),
  });
};

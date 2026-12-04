import { useQuery, UseQueryOptions } from '@tanstack/react-query';
import { getQueryDetail, getTopQueries } from 'api/qan';
import { ApiError } from 'types/api.types';
import { QueryDetail, TimeWindow, TopQuery } from 'types/home.types';

export const useTopQueries = (
  serviceName: string,
  orderBy: string,
  limit: number,
  w: TimeWindow,
  options?: Partial<UseQueryOptions<TopQuery[], ApiError>>
) =>
  useQuery({
    queryKey: [
      'qan:topQueries',
      serviceName,
      orderBy,
      limit,
      w.from.getTime(),
      w.to.getTime(),
    ],
    queryFn: () => getTopQueries(serviceName, orderBy, limit, w),
    ...options,
  });

export const useQueryDetail = (
  serviceName: string,
  queryid: string,
  w: TimeWindow,
  options?: Partial<UseQueryOptions<QueryDetail, ApiError>>
) =>
  useQuery({
    queryKey: [
      'qan:queryDetail',
      serviceName,
      queryid,
      w.from.getTime(),
      w.to.getTime(),
    ],
    queryFn: () => getQueryDetail(serviceName, queryid, w),
    ...options,
  });

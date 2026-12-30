import type { QueryDetail, TopQueriesOrder, TopQuery } from 'types/qan.types';
import { api } from './api';

interface Stats {
  avg?: number | 'NaN';
  sum?: number;
  sumPerSec?: number;
}

interface GetReportResponse {
  totalRows?: number;
  rows?: {
    dimension: string;
    fingerprint?: string;
    metrics?: Record<string, { stats?: Stats }>;
  }[];
}

interface GetMetricsResponse {
  fingerprint?: string;
  metrics?: Record<string, Stats & { rate?: number }>;
}

export interface QanPeriod {
  // RFC 3339.
  from: string;
  to: string;
}

const ORDER_BY: Record<TopQueriesOrder, string> = {
  load: '-load',
  latency: '-query_time',
  count: '-num_queries',
};

const filters = (serviceName: string, { from, to }: QanPeriod) => ({
  periodStartFrom: from,
  periodStartTo: to,
  groupBy: 'queryid',
  labels: [{ key: 'service_name', value: [serviceName] }],
});

const average = (stats?: Stats) => Number(stats?.avg) || 0;

export const getTopQueries = async (
  serviceName: string,
  orderBy: TopQueriesOrder,
  limit: number,
  period: QanPeriod,
  signal: AbortSignal
): Promise<{ queries: TopQuery[]; total: number }> => {
  const { data } = await api.post<GetReportResponse>(
    '/qan/metrics:getReport',
    {
      ...filters(serviceName, period),
      columns: ['load', 'num_queries', 'query_time'],
      orderBy: ORDER_BY[orderBy],
      mainMetric: 'load',
      limit,
    },
    { signal, disableNotifications: true }
  );
  return {
    total: data.totalRows ?? 0,
    // The first row is the total of the report.
    queries: (data.rows ?? [])
      .slice(1)
      .map(({ dimension, fingerprint = '', metrics }) => ({
        queryid: dimension,
        fingerprint,
        load: metrics?.load?.stats?.sumPerSec ?? 0,
        count: metrics?.numQueries?.stats?.sum ?? 0,
        latency: average(metrics?.queryTime?.stats),
      })),
  };
};

// Resolves to null when QAN has nothing about the query, as when an Access Role hides its service.
export const getQueryDetail = async (
  serviceName: string,
  queryid: string,
  period: QanPeriod,
  signal: AbortSignal
): Promise<QueryDetail | null> => {
  const { data } = await api.post<GetMetricsResponse>(
    '/qan:getMetrics',
    { ...filters(serviceName, period), filterBy: queryid },
    { signal, disableNotifications: true }
  );
  const metrics = data.metrics;
  if (!data.fingerprint || !metrics?.numQueries?.sum) {
    return null;
  }
  return {
    fingerprint: data.fingerprint,
    load: metrics.queryTime?.rate ?? 0,
    count: metrics.numQueries.sum,
    latency: average(metrics.queryTime),
    rowsExamined: average(metrics.rowsExamined) || undefined,
    rowsSent: average(metrics.rowsSent) || undefined,
  };
};

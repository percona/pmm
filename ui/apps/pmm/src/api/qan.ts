import { QueryDetail, TimeWindow, TopQuery } from 'types/home.types';
import { api } from './api';

interface QanStat {
  stats?: { sumPerSec?: number; avg?: number; cnt?: number; rate?: number };
}

interface QanRow {
  dimension: string;
  database?: string;
  fingerprint?: string;
  load?: number;
  qps?: number;
  numQueries?: number;
  metrics?: Record<string, QanStat>;
}

interface GetReportResponse {
  rows?: QanRow[];
}

interface GetMetricsResponse {
  fingerprint?: string;
  metrics?: Record<string, { avg?: number; cnt?: number; sum?: number }>;
}

const ORDER_BY: Record<string, string> = {
  load: '-load',
  latency: '-query_time',
  count: '-num_queries',
};

const period = (w: TimeWindow) => ({
  periodStartFrom: w.from.toISOString(),
  periodStartTo: w.to.toISOString(),
});

export const getTopQueries = async (
  serviceName: string,
  orderBy: string,
  limit: number,
  w: TimeWindow
): Promise<TopQuery[]> => {
  const res = await api.post<GetReportResponse>(
    '/qan/metrics:getReport',
    {
      ...period(w),
      groupBy: 'queryid',
      labels: [{ key: 'service_name', value: [serviceName] }],
      columns: ['load', 'num_queries', 'query_time'],
      orderBy: ORDER_BY[orderBy] ?? ORDER_BY.load,
      mainMetric: 'load',
      // Row 0 is the total, so ask for one more.
      limit: limit + 1,
      offset: 0,
    },
    { disableNotifications: true }
  );
  return (res.data.rows ?? []).slice(1).map((row) => ({
    queryid: row.dimension,
    fingerprint: row.fingerprint ?? '',
    database: row.database ?? '',
    load: row.load ?? 0,
    qps: row.qps ?? 0,
    numQueries: row.numQueries ?? 0,
    avgLatency: row.metrics?.queryTime?.stats?.avg ?? 0,
  }));
};

export const getQueryDetail = async (
  serviceName: string,
  queryid: string,
  w: TimeWindow
): Promise<QueryDetail> => {
  const res = await api.post<GetMetricsResponse>(
    '/qan:getMetrics',
    {
      ...period(w),
      filterBy: queryid,
      groupBy: 'queryid',
      labels: [{ key: 'service_name', value: [serviceName] }],
    },
    { disableNotifications: true }
  );
  const queryTime = res.data.metrics?.queryTime;
  return {
    fingerprint: res.data.fingerprint ?? '',
    avgLatency: queryTime?.avg ?? 0,
    count: res.data.metrics?.numQueries?.cnt ?? queryTime?.cnt ?? 0,
    load: res.data.metrics?.load?.sum ?? 0,
  };
};

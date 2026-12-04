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

interface GetExampleResponse {
  queryExamples?: { example?: string; serviceId?: string }[];
}

interface GetPlanResponse {
  queryPlan?: string;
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
      // QAN answers with the total in row 0, then up to limit rows.
      limit,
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
  const body = {
    ...period(w),
    filterBy: queryid,
    groupBy: 'queryid',
    labels: [{ key: 'service_name', value: [serviceName] }],
  };
  const [metrics, example] = await Promise.all([
    api.post<GetMetricsResponse>('/qan:getMetrics', body, {
      disableNotifications: true,
    }),
    api
      .post<GetExampleResponse>('/qan/query:getExample', body, {
        disableNotifications: true,
      })
      .then((res) => res.data.queryExamples?.[0])
      .catch(() => undefined),
  ]);

  let plan: string | undefined;
  if (example?.serviceId) {
    plan = await api
      .get<GetPlanResponse>(`/qan/query/${encodeURIComponent(queryid)}/plan`, {
        params: { serviceId: example.serviceId },
        disableNotifications: true,
      })
      .then((res) => res.data.queryPlan || undefined)
      .catch(() => undefined);
  }

  const m = metrics.data.metrics;
  const queryTime = m?.queryTime;
  return {
    fingerprint: metrics.data.fingerprint ?? '',
    avgLatency: queryTime?.avg ?? 0,
    count: m?.numQueries?.cnt ?? queryTime?.cnt ?? 0,
    load: m?.load?.sum ?? 0,
    example: example?.example || undefined,
    rowsExamined: m?.rowsExamined?.avg,
    rowsSent: m?.rowsSent?.avg,
    plan,
  };
};

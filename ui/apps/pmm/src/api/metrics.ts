import type {
  MetricPoint,
  MetricSample,
  MetricSeries,
} from 'types/metrics.types';
import { grafanaApi } from './api';
import { getFrontendSettings } from './settings';

const DATASOURCE_NAME = 'Metrics';

interface PrometheusResponse<T> {
  data: { result: (T & { metric: Record<string, string> })[] };
}

// The frontend settings list the data sources to every role; reading one by name can need more than Viewer.
export const getMetricsDatasourceUid = async (): Promise<string> => {
  const settings = await getFrontendSettings();
  const uid = settings.datasources?.[DATASOURCE_NAME]?.uid;
  if (!uid) {
    throw new Error(`Grafana has no data source named ${DATASOURCE_NAME}.`);
  }
  return uid;
};

// Grafana's proxy runs queries with the user's session, where PMM adds the filters of the user's Access Roles.
const query = async <T>(
  uid: string,
  path: 'query' | 'query_range',
  params: Record<string, string | number>,
  signal: AbortSignal
) => {
  const res = await grafanaApi.get<PrometheusResponse<T>>(
    `datasources/proxy/uid/${uid}/api/v1/${path}`,
    { params, signal }
  );
  return res.data.data.result;
};

export interface MetricsRange {
  // Unix seconds.
  start: number;
  end: number;
  step: number;
}

export const queryRange = async (
  uid: string,
  expr: string,
  range: MetricsRange,
  signal: AbortSignal
): Promise<MetricSeries[]> => {
  const result = await query<{ values: [number, string][] }>(
    uid,
    'query_range',
    { query: expr, ...range },
    signal
  );
  return result
    .map(({ metric, values }) => ({
      labels: metric,
      points: values
        .map(([time, value]): MetricPoint => [time, Number(value)])
        // VictoriaMetrics rounds the range to the step, and NaN and infinity can't be drawn.
        .filter(
          ([time, value]) =>
            time >= range.start && time <= range.end && Number.isFinite(value)
        ),
    }))
    .filter(({ points }) => points.length > 0);
};

export const queryInstant = async (
  uid: string,
  expr: string,
  time: number,
  signal: AbortSignal
): Promise<MetricSample[]> => {
  const result = await query<{ value: [number, string] }>(
    uid,
    'query',
    { query: expr, time },
    signal
  );
  return result
    .map(({ metric, value }) => ({ labels: metric, value: Number(value[1]) }))
    .filter(({ value }) => Number.isFinite(value));
};

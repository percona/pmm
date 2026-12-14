/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import { OmApiError, fetchJson } from '../api';

/** The Prometheus-type data source PMM provisions over VictoriaMetrics. */
const METRICS_DATASOURCE = 'Metrics';

/** One labelled series at the evaluation time. */
export interface Series {
  labels: Record<string, string>;
  value: number;
}

/** One reading of a range, at epoch milliseconds. */
export interface TimePoint {
  timestamp: number;
  value: number;
}

/** One labelled series over a range, oldest point first. */
export interface RangeSeries {
  labels: Record<string, string>;
  points: TimePoint[];
}

interface FrameField {
  labels?: Record<string, string>;
}

interface Frame {
  schema?: { fields?: FrameField[] };
  data?: { values?: unknown[][] };
}

interface DsQueryResponse {
  results?: Record<string, { frames?: Frame[]; error?: string }>;
}

const grafana = <T>(path: string, init?: RequestInit) =>
  fetchJson<T>(`/graph/api${path}`, init);

/** The uid Grafana gave the metrics data source, which PMM does not fix. */
export async function fetchMetricsDatasourceUid(): Promise<string> {
  const settings = await grafana<{
    datasources?: Record<string, { uid?: string }>;
  }>('/frontend/settings');
  const uid = settings.datasources?.[METRICS_DATASOURCE]?.uid;
  if (!uid) {
    throw new OmApiError(404, `No "${METRICS_DATASOURCE}" data source`);
  }
  return uid;
}

/** Each frame's labels and its numeric points; frames without any are left out. */
function parseFrames(frames: Frame[] = []): RangeSeries[] {
  return frames.flatMap((frame) => {
    const [times = [], values = []] = frame.data?.values ?? [];
    const points = times.flatMap((timestamp, index) => {
      const value = values[index];
      return typeof timestamp === 'number' &&
        typeof value === 'number' &&
        !Number.isNaN(value)
        ? [{ timestamp, value }]
        : [];
    });
    return points.length
      ? [{ labels: frame.schema?.fields?.[1]?.labels ?? {}, points }]
      : [];
  });
}

/** Runs PromQL queries through Grafana's datasource query API. */
async function dsQuery<Key extends string>(
  datasourceUid: string,
  queries: Partial<Record<Key, string>>,
  from: string,
  shape: Record<string, unknown>
): Promise<Partial<Record<Key, RangeSeries[]>>> {
  const keys = (Object.keys(queries) as Key[]).filter((key) => queries[key]);
  const response = await grafana<DsQueryResponse>('/ds/query', {
    method: 'POST',
    body: JSON.stringify({
      from,
      to: 'now',
      queries: keys.map((refId) => ({
        refId,
        datasource: { uid: datasourceUid, type: 'prometheus' },
        expr: queries[refId],
        ...shape,
      })),
    }),
  });
  return Object.fromEntries(
    keys.map((refId) => [refId, parseFrames(response.results?.[refId]?.frames)])
  ) as Partial<Record<Key, RangeSeries[]>>;
}

/** Each query's series at the newest point Grafana returned. */
export async function queryInstant<Key extends string>(
  datasourceUid: string,
  queries: Partial<Record<Key, string>>
): Promise<Partial<Record<Key, Series[]>>> {
  const results = await dsQuery(datasourceUid, queries, 'now-5m', {
    instant: true,
    range: false,
  });
  return Object.fromEntries(
    Object.entries(results).map(([key, series]) => [
      key,
      (series as RangeSeries[]).map(({ labels, points }) => ({
        labels,
        value: points[points.length - 1].value,
      })),
    ])
  ) as Partial<Record<Key, Series[]>>;
}

/** Prometheus' limit per series; without it Grafana caps the points and widens the step. */
const MAX_DATA_POINTS = 11_000;

/** Each query's series from `from` (such as `now-7d`) until now, one point per step. */
export function queryRange<Key extends string>(
  datasourceUid: string,
  queries: Partial<Record<Key, string>>,
  { from, stepSeconds }: { from: string; stepSeconds: number }
): Promise<Partial<Record<Key, RangeSeries[]>>> {
  return dsQuery(datasourceUid, queries, from, {
    instant: false,
    range: true,
    interval: `${stepSeconds}s`,
    intervalMs: stepSeconds * 1000,
    maxDataPoints: MAX_DATA_POINTS,
  });
}

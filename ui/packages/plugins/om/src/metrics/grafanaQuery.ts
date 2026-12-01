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

/** One labelled series, newest point last. */
export interface Series {
  labels: Record<string, string>;
  /** The value at the evaluation time, or the newest point of a range. */
  value: number;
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

/** Each frame's labels and its newest numeric value. */
function parseFrames(frames: Frame[] = []): Series[] {
  return frames.flatMap((frame) => {
    const values = frame.data?.values?.[1];
    const value = values?.[values.length - 1];
    if (typeof value !== 'number' || Number.isNaN(value)) {
      return [];
    }
    return [{ labels: frame.schema?.fields?.[1]?.labels ?? {}, value }];
  });
}

/**
 * Instant PromQL queries through Grafana, which applies label-based access control
 * for any role; `/prometheus` itself is admin-only.
 */
export async function queryInstant<Key extends string>(
  datasourceUid: string,
  queries: Partial<Record<Key, string>>
): Promise<Partial<Record<Key, Series[]>>> {
  const keys = (Object.keys(queries) as Key[]).filter((key) => queries[key]);
  const response = await grafana<DsQueryResponse>('/ds/query', {
    method: 'POST',
    body: JSON.stringify({
      from: 'now-5m',
      to: 'now',
      queries: keys.map((refId) => ({
        refId,
        datasource: { uid: datasourceUid, type: 'prometheus' },
        expr: queries[refId],
        instant: true,
        range: false,
      })),
    }),
  });
  return Object.fromEntries(
    keys.map((refId) => [refId, parseFrames(response.results?.[refId]?.frames)])
  ) as Partial<Record<Key, Series[]>>;
}

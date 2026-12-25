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

import type { TopQuery } from './ClusterDetails.types';

export const QAN_REPORT_PATH = '/v1/qan/metrics:getReport';

const TOP_QUERY_WINDOW_MS = 60 * 60_000;

/** The row QAN puts first, summing every query in the period. */
const TOTAL_FINGERPRINT = 'TOTAL';

export interface QanReport {
  rows?: {
    fingerprint?: string;
    dimension?: string;
    metrics?: { load?: { stats?: { sum_per_sec?: number } } };
  }[];
}

/** QAN's report body for the query with the most load on these services over the last hour. */
export const topQueryRequest = (serviceNames: string[], now: number) => ({
  period_start_from: new Date(now - TOP_QUERY_WINDOW_MS).toISOString(),
  period_start_to: new Date(now).toISOString(),
  group_by: 'queryid',
  order_by: '-load',
  main_metric: 'load',
  columns: ['load'],
  labels: [{ key: 'service_name', value: serviceNames }],
  limit: 1,
});

const LABEL_MAX = 40;
const HOVER_MAX = 200;

const cut = (text: string, max: number) =>
  text.length > max ? `${text.slice(0, max - 1)}…` : text;

/** `collection.operation` for a MongoDB fingerprint such as `db.orders.updateOne(...)`. */
export const queryLabel = (fingerprint: string) => {
  const call = /^db\.([^(\s]+)\.([A-Za-z]+)\(/.exec(fingerprint);
  if (call) {
    return `${call[1]}.${call[2]}`;
  }
  if (fingerprint.startsWith('db.runCommand(')) {
    return 'runCommand';
  }
  return cut(fingerprint, LABEL_MAX);
};

const loadOf = (row?: NonNullable<QanReport['rows']>[number]) =>
  row?.metrics?.load?.stats?.sum_per_sec;

export const toTopQuery = (report: QanReport): TopQuery | null => {
  const rows = report.rows ?? [];
  const top = rows.find(
    (row) => row.dimension && row.fingerprint !== TOTAL_FINGERPRINT
  );
  if (!top?.fingerprint) {
    return null;
  }
  const total = loadOf(
    rows.find((row) => row.fingerprint === TOTAL_FINGERPRINT)
  );
  const load = loadOf(top);
  return {
    label: queryLabel(top.fingerprint),
    fingerprint: cut(top.fingerprint, HOVER_MAX),
    loadShare: total && load !== undefined ? load / total : undefined,
  };
};

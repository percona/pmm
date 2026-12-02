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

import { describe, expect, it } from 'vitest';
import { toClusterRows } from '../topology';
import type { OmGetBootstrapRunResponse } from '../types';
import { replicaSetCluster, service, topology } from '../../tests/fixtures';
import {
  type AdvisorInsight,
  type AlertmanagerAlert,
  clusterAlerts,
  clusterEvents,
  currentRecommendations,
} from './ClusterDetails.attention';

const rs = (overrides = {}) =>
  toClusterRows(
    topology([
      { env_name: 'production', clusters: [replicaSetCluster(overrides)] },
    ])
  )[0];

const alert = (
  labels: Record<string, string>,
  startsAt = '2026-11-30T10:00:00Z',
  annotations?: Record<string, string>
): AlertmanagerAlert => ({
  fingerprint: `${labels.alertname}-${startsAt}`,
  startsAt,
  labels,
  annotations,
});

const insight = (overrides: Partial<AdvisorInsight>): AdvisorInsight => ({
  id: 'i',
  check_name: 'mongodb_version',
  service_id: 'rpt-1-id',
  service_name: 'rpt-1',
  status: 'ADVISOR_CHECK_RESULT_STATUS_FAILED',
  summary: 'Upgrade MongoDB',
  description: 'A newer version is out.',
  severity: 'SEVERITY_WARNING',
  checked_at: '2026-11-30T10:00:00Z',
  ...overrides,
});

describe('clusterAlerts', () => {
  it('keeps alerts for the cluster’s services or its cluster label, worst first', () => {
    const alerts = clusterAlerts(rs(), [
      alert({ alertname: 'Lag', severity: 'warning', service_id: 'rpt-3-id' }),
      alert(
        { alertname: 'Oplog', severity: 'critical', cluster: 'reporting' },
        '2026-11-30T09:00:00Z',
        { summary: 'Oplog window below target' }
      ),
      alert({ alertname: 'Elsewhere', service_id: 'other-id' }),
      alert({
        alertname: 'Same name, other env',
        cluster: 'reporting',
        environment: 'staging',
      }),
    ]);

    expect(
      alerts.map((entry) => [entry.title, entry.severity, entry.entity])
    ).toEqual([
      ['Oplog window below target', 'critical', 'reporting'],
      ['Lag', 'warning', 'reporting'],
    ]);
  });
});

describe('currentRecommendations', () => {
  it('keeps each check’s newest result per service, and only failures', () => {
    const recommendations = currentRecommendations([
      insight({ id: 'old-fail', checked_at: '2026-11-29T10:00:00Z' }),
      insight({
        id: 'new-pass',
        status: 'ADVISOR_CHECK_RESULT_STATUS_OK',
        checked_at: '2026-11-30T10:00:00Z',
      }),
      insight({
        id: 'oplog',
        check_name: 'mongodb_oplog_size',
        summary: 'Resize the oplog',
        severity: 'SEVERITY_CRITICAL',
      }),
      insight({ id: 'other-member', service_id: 'rpt-2-id' }),
    ]);

    expect(recommendations.map((entry) => [entry.id, entry.severity])).toEqual([
      ['oplog', 'critical'],
      ['other-member', 'warning'],
    ]);
  });

  it('treats a result without a check time as older than any dated one', () => {
    const recommendations = currentRecommendations([
      insight({ id: 'undated-fail', checked_at: undefined }),
      insight({
        id: 'dated-pass',
        status: 'ADVISOR_CHECK_RESULT_STATUS_OK',
      }),
      insight({ id: 'dated-fail', service_id: 'rpt-2-id' }),
      insight({
        id: 'undated-pass',
        service_id: 'rpt-2-id',
        status: 'ADVISOR_CHECK_RESULT_STATUS_OK',
        checked_at: undefined,
      }),
    ]);

    expect(recommendations.map((entry) => entry.id)).toEqual(['dated-fail']);
  });
});

describe('clusterEvents', () => {
  const now = Date.parse('2026-11-30T12:00:00Z');
  const run = (
    overrides: Partial<OmGetBootstrapRunResponse>
  ): OmGetBootstrapRunResponse =>
    ({
      run_id: 'run',
      status: 'succeeded',
      replica_set_name: 'rs-reporting',
      mongodb_version: '8.0',
      started_at: '2026-11-29T08:00:00Z',
      finished_at: '2026-11-29T08:20:00Z',
      cluster: 'reporting',
      environment: 'production',
      ...overrides,
    }) as OmGetBootstrapRunResponse;

  it('lists this week’s alerts, installs, outages and backup, newest first', () => {
    const cluster = rs({
      services: [
        ...replicaSetCluster().services,
        service({
          service_name: 'rpt-4',
          host: 'rpt-4.eu',
          status: 'SERVICE_STATUS_DOWN',
          last_up_at: '2026-11-30T11:00:00Z',
        }),
      ],
    });

    const events = clusterEvents({
      cluster,
      alerts: clusterAlerts(cluster, [
        alert({ alertname: 'Lag', service_id: 'rpt-3-id' }),
      ]),
      installs: [
        run({}),
        run({ run_id: 'other', cluster: 'billing' }),
        run({ run_id: 'old', finished_at: '2026-11-01T00:00:00Z' }),
      ],
      lastBackupAt: '2026-11-30T06:00:00Z',
      now,
    });

    expect(events.map((event) => [event.category, event.entity])).toEqual([
      ['stateChange', 'rpt-4.eu'],
      ['alert', 'reporting'],
      ['backup', 'reporting'],
      ['operation', 'rs-reporting'],
    ]);
    expect(events[3].text).toBe('MongoDB 8.0 install succeeded');
  });
});

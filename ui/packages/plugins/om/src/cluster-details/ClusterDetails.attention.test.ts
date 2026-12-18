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
import type { OmFiringAlert } from '../types';
import {
  inventoryService,
  replicaSetCluster,
  topology,
} from '../../tests/fixtures';
import {
  type AdvisorInsight,
  checksNotRun,
  clusterAlerts,
  currentRecommendations,
  restartPendingFindings,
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
): OmFiringAlert => ({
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

describe('checksNotRun', () => {
  it('counts checks whose newest result could not run', () => {
    expect(
      checksNotRun([
        insight({
          id: 'old-error',
          status: 'ADVISOR_CHECK_RESULT_STATUS_ERROR',
          checked_at: '2026-11-29T10:00:00Z',
        }),
        insight({ id: 'new-ok', status: 'ADVISOR_CHECK_RESULT_STATUS_OK' }),
        insight({
          id: 'error',
          check_name: 'mongodb_xfs_ftype',
          status: 'ADVISOR_CHECK_RESULT_STATUS_ERROR',
        }),
        insight({
          id: 'not-run',
          check_name: 'mongodb_swap',
          status: 'ADVISOR_CHECK_RESULT_STATUS_NOT_RUN',
        }),
      ])
    ).toBe(2);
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

describe('restartPendingFindings', () => {
  it('names the member host and both versions', () => {
    expect(
      restartPendingFindings(rs(), [
        inventoryService({
          service_id: 'rpt-2-id',
          server_running: true,
          installed_version: '8.0.4-1',
          running_version: '8.0.3-1',
        }),
        inventoryService({
          server_running: true,
          installed_version: '8.0.4-1',
          running_version: '8.0.4-1',
        }),
      ])
    ).toEqual([
      {
        id: 'restart-pending-rpt-2-id',
        severity: 'critical',
        title: 'Restart pending after upgrade',
        detail: 'rpt-2.eu:27017 · 8.0.4-1 installed, 8.0.3-1 running',
      },
    ]);
  });
});

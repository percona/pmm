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

import { memberHost, pendingRestarts } from '../cluster-events';
import { clusterDisplayName } from '../fleet-clusters-tab/FleetClustersTab.utils';
import type { OmClusterRow, OmInventoryService } from '../types';
import { Messages } from './ClusterDetails.messages';
import type {
  AttentionSeverity,
  ClusterAlert,
  HostFinding,
  Recommendation,
} from './ClusterDetails.types';

/** What Grafana's Alertmanager API answers for one firing alert. */
export interface AlertmanagerAlert {
  fingerprint: string;
  startsAt: string;
  labels: Record<string, string>;
  annotations?: Record<string, string>;
}

/** `advisors.v1.AdvisorCheckResultStatus`, which the gateway serialises by name. */
export type AdvisorCheckResultStatus =
  | 'ADVISOR_CHECK_RESULT_STATUS_UNSPECIFIED'
  | 'ADVISOR_CHECK_RESULT_STATUS_OK'
  | 'ADVISOR_CHECK_RESULT_STATUS_FAILED'
  | 'ADVISOR_CHECK_RESULT_STATUS_ERROR'
  | 'ADVISOR_CHECK_RESULT_STATUS_PENDING'
  | 'ADVISOR_CHECK_RESULT_STATUS_NOT_RUN';

/** `management.v1.Severity`, which the gateway serialises by name. */
export type AdvisorSeverity =
  | 'SEVERITY_UNSPECIFIED'
  | 'SEVERITY_EMERGENCY'
  | 'SEVERITY_ALERT'
  | 'SEVERITY_CRITICAL'
  | 'SEVERITY_ERROR'
  | 'SEVERITY_WARNING'
  | 'SEVERITY_NOTICE'
  | 'SEVERITY_INFO'
  | 'SEVERITY_DEBUG';

/** One advisor check result, as `/v1/advisors/insights` lists it. */
export interface AdvisorInsight {
  id: string;
  check_name: string;
  service_id: string;
  service_name: string;
  status: AdvisorCheckResultStatus;
  summary: string;
  description: string;
  severity: AdvisorSeverity;
  checked_at?: string;
  read_more_url?: string;
}

const SEVERITY_RANK: Record<AttentionSeverity, number> = {
  critical: 0,
  warning: 1,
  info: 2,
};

/** Alert labels and advisor enums name their levels differently; both map to three. */
const toSeverity = (level: string | undefined): AttentionSeverity => {
  const name = (level ?? '').toLowerCase().replace('severity_', '');
  if (['emergency', 'alert', 'critical', 'error'].includes(name)) {
    return 'critical';
  }
  return name === 'warning' ? 'warning' : 'info';
};

const bySeverity = <T extends { severity: AttentionSeverity }>(a: T, b: T) =>
  SEVERITY_RANK[a.severity] - SEVERITY_RANK[b.severity];

/** Whether an alert's `cluster` label names this cluster, in its environment when the alert has one. */
const matchesClusterLabels = (
  cluster: OmClusterRow,
  labels: Record<string, string>
) => {
  if (!cluster.cluster_name || labels.cluster !== cluster.cluster_name) {
    return false;
  }
  return !labels.environment || labels.environment === (cluster.env_name ?? '');
};

/**
 * The alerts firing for this cluster: for one of its services, or for its cluster
 * label in its environment. Rules that aggregate by `cluster` carry no service.
 */
export const clusterAlerts = (
  cluster: OmClusterRow,
  alerts: AlertmanagerAlert[]
): ClusterAlert[] => {
  const serviceIds = new Set(
    cluster.services.map((service) => service.service_id).filter(Boolean)
  );
  return alerts
    .filter(({ labels }) =>
      labels.service_id
        ? serviceIds.has(labels.service_id)
        : matchesClusterLabels(cluster, labels)
    )
    .map(({ fingerprint, startsAt, labels, annotations }) => ({
      id: fingerprint,
      title: annotations?.summary || labels.alertname || fingerprint,
      severity: toSeverity(labels.severity),
      entity:
        labels.service_name ||
        labels.node_name ||
        labels.cluster ||
        clusterDisplayName(cluster),
      startsAt,
    }))
    .sort(
      (a, b) =>
        bySeverity(a, b) || Date.parse(b.startsAt) - Date.parse(a.startsAt)
    );
};

/** When an insight was checked; a missing or unparseable time counts as the oldest. */
const checkedAt = (insight: AdvisorInsight) => {
  const time = Date.parse(insight.checked_at ?? '');
  return Number.isNaN(time) ? -Infinity : time;
};

/** Each check's newest result per service, kept only where it failed. */
export const currentRecommendations = (
  insights: AdvisorInsight[]
): Recommendation[] => {
  const newest = new Map<string, AdvisorInsight>();
  for (const insight of insights) {
    const key = `${insight.service_id}\0${insight.check_name}`;
    const seen = newest.get(key);
    if (!seen || checkedAt(insight) > checkedAt(seen)) {
      newest.set(key, insight);
    }
  }
  return [...newest.values()]
    .filter(
      (insight) => insight.status === 'ADVISOR_CHECK_RESULT_STATUS_FAILED'
    )
    .map((insight) => ({
      id: insight.id,
      title: insight.summary,
      description: insight.description,
      severity: toSeverity(insight.severity),
      entity: insight.service_name,
      readMoreUrl: insight.read_more_url || undefined,
    }))
    .sort(bySeverity);
};

/** Running members whose installed MongoDB is not the one running, until they restart. */
export const restartPendingFindings = (
  cluster: OmClusterRow,
  members: OmInventoryService[]
): HostFinding[] =>
  pendingRestarts(members).map((member) => {
    const service = cluster.services.find(
      ({ service_id }) => service_id === member.service_id
    );
    return {
      id: `restart-pending-${member.service_id}`,
      severity: 'critical',
      title: Messages.attention.restartPending,
      detail: Messages.attention.restartPendingDetail(
        service ? memberHost(service) : member.service_id,
        member.installed_version ?? '',
        member.running_version ?? ''
      ),
    };
  });

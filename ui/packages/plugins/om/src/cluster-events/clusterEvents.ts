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

import { bootstrapRunDisplayStatus } from '../api';
import { BOOTSTRAP_RUN_LABEL } from '../constants';
import { clusterDisplayName } from '../fleet-clusters-tab/FleetClustersTab.utils';
import {
  describeServiceScanFailure,
  isFailing,
  periodSince,
  processReadAt,
  serverRunning,
} from '../inventory';
import { isRouter } from '../topology';
import type {
  OmClusterRow,
  OmGetBootstrapRunResponse,
  OmInventoryRun,
  OmInventoryService,
  OmTopologyRunStatus,
} from '../types';
import { Messages } from './clusterEvents.messages';
import type { ClusterEvent } from './clusterEvents.types';
import { memberHost } from './members';

const { sources } = Messages;

const installEvent = (run: OmGetBootstrapRunResponse): ClusterEvent => ({
  id: `install-${run.run_id}`,
  at: run.finished_at ?? run.started_at,
  category: 'operation',
  entity: run.replica_set_name,
  text: Messages.install(
    run.mongodb_version,
    BOOTSTRAP_RUN_LABEL[bootstrapRunDisplayStatus(run)]
  ),
  source: sources.operations,
});

/** Finished scans that reached their nodes; the others say nothing about one node. */
const SCANNED: OmTopologyRunStatus[] = [
  'RUN_STATUS_SUCCESS',
  'RUN_STATUS_PARTIAL',
  'RUN_STATUS_FAILED',
];

/**
 * One event per streak of scans that failed on a member's node, ended by a scan that
 * covered the node and passed it. The ongoing streak says why it is failing.
 */
const scanFailureEvents = (
  members: OmInventoryService[],
  sharedNodes: Set<string>,
  scans: OmInventoryRun[]
): ClusterEvent[] =>
  [...new Set(members.map((member) => member.node_id))].flatMap((nodeId) => {
    const streaks: { latest: OmInventoryRun; count: number }[] = [];
    let streak: { latest: OmInventoryRun; count: number } | undefined;
    let open: boolean | undefined;
    for (const scan of scans) {
      if (
        !SCANNED.includes(scan.status) ||
        (scan.scope.length > 0 && !scan.scope.includes(nodeId))
      ) {
        continue;
      }
      const failed = !!scan.failing_nodes?.some(
        (node) => node.node_id === nodeId
      );
      if (!failed && scan.status === 'RUN_STATUS_FAILED') {
        continue;
      }
      open ??= failed;
      if (!failed) {
        streak = undefined;
      } else if (streak) {
        streak.count++;
      } else {
        streak = { latest: scan, count: 1 };
        streaks.push(streak);
      }
    }
    const failing = members.find(
      (member) => member.node_id === nodeId && isFailing(member)
    );
    const reason =
      open && failing
        ? describeServiceScanFailure(failing.freshness)?.shortReason
        : undefined;
    // A run lists a node when any service on it failed, so on a shared node only a
    // member failing now ties a streak to this cluster.
    return streaks
      .filter(
        (_, i) => !sharedNodes.has(nodeId) || (i === 0 && open && !!failing)
      )
      .map(({ latest, count }, index) => ({
        id: `scan-${latest.run_id}-${nodeId}`,
        at: latest.end_time ?? latest.start_time,
        category: 'operation' as const,
        entity:
          latest.failing_nodes?.find((node) => node.node_id === nodeId)?.name ||
          nodeId,
        text: Messages.scanFailed(count, index === 0 ? reason : undefined),
        source: sources.inventory,
      }));
  });

/**
 * Each running member's last restart, from its uptime, skipping a start from before
 * PMM Extensions first saw the member.
 */
const restartEvents = (
  cluster: OmClusterRow,
  members: OmInventoryService[]
): ClusterEvent[] =>
  members.flatMap((member) => {
    const readAt = Date.parse(processReadAt(member) ?? '');
    const uptime = member.uptime_seconds;
    if (
      Number.isNaN(readAt) ||
      uptime == null ||
      serverRunning(member) !== true
    ) {
      return [];
    }
    const startedAt = readAt - uptime * 1000;
    if (Date.parse(member.freshness.first_seen_at ?? '') > startedAt) {
      return [];
    }
    const service = cluster.services.find(
      ({ service_id }) => service_id === member.service_id
    );
    return [
      {
        // Per minute: the derived start moves by seconds between scans.
        id: `restart-${member.service_id}-${Math.floor(startedAt / 60_000)}`,
        at: new Date(startedAt).toISOString(),
        category: 'stateChange' as const,
        entity: service ? memberHost(service) : member.service_id,
        text: Messages.restarted(
          service && isRouter(service) ? 'mongos' : 'mongod',
          member.running_version
        ),
        source: sources.inventory,
      },
    ];
  });

/**
 * What happened to this cluster in the last week, newest first: installs, failed scans
 * of its nodes, members that went down and restarts, plus the firing alerts and last
 * backup when the caller reads them.
 */
export const clusterEvents = ({
  cluster,
  members,
  sharedNodes,
  installs,
  scans,
  alerts = [],
  lastBackupAt,
  now = Date.now(),
}: {
  cluster: OmClusterRow;
  /** The cluster's members' inventory rows, from {@link memberInventory}. */
  members: OmInventoryService[];
  /** Its members' nodes that run other services too, from {@link sharedNodes}. */
  sharedNodes: Set<string>;
  installs: OmGetBootstrapRunResponse[];
  /** Newest first. */
  scans: OmInventoryRun[];
  alerts?: { id: string; startsAt: string; entity: string; title: string }[];
  lastBackupAt?: string | null;
  now?: number;
}): ClusterEvent[] => {
  const since = Date.parse(periodSince('week', new Date(now)) ?? '');
  const events: ClusterEvent[] = [
    ...alerts.map((alert) => ({
      id: `alert-${alert.id}`,
      at: alert.startsAt,
      category: 'alert' as const,
      entity: alert.entity,
      text: alert.title,
      source: sources.alerting,
    })),
    ...installs
      .filter(
        (run) =>
          !!cluster.cluster_name &&
          // Services installed without a cluster label are grouped under their replica set.
          (run.cluster || run.replica_set_name) === cluster.cluster_name &&
          (run.environment ?? '') === (cluster.env_name ?? '')
      )
      .map(installEvent),
    ...scanFailureEvents(members, sharedNodes, scans),
    ...cluster.services
      .filter(
        (service) =>
          service.status === 'SERVICE_STATUS_DOWN' && service.last_up_at
      )
      .map((service) => ({
        id: `down-${service.service_name}`,
        at: service.last_up_at ?? '',
        category: 'stateChange' as const,
        entity: memberHost(service),
        text: Messages.memberDown,
        source: sources.monitoring,
      })),
    ...restartEvents(cluster, members),
    ...(lastBackupAt
      ? [
          {
            id: `backup-${lastBackupAt}`,
            at: lastBackupAt,
            category: 'backup' as const,
            entity: clusterDisplayName(cluster),
            text: Messages.backupCompleted,
            source: sources.pbm,
          },
        ]
      : []),
  ];
  return events
    .filter((event) => Date.parse(event.at) >= since)
    .sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
};

/**
 * Whether two versions name one build: `8.0.4-1.el9` and `1:8.0.4-1.noble` match
 * `8.0.4-1`, and `7.0.14-1.el9` matches `7.0.14`.
 */
const sameVersion = (installed: string, running: string) => {
  const [a, b] = [installed, running].map((version) =>
    /^(?:\d+:)?(\d+\.\d+\.\d+)(?:-(\d+))?/.exec(version)
  );
  if (!a || !b) {
    return installed === running;
  }
  return a[1] === b[1] && (!a[2] || !b[2] || a[2] === b[2]);
};

/** Running members whose installed package differs from the server running. */
export const pendingRestarts = (members: OmInventoryService[]) =>
  members.filter(
    (member) =>
      !!member.installed_version &&
      !!member.running_version &&
      serverRunning(member) === true &&
      !sameVersion(member.installed_version, member.running_version)
  );

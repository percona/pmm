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

import type { AlertSeverity } from '../alertSeverity';
import type { TimePoint } from '../metrics/grafanaQuery';
import type { OmService } from '../types';

export type MemberRole = 'primary' | 'secondary' | 'arbiter' | 'router';

/** Which readings the Members table shows. */
export type MemberView = 'database' | 'infrastructure';

export interface MemberGroup {
  /** Sorts groups in display order and tells them apart. */
  key: string;
  label: string;
}

/** One member's live readings; a missing one was not collected. */
export interface MemberMetrics {
  opsPerSecond?: number;
  /** Assertions per operation. */
  errorRatio?: number;
  connections?: number;
  memoryRatio?: number;
  networkBytesPerSecond?: number;
  /** Of the filesystem holding the data directory. */
  diskUsedRatio?: number;
  diskFreeBytes?: number;
  /** How long the free space lasts at the last 6 hours' rate; absent when not shrinking. */
  diskDaysLeft?: number;
}

export interface ClusterMetrics {
  /** Keyed by service id. */
  members: Record<string, MemberMetrics>;
  region?: string;
  fcv?: number;
  writeLatencyMs?: number;
  writeLatencyBaselineMs?: number;
  /** No member wrote in the window, so there is no latency to average. */
  writesIdle: boolean;
  lastBackupAt: string | null;
  pitrEnabled?: boolean;
}

/** The last 7 days, hourly, oldest point first. */
export interface ClusterHistory {
  /** The smallest window across the members. */
  oplogWindowSeconds: TimePoint[];
  /** The largest lag any member reports. */
  replicationLagSeconds: TimePoint[];
}

/** The last hour's rates across the members; a missing one was not collected. */
export interface ClusterWorkload {
  /** Queries and getMores per second, keyed by service id. */
  readsByMember: Record<string, number>;
  /** No member read in the hour, so there is no latency to average. */
  readsIdle: boolean;
  /** Reads and writes. */
  operationsPerSecond?: number;
  readsPerSecond?: number;
  writesPerSecond?: number;
  examinedPerSecond?: number;
  returnedPerSecond?: number;
  transactionsPerSecond?: number;
  /** Aborted over started transactions. */
  abortedRatio?: number;
  /** The slowest member's average. */
  readLatencyMs?: number;
  readLatencyBaselineMs?: number;
  writeConflictsPerSecond?: number;
}

/** Whether the cluster's readings have arrived, or could not be read. */
export type MetricsStatus = 'pending' | 'unavailable' | 'ready';

export interface MemberRow extends OmService {
  /** Absent until the readings arrive, and when the member has no service id. */
  metrics?: MemberMetrics;
  metricsStatus: MetricsStatus;
}

/** How loud an alert or a failed advisor check is, worst first. */
export type AttentionSeverity = AlertSeverity;

export interface ClusterAlert {
  id: string;
  title: string;
  severity: AttentionSeverity;
  /** The service, node or cluster the alert fires for. */
  entity: string;
  startsAt: string;
}

export interface Recommendation {
  id: string;
  title: string;
  description: string;
  severity: AttentionSeverity;
  entity: string;
  readMoreUrl?: string;
}

/** Something wrong on a member's host that no alert or advisor reports. */
export interface HostFinding {
  id: string;
  severity: AttentionSeverity;
  title: string;
  detail: string;
}

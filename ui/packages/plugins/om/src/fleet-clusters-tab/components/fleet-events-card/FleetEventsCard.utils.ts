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

import {
  type ClusterEvent,
  type EventCategory,
  clusterEvents,
  inventoryById,
  memberInventory,
  pendingRestarts,
  sharedNodes,
} from '../../../cluster-events';
import { WINDOWED_RUN_LIMIT, isFailing, periodSince } from '../../../inventory';
import type {
  OmClusterRow,
  OmGetBootstrapRunResponse,
  OmInventoryRun,
  OmInventoryService,
} from '../../../types';
import { clusterDisplayName } from '../../FleetClustersTab.utils';
import { INSTALL_RUN_LIMIT } from './FleetEventsCard.constants';

export interface FleetEventsSummary {
  events: number;
  clusters: number;
  byCategory: Partial<Record<EventCategory, number>>;
  /** Members whose own inventory scans are failing now. */
  failingMembers: number;
  pendingRestart: number;
  latest?: ClusterEvent & { cluster: string };
  /** When the oldest scan read started, if the scan limit cut the week short. */
  scansCutShortAt?: string;
  /** When the oldest install run read started, if the run limit cut the week short. */
  installsCutShortAt?: string;
}

const installsCutShortAt = (
  installs: OmGetBootstrapRunResponse[],
  now: number
) => {
  const oldest = installs.at(-1);
  const since = Date.parse(periodSince('week', new Date(now)) ?? '');
  return installs.length >= INSTALL_RUN_LIMIT &&
    oldest &&
    Date.parse(oldest.started_at) >= since
    ? oldest.started_at
    : undefined;
};

/** The fleet's events over the window, and the members that need a look now. */
export const summarizeFleetEvents = (
  rows: OmClusterRow[],
  {
    scans,
    inventoryServices,
    installs,
    now,
  }: {
    /** Newest first. */
    scans: OmInventoryRun[];
    inventoryServices: OmInventoryService[];
    /** Newest first. */
    installs: OmGetBootstrapRunResponse[];
    now: number;
  }
): FleetEventsSummary => {
  const byId = inventoryById(inventoryServices);
  const summary: FleetEventsSummary = {
    events: 0,
    clusters: 0,
    byCategory: {},
    failingMembers: 0,
    pendingRestart: 0,
    scansCutShortAt:
      scans.length >= WINDOWED_RUN_LIMIT ? scans.at(-1)?.start_time : undefined,
    installsCutShortAt: installsCutShortAt(installs, now),
  };
  for (const row of rows) {
    const members = memberInventory(row, byId);
    const events = clusterEvents({
      cluster: row,
      members,
      sharedNodes: sharedNodes(members, inventoryServices),
      installs,
      scans,
      now,
    });
    summary.events += events.length;
    if (events.length > 0) {
      summary.clusters++;
    }
    for (const event of events) {
      summary.byCategory[event.category] =
        (summary.byCategory[event.category] ?? 0) + 1;
    }
    const [newest] = events;
    if (
      newest &&
      (!summary.latest || Date.parse(newest.at) > Date.parse(summary.latest.at))
    ) {
      summary.latest = { ...newest, cluster: clusterDisplayName(row) };
    }
    summary.failingMembers += members.filter(isFailing).length;
    summary.pendingRestart += pendingRestarts(members).length;
  }
  return summary;
};

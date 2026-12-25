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

import type { MemberRole } from './ClusterDetails.types';

export const CLUSTER_DASHBOARD = {
  replicaSet: '/graph/d/mongodb-replicaset-summary/mongodb-replset-summary',
  sharded: '/graph/d/mongodb-cluster-summary/mongodb-sharded-cluster-summary',
  router: '/graph/d/mongodb-router-summary/mongodb-router-summary',
};

export const SECONDS_PER_HOUR = 60 * 60;
export const SECONDS_PER_DAY = 24 * SECONDS_PER_HOUR;

export const QAN_PATH = '/graph/d/pmm-qan/pmm-query-analytics';

/** How far back the oplog window and lag history reaches. */
export const HISTORY_DAYS = 7;

/** One history point per this many seconds, each the worst reading within it. */
export const HISTORY_STEP_SECONDS = 15 * 60;

/** The Events section and its heading, which "All events" jumps to and focuses. */
export const EVENTS_SECTION_ID = 'om-events-table';
export const EVENTS_HEADING_ID = 'om-events-heading';

/** For the expensive reads that move slowly: 7-day averages, trends and history. */
export const SLOW_REFRESH_MS = 15 * 60_000;

export const ROLE_RANK: Record<MemberRole, number> = {
  primary: 0,
  secondary: 1,
  arbiter: 2,
  router: 3,
};

export const MEMBERS_TABLE_NAME = 'om-cluster-members';

export const MEMBERS_VIEW_PARAM = 'members.view';

/** A replica set pages its members; a sharded cluster pages whole groups, so none is split. */
export const MEMBERS_PAGE_SIZES = {
  members: [10, 25, 50],
  groups: [5, 10, 25],
};

export const MEMBERS_URL_STATE = {
  paramPrefix: 'members',
  sync: { filters: false, globalFilter: false },
  defaults: {
    pagination: { pageIndex: 0, pageSize: MEMBERS_PAGE_SIZES.members[0] },
  },
};

export const MEMBER_GROUPS_URL_STATE = {
  ...MEMBERS_URL_STATE,
  defaults: {
    pagination: { pageIndex: 0, pageSize: MEMBERS_PAGE_SIZES.groups[0] },
  },
};

export const SHARD_BALANCE_TABLE_NAME = 'om-shard-balance-table';

/** Five shards a page keeps the section about as tall as Workload beside it. */
export const SHARD_BALANCE_PAGE_SIZES = [5, 10, 25];

export const SHARD_BALANCE_URL_STATE = {
  paramPrefix: 'shards',
  sync: { filters: false, globalFilter: false },
  defaults: {
    pagination: { pageIndex: 0, pageSize: SHARD_BALANCE_PAGE_SIZES[0] },
  },
};

/** For the sharded readings that move by the minute, and the Workload chart's shortest refresh. */
export const SHARDED_REFRESH_MS = 60_000;

/** A shard is hot when it takes the largest share of a load, this many times its share of the data… */
export const HOT_SHARD_RATIO = 1.5;
/** …and at least this far above it, so that small shards don't trip the ratio alone. */
export const HOT_SHARD_MIN_EXCESS = 0.15;
/** Commands per second across the shards below which a load is too small to call a shard hot. */
export const HOT_SHARD_MIN_RATE = 10;

export const WRITE_LATENCY_THRESHOLD_MS = 30;

/** The Workload chart's periods, in seconds, each drawn in about 120 points. */
export const WORKLOAD_RANGES = {
  '1h': 60 * 60,
  '6h': 6 * 60 * 60,
  '24h': 24 * 60 * 60,
};

export type WorkloadRangeId = keyof typeof WORKLOAD_RANGES;

export const DEFAULT_WORKLOAD_RANGE: WorkloadRangeId = '6h';

export const WORKLOAD_POINTS = 120;

/** Rates need at least two scrapes in their window, whatever the step. */
export const MIN_RATE_WINDOW_SECONDS = 120;

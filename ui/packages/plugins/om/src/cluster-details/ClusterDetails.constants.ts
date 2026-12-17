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

export const MEMBERS_URL_STATE = {
  paramPrefix: 'members',
  sync: { pagination: false, filters: false, globalFilter: false },
};

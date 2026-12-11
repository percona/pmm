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

import type { ReactNode } from 'react';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import type { MRT_ColumnDef, MRT_SortingFn } from 'material-react-table';
import { Percent } from '../../../components/Metric';
import { Unavailable } from '../../../components/Unavailable';
import { formatCompactDuration } from '../../../format';
import type { OmClusterRow } from '../../../types';
import {
  LAG_ALERT_SECONDS,
  OPLOG_WARN_SECONDS,
} from '../../FleetClustersTab.constants';
import { Messages } from '../../FleetClustersTab.messages';
import type { GroupingColumn } from '../../FleetClustersTab.types';
import {
  GROUP_ORDER,
  GROUP_VALUE,
  compareVersionLists,
  describeRoles,
  environmentLabel,
  filterBy,
} from '../../FleetClustersTab.utils';
import { ClusterHealthCell } from '../cluster-health-cell';
import { ClusterMembersCell } from '../cluster-members-cell';
import { ClusterTypeCell } from '../cluster-type-cell';
import { ClusterVersionCell } from '../cluster-version-cell';
import { LastSeenCell } from '../last-seen-cell';
import { ThresholdValue } from '../threshold-value';
import { UpdateAvailableChip } from '../update-available-chip';

const { columns, columnTooltips, thresholds } = Messages;

/** A header with its definition on hover. */
const withTooltip = (label: string, tooltip: string) => () => (
  <Tooltip title={tooltip}>
    <span>{label}</span>
  </Tooltip>
);

/** Clusters in GROUP_ORDER; group rows tie unless grouped by this column. */
const inGroupOrder =
  (column: GroupingColumn): MRT_SortingFn<OmClusterRow> =>
  (rowA, rowB) =>
    rowA.getIsGrouped() && rowA.groupingColumnId !== column
      ? 0
      : GROUP_ORDER[column](rowA.original, rowB.original);

export const DEFAULT_COLUMN: Partial<MRT_ColumnDef<OmClusterRow>> = {
  enableGlobalFilter: false,
  // Group rows tie on every column but the grouping one, which sorts in GROUP_ORDER.
  // Not undefined: sortUndefined orders two undefined values instead of tying them.
  aggregationFn: () => 0,
  // The group header names the group; its row repeats it nowhere else.
  GroupedCell: () => null,
  // TanStack blanks a grouped column's cells on the cluster rows; draw them anyway.
  PlaceholderCell: ({ cell, column, row, table }) =>
    column.columnDef.Cell?.({
      cell,
      column,
      row,
      table,
      renderedCellValue: cell.renderValue() as ReactNode,
    }) ?? (cell.renderValue() as ReactNode),
};

export const CLUSTER_COLUMNS: MRT_ColumnDef<OmClusterRow>[] = [
  {
    accessorKey: 'cluster_name',
    header: columns.cluster,
    size: 160,
    // The only column the search reads.
    enableGlobalFilter: true,
    Cell: ({ row: { original } }) =>
      original.cluster_name ?? <Unavailable reason="not_applicable" />,
  },
  {
    accessorFn: GROUP_VALUE.type,
    id: 'type',
    header: columns.type,
    size: 120,
    filterFn: filterBy('type'),
    sortingFn: inGroupOrder('type'),
    Cell: ({ row: { original } }) => <ClusterTypeCell cluster={original} />,
  },
  {
    // The share up, ascending on the first click, so clusters in trouble lead.
    accessorFn: (row) =>
      row.total_services ? row.up_services / row.total_services : -1,
    sortDescFirst: false,
    id: 'members',
    header: columns.members,
    size: 115,
    Header: withTooltip(columns.members, columnTooltips.members),
    Cell: ({ row: { original } }) => <ClusterMembersCell cluster={original} />,
  },
  {
    accessorFn: GROUP_VALUE.env_name,
    id: 'env_name',
    header: columns.environment,
    size: 200,
    filterFn: filterBy('env_name'),
    sortingFn: inGroupOrder('env_name'),
    Cell: ({ row: { original } }) => environmentLabel(original),
  },
  {
    accessorKey: 'health',
    header: columns.health,
    size: 170,
    filterFn: filterBy('health'),
    // Worst first ascending
    sortingFn: inGroupOrder('health'),
    Cell: ({ row: { original } }) => <ClusterHealthCell cluster={original} />,
  },
  {
    accessorFn: GROUP_VALUE.versions,
    id: 'versions',
    header: columns.versions,
    size: 100,
    filterFn: filterBy('versions'),
    // As versions, not strings: 7.0.9-1 is older than 7.0.24-13.
    // A cluster with no version known goes after the rest.
    // A group row's original is its first cluster, so group rows tie instead.
    sortingFn: (rowA, rowB) => {
      if (rowA.getIsGrouped()) {
        return 0;
      }
      const { original: a } = rowA;
      const { original: b } = rowB;
      return (
        Number(!a.versions.length) - Number(!b.versions.length) ||
        compareVersionLists(a.versions, b.versions)
      );
    },
    Cell: ({ row: { original } }) => (
      <Stack direction="row" alignItems="center" gap={1}>
        <ClusterVersionCell cluster={original} />
        <UpdateAvailableChip available={false} />
      </Stack>
    ),
  },
  {
    accessorFn: (row) =>
      row.last_seen_at ? Date.parse(row.last_seen_at) : undefined,
    id: 'last_seen_at',
    header: columns.lastSeen,
    size: 115,
    sortUndefined: 'last',
    Header: withTooltip(columns.lastSeen, columnTooltips.lastSeen),
    Cell: ({ row: { original } }) => (
      <LastSeenCell lastSeenAt={original.last_seen_at} />
    ),
  },
  {
    accessorKey: 'max_replication_lag_seconds',
    header: columns.maxReplicationLag,
    size: 125,
    Header: withTooltip(
      columns.maxReplicationLag,
      columnTooltips.maxReplicationLag
    ),
    Cell: ({ row: { original } }) => {
      const seconds = original.max_replication_lag_seconds;
      return (
        <ThresholdValue
          seconds={seconds}
          crossed={seconds != null && seconds >= LAG_ALERT_SECONDS}
          level="error"
          reason={thresholds.lagAbove(formatCompactDuration(LAG_ALERT_SECONDS))}
        />
      );
    },
  },
  {
    accessorKey: 'min_oplog_window_seconds',
    header: columns.minOplogWindow,
    size: 140,
    Header: withTooltip(columns.minOplogWindow, columnTooltips.minOplogWindow),
    Cell: ({ row: { original } }) => {
      const seconds = original.min_oplog_window_seconds;
      return (
        <ThresholdValue
          seconds={seconds}
          crossed={seconds != null && seconds < OPLOG_WARN_SECONDS}
          level="warning"
          reason={thresholds.oplogBelow(
            formatCompactDuration(OPLOG_WARN_SECONDS)
          )}
        />
      );
    },
  },
  { accessorKey: 'total_services', header: columns.services, size: 100 },
  {
    accessorFn: (row) => describeRoles(row.by_process_role),
    id: 'roles',
    header: columns.process,
    size: 130,
  },
  {
    accessorFn: (row) => row.max_cpu_percent ?? undefined,
    id: 'max_cpu_percent',
    header: columns.maxCpu,
    size: 110,
    sortUndefined: 'last',
    Cell: ({ row: { original } }) =>
      original.max_cpu_percent == null ? (
        <Unavailable reason="metric_not_collected" />
      ) : (
        <Percent value={original.max_cpu_percent} />
      ),
  },
  {
    accessorFn: (row) => row.min_connections_free_percent ?? undefined,
    id: 'min_connections_free_percent',
    header: columns.minConnectionsFree,
    size: 140,
    sortUndefined: 'last',
    Header: withTooltip(
      columns.minConnectionsFree,
      columnTooltips.minConnectionsFree
    ),
    Cell: ({ row: { original } }) =>
      original.min_connections_free_percent == null ? (
        <Unavailable reason="metric_not_collected" />
      ) : (
        <Percent value={original.min_connections_free_percent} />
      ),
  },
];

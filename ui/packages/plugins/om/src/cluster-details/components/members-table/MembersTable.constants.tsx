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
import { Link as RouterLink } from 'react-router-dom';
import LinearProgress from '@mui/material/LinearProgress';
import Link from '@mui/material/Link';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import DnsOutlinedIcon from '@mui/icons-material/DnsOutlined';
import type { MRT_ColumnDef, MRT_VisibilityState } from 'material-react-table';
import { memberHost } from '../../../cluster-events';
import { StatusBadge } from '../../../components/HealthBadge';
import { withTooltip } from '../../../components/HeaderTooltip';
import { MemberState } from '../../../components/MemberState';
import { serviceDashboardPath } from '../../../components/ServiceLink';
import { Unavailable } from '../../../components/Unavailable';
import {
  OplogWindowValue,
  ReplicationLagValue,
} from '../../../fleet-clusters-tab/components/threshold-value';
import { UNMEASURED } from '../../../constants';
import {
  formatBytes,
  formatCompactNumber,
  formatPercent,
} from '../../../format';
import { serviceStatusRank } from '../../../topology';
import { Messages } from '../../ClusterDetails.messages';
import type {
  MemberMetrics,
  MemberRow,
  MemberView,
} from '../../ClusterDetails.types';
import {
  memberGroup,
  memberLag,
  memberRole,
  roleRank,
} from '../../ClusterDetails.utils';

const { columns, columnTooltips } = Messages.members;

const UsageMeter = ({ ratio }: { ratio: number }) => (
  <Stack direction="row" alignItems="center" gap={1}>
    <LinearProgress
      variant="determinate"
      value={Math.min(100, Math.max(0, ratio * 100))}
      sx={{ width: 48, height: 6, borderRadius: 1 }}
    />
    <span>{formatPercent(ratio * 100)}</span>
  </Stack>
);

/** A reading, a placeholder while it loads, or why there is none. */
const metricColumn = (
  id: keyof MemberMetrics,
  header: string,
  render: (value: number) => ReactNode,
  tooltip?: string
): MRT_ColumnDef<MemberRow> => ({
  accessorFn: (row) => row.metrics?.[id],
  id,
  header,
  size: 130,
  sortUndefined: 'last',
  ...(tooltip && { Header: withTooltip(header, tooltip) }),
  Cell: ({ row: { original } }) => {
    const value = original.metrics?.[id];
    if (value !== undefined) {
      return render(value);
    }
    switch (original.metricsStatus) {
      case 'pending':
        return <Skeleton width={40} />;
      case 'unavailable':
        return <Unavailable reason="metrics_unavailable" />;
      default:
        return <Unavailable reason="metric_not_collected" />;
    }
  },
});

/** Not collected yet: no exporter reports a member's replica set config. */
const configColumn = (
  id: string,
  header: string
): MRT_ColumnDef<MemberRow> => ({
  id,
  header,
  size: 90,
  enableSorting: false,
  Cell: () => <Unavailable reason="metric_not_collected" />,
});

export const MEMBER_COLUMNS: MRT_ColumnDef<MemberRow>[] = [
  {
    accessorFn: (service) => memberGroup(service).key,
    id: 'group',
    header: '',
  },
  {
    accessorFn: memberHost,
    id: 'host',
    header: columns.hostname,
    size: 220,
    Cell: ({ row: { original } }) => (
      <Stack
        direction="row"
        alignItems="center"
        gap={1}
        title={original.service_name}
        sx={{ minWidth: 0 }}
      >
        <DnsOutlinedIcon fontSize="small" sx={{ color: 'text.secondary' }} />
        <Link
          component={RouterLink}
          to={serviceDashboardPath(original.service_name)}
          underline="hover"
        >
          {memberHost(original)}
        </Link>
      </Stack>
    ),
  },
  {
    accessorFn: roleRank,
    id: 'role',
    header: columns.role,
    size: 120,
    Cell: ({ row: { original } }) => {
      const role = memberRole(original);
      return role ? Messages.roles[role] : <MemberState service={original} />;
    },
  },
  {
    accessorFn: (service) => serviceStatusRank(service.status),
    id: 'status',
    header: columns.health,
    size: 220,
    Cell: ({ row: { original } }) => (
      <StatusBadge status={original.status} lastUpAt={original.last_up_at} />
    ),
  },
  configColumn('priority', columns.priority),
  configColumn('votes', columns.votes),
  metricColumn('opsPerSecond', columns.ops, formatCompactNumber),
  metricColumn(
    'errorRatio',
    columns.errors,
    (ratio) => formatPercent(ratio * 100, 2),
    columnTooltips.errors
  ),
  metricColumn('connections', columns.connections, formatCompactNumber),
  {
    accessorFn: (service) => service.oplog_window_seconds ?? undefined,
    id: 'oplog_window_seconds',
    header: columns.oplogWindow,
    size: 140,
    sortUndefined: 'last',
    Cell: ({ row: { original } }) => (
      <OplogWindowValue seconds={original.oplog_window_seconds} />
    ),
  },
  {
    accessorFn: (service) => memberLag(service) ?? undefined,
    id: 'replication_lag_seconds',
    header: columns.replicationLag,
    size: 120,
    sortUndefined: 'last',
    Cell: ({ row: { original } }) => (
      <ReplicationLagValue seconds={memberLag(original)} />
    ),
  },
  {
    // The snapshot's reading, the same one the Fleet list shows.
    accessorFn: (service) =>
      service.cpu_usage_percent === UNMEASURED
        ? undefined
        : service.cpu_usage_percent,
    id: 'cpu',
    header: columns.cpu,
    size: 130,
    sortUndefined: 'last',
    Cell: ({ row: { original } }) =>
      original.cpu_usage_percent === UNMEASURED ? (
        <Unavailable reason="metric_not_collected" />
      ) : (
        <UsageMeter ratio={original.cpu_usage_percent / 100} />
      ),
  },
  metricColumn('memoryRatio', columns.memory, (ratio) => (
    <UsageMeter ratio={ratio} />
  )),
  metricColumn(
    'diskUsedRatio',
    columns.diskUsed,
    (ratio) => <UsageMeter ratio={ratio} />,
    columnTooltips.diskUsed
  ),
  metricColumn('diskFreeBytes', columns.diskFree, formatBytes),
  metricColumn(
    'networkBytesPerSecond',
    columns.network,
    (bytes) => `${formatBytes(bytes)}/s`,
    columnTooltips.network
  ),
];

const DATABASE_COLUMNS = [
  'priority',
  'votes',
  'opsPerSecond',
  'errorRatio',
  'connections',
  'oplog_window_seconds',
  'replication_lag_seconds',
];

const INFRASTRUCTURE_COLUMNS = [
  'cpu',
  'memoryRatio',
  'diskUsedRatio',
  'diskFreeBytes',
  'networkBytesPerSecond',
];

const hide = (ids: string[]) =>
  Object.fromEntries(ids.map((id) => [id, false]));

/** Built once, so the table's grouping and visibility memos hold across renders. */
export const COLUMN_VISIBILITY: Record<MemberView, MRT_VisibilityState> = {
  database: { group: false, ...hide(INFRASTRUCTURE_COLUMNS) },
  infrastructure: { group: false, ...hide(DATABASE_COLUMNS) },
};
export const GROUPED = ['group'];

/** Group rows hold no summed readings, so sorting leaves the groups in their data order. */
export const NO_AGGREGATION: Partial<MRT_ColumnDef<MemberRow>> = {
  aggregationFn: () => undefined,
};

export const UNGROUPED: string[] = [];

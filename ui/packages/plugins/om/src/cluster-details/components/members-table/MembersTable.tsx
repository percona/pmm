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

import { useMemo } from 'react';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import { alpha } from '@mui/material/styles';
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import { Table } from '@percona/peak-ui';
import { MRT_ExpandAllButton, MRT_ExpandButton } from 'material-react-table';
import type { OmClusterRow } from '../../../types';
import { useTableUrlState } from '../../../useTableUrlState';
import {
  MEMBER_GROUPS_URL_STATE,
  MEMBERS_PAGE_SIZES,
  MEMBERS_TABLE_NAME,
  MEMBERS_URL_STATE,
} from '../../ClusterDetails.constants';
import { Messages } from '../../ClusterDetails.messages';
import type {
  MemberMetrics,
  MemberRow,
  MemberView,
  MetricsStatus,
  ShardMetrics,
} from '../../ClusterDetails.types';
import {
  clampPage,
  compareMembers,
  memberDashboardPath,
  memberGroup,
  memberMetrics,
} from '../../ClusterDetails.utils';
import { MemberActions } from './MemberActions';
import { MemberGroupHeader } from './MemberGroupHeader';
import { MembersSummary } from './MembersSummary';
import {
  COLUMN_VISIBILITY,
  GROUPED,
  MEMBER_COLUMNS,
  NO_AGGREGATION,
  UNGROUPED,
} from './MembersTable.constants';
import { useMemberView } from './MembersTable.hooks';

export const MembersTable = ({
  cluster,
  metrics,
  metricsStatus,
  shards,
}: {
  cluster: OmClusterRow;
  /** Keyed by service id. */
  metrics?: Record<string, MemberMetrics>;
  metricsStatus: MetricsStatus;
  /** A sharded cluster's readings by replica set name. */
  shards?: Record<string, ShardMetrics>;
}) => {
  const grouped = cluster.type === 'CLUSTER_TYPE_SHARDED';
  const [view, setView] = useMemberView();
  // Groups appear in the order their first row arrives, so sort into group order first.
  const data = useMemo<MemberRow[]>(
    () =>
      [...cluster.services]
        .sort(
          grouped
            ? (a, b) =>
                memberGroup(a).key.localeCompare(memberGroup(b).key) ||
                compareMembers(a, b)
            : compareMembers
        )
        .map((service) => ({
          ...service,
          metrics: memberMetrics(service, metrics),
          metricsStatus,
          dashboardPath: memberDashboardPath(cluster, service),
        })),
    [cluster, grouped, metrics, metricsStatus]
  );
  const tableProps = useTableUrlState(
    grouped ? MEMBER_GROUPS_URL_STATE : MEMBERS_URL_STATE
  );
  const pageSizes = MEMBERS_PAGE_SIZES[grouped ? 'groups' : 'members'];
  const pageRows = grouped
    ? new Set(data.map((service) => memberGroup(service).key)).size
    : data.length;
  const paginated = pageRows > pageSizes[0];

  return (
    <Paper variant="outlined" sx={{ p: 2 }} data-testid="om-members-section">
      <Stack gap={2}>
        <Stack
          direction="row"
          justifyContent="space-between"
          alignItems="center"
          gap={2}
          flexWrap="wrap"
        >
          <MembersSummary cluster={cluster} />
          <ToggleButtonGroup
            exclusive
            size="small"
            value={view}
            onChange={(_event, next: MemberView | null) =>
              next && setView(next)
            }
            aria-label={Messages.members.views.label}
          >
            <ToggleButton value="infrastructure">
              {Messages.members.views.infrastructure}
            </ToggleButton>
            <ToggleButton value="database">
              {Messages.members.views.database}
            </ToggleButton>
          </ToggleButtonGroup>
        </Stack>
        <Table
          {...tableProps}
          tableName={MEMBERS_TABLE_NAME}
          columns={MEMBER_COLUMNS}
          data={data}
          noDataMessage={Messages.members.empty}
          getRowId={(row) => row.service_id ?? row.service_name}
          enablePagination={paginated}
          // Pages whole groups; MRT expands them only within pagination, so not when unpaged.
          paginateExpandedRows={!paginated}
          muiPaginationProps={{ rowsPerPageOptions: pageSizes }}
          localization={
            grouped
              ? { rowsPerPage: Messages.members.groupsPerPage }
              : undefined
          }
          enableTopToolbar={false}
          enableBottomToolbar={paginated}
          enableColumnActions={false}
          enableColumnFilters={false}
          enableGlobalFilter={false}
          enableHiding={false}
          enableGrouping={grouped}
          // Grouping would otherwise let a column be dragged in to regroup the table.
          enableColumnDragging={false}
          defaultColumn={NO_AGGREGATION}
          groupedColumnMode="remove"
          enableExpanding={grouped}
          enableRowActions
          positionActionsColumn="last"
          renderRowActions={({ row }) =>
            row.getIsGrouped() ? null : <MemberActions member={row.original} />
          }
          // On the cells: peak-ui gives every row an !important background.
          muiTableBodyRowProps={({ row }) =>
            row.getIsGrouped()
              ? { sx: { '& > td': { backgroundColor: 'action.hover' } } }
              : grouped && row.original.status === 'SERVICE_STATUS_DOWN'
                ? {
                    sx: {
                      '& > td': {
                        backgroundColor: (theme) =>
                          alpha(theme.palette.error.main, 0.08),
                      },
                    },
                  }
                : {}
          }
          displayColumnDefOptions={{
            'mrt-row-expand': {
              size: 40,
              Header: ({ table }) => <MRT_ExpandAllButton table={table} />,
              Cell: ({ row, table, staticRowIndex }) =>
                row.getIsGrouped() ? (
                  <Stack
                    direction="row"
                    alignItems="center"
                    gap={1}
                    sx={{ width: 'max-content' }}
                  >
                    <MRT_ExpandButton
                      row={row}
                      table={table}
                      staticRowIndex={staticRowIndex}
                    />
                    <MemberGroupHeader
                      cluster={cluster}
                      group={memberGroup(row.original)}
                      members={row.getLeafRows().map((leaf) => leaf.original)}
                      shards={shards}
                    />
                  </Stack>
                ) : null,
              muiTableBodyCellProps: ({ row }) =>
                row.getIsGrouped()
                  ? {
                      sx: {
                        overflow: 'visible',
                        whiteSpace: 'nowrap',
                        position: 'relative',
                        zIndex: 1,
                      },
                    }
                  : {},
            },
          }}
          state={{
            ...tableProps.state,
            pagination: clampPage(tableProps.state.pagination, pageRows),
            grouping: grouped ? GROUPED : UNGROUPED,
            columnVisibility: COLUMN_VISIBILITY[view],
          }}
          initialState={{ density: 'compact', expanded: true }}
        />
      </Stack>
    </Paper>
  );
};

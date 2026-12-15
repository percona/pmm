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
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import Typography from '@mui/material/Typography';
import { Table } from '@percona/peak-ui';
import { MRT_ExpandAllButton, MRT_ExpandButton } from 'material-react-table';
import type { OmClusterRow } from '../../../types';
import { useTableUrlState } from '../../../useTableUrlState';
import {
  MEMBERS_TABLE_NAME,
  MEMBERS_URL_STATE,
} from '../../ClusterDetails.constants';
import { Messages } from '../../ClusterDetails.messages';
import type {
  MemberMetrics,
  MemberRow,
  MemberView,
  MetricsStatus,
} from '../../ClusterDetails.types';
import {
  compareMembers,
  memberGroup,
  memberMetrics,
} from '../../ClusterDetails.utils';
import { MemberActions } from './MemberActions';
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
}: {
  cluster: OmClusterRow;
  /** Keyed by service id. */
  metrics?: Record<string, MemberMetrics>;
  metricsStatus: MetricsStatus;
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
        })),
    [cluster.services, grouped, metrics, metricsStatus]
  );
  const tableProps = useTableUrlState(MEMBERS_URL_STATE);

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
          enablePagination={false}
          enableTopToolbar={false}
          enableBottomToolbar={false}
          enableColumnActions={false}
          enableColumnFilters={false}
          enableGlobalFilter={false}
          enableHiding={false}
          enableGrouping={grouped}
          defaultColumn={NO_AGGREGATION}
          groupedColumnMode="remove"
          enableExpanding={grouped}
          enableRowActions
          positionActionsColumn="last"
          renderRowActions={({ row }) =>
            row.getIsGrouped() ? null : <MemberActions service={row.original} />
          }
          muiTableBodyRowProps={({ row }) =>
            row.getIsGrouped()
              ? { sx: { backgroundColor: 'action.hover' } }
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
                    data-testid="om-member-group"
                  >
                    <MRT_ExpandButton
                      row={row}
                      table={table}
                      staticRowIndex={staticRowIndex}
                    />
                    <Typography variant="subtitle2" component="h3">
                      {memberGroup(row.original).label}
                    </Typography>
                    <Typography variant="body2" color="text.secondary">
                      {Messages.members.groupCount(row.getLeafRows().length)}
                    </Typography>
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
            grouping: grouped ? GROUPED : UNGROUPED,
            columnVisibility: COLUMN_VISIBILITY[view],
          }}
          initialState={{ density: 'compact', expanded: true }}
        />
      </Stack>
    </Paper>
  );
};

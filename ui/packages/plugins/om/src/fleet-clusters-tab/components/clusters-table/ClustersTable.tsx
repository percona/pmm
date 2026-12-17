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

import { useMemo, type ReactNode } from 'react';
import Stack from '@mui/material/Stack';
import { Table } from '@percona/peak-ui';
import { MRT_ExpandAllButton } from 'material-react-table';
import {
  NO_GROUPING,
  useSessionGrouping,
} from '../../../components/GroupBySelect';
import type { OmClusterRow } from '../../../types';
import { useTableUrlState } from '../../../useTableUrlState';
import {
  CLUSTERS_TABLE_NAME,
  GROUPING_STORAGE_KEY,
  GROUP_BY_OPTIONS,
  URL_STATE,
} from '../../FleetClustersTab.constants';
import { Messages } from '../../FleetClustersTab.messages';
import type { ClusterGrouping } from '../../FleetClustersTab.types';
import {
  defaultGrouping,
  groupLabel,
  inGroupOrder,
} from '../../FleetClustersTab.utils';
import { useClusterColumnVisibility } from '../../useClusterColumnVisibility';
import { useGroupedExpansion } from '../../useGroupedExpansion';
import { ClusterFilterBar } from '../cluster-filter-bar';
import { FleetAlertsCard } from '../fleet-alerts-card';
import { FleetEventsCard } from '../fleet-events-card';
import { FleetHealthCard } from '../fleet-health-card';
import { GroupByBar } from '../group-by-bar';
import { GroupHeader } from '../group-header';
import { clusterColumns, DEFAULT_COLUMN } from './ClustersTable.constants';

export const ClustersTable = ({
  rows,
  updatedAt,
  rowActions,
  showManagedBadge = false,
}: {
  rows: OmClusterRow[];
  /** When the rows were fetched, as a timestamp. */
  updatedAt: number;
  /** A row's operations menu, or null when the cluster offers none. */
  rowActions?: (row: OmClusterRow) => ReactNode;
  /** Mark managed rows with a Managed badge; on only in the "All projects" view. */
  showManagedBadge?: boolean;
}) => {
  const columns = useMemo(
    () => clusterColumns(showManagedBadge),
    [showManagedBadge]
  );
  const [grouping, setGrouping] = useSessionGrouping<ClusterGrouping>(
    GROUPING_STORAGE_KEY,
    GROUP_BY_OPTIONS,
    defaultGrouping(rows)
  );
  const groupedBy = grouping === NO_GROUPING ? undefined : grouping;
  const data = useMemo(() => inGroupOrder(rows, grouping), [rows, grouping]);
  const tableProps = useTableUrlState(URL_STATE);
  // The whole fleet, not the matches: a folded group stays folded while a filter hides it.
  const { expanded, onExpandedChange } = useGroupedExpansion(rows, grouping);
  const { columnVisibility, onColumnVisibilityChange } =
    useClusterColumnVisibility();

  return (
    <Table
      {...tableProps}
      tableName={CLUSTERS_TABLE_NAME}
      columns={columns}
      data={data}
      enablePagination={false}
      // Only groups fold: a cluster's members are on its own page.
      enableExpanding={!!groupedBy}
      enableGrouping
      // The grouped column keeps its place and its cells, as in the design.
      groupedColumnMode={false}
      // Grouping is the select's job: no drag handles, no "grouped by" banner.
      enableColumnDragging={false}
      positionToolbarAlertBanner="none"
      enableColumnActions={false}
      enableColumnFilters={false}
      globalFilterFn="contains"
      // The counts beside each filter option.
      enableFacetedValues
      defaultColumn={DEFAULT_COLUMN}
      // TanStack only searches a column whose first row holds a string; a cluster can lack a name.
      getColumnCanGlobalFilter={() => true}
      enableHiding
      enableRowActions={Boolean(rowActions)}
      positionActionsColumn="last"
      renderRowActions={
        rowActions
          ? ({ row }) => (row.getIsGrouped() ? null : rowActions(row.original))
          : undefined
      }
      // The server-issued id: labels repeat or are missing, and expansion must survive refetches.
      getRowId={(row) => row.id}
      emptyFilterResultsMessage={Messages.noMatch}
      muiExpandButtonProps={({ row }) =>
        row.getIsGrouped() && groupedBy
          ? {
              'aria-expanded': row.getIsExpanded(),
              'aria-label': Messages.groupToggle(
                row.getIsExpanded(),
                groupLabel(row.original, groupedBy)
              ),
            }
          : {}
      }
      muiTableBodyRowProps={({ row }) =>
        row.getIsGrouped() ? { sx: { backgroundColor: 'action.hover' } } : {}
      }
      // Above the table rather than in its toolbar row, as the design has them.
      renderTopToolbar={({ table }) => (
        <Stack gap={2} sx={{ pb: 2 }}>
          <Stack direction="row" flexWrap="wrap" gap={2}>
            <FleetHealthCard table={table} rows={rows} />
            <FleetAlertsCard rows={rows} />
            <FleetEventsCard rows={rows} />
          </Stack>
          <ClusterFilterBar table={table} rows={rows} />
          <GroupByBar
            table={table}
            grouping={grouping}
            onGroupingChange={setGrouping}
            total={rows.length}
            updatedAt={updatedAt}
          />
        </Stack>
      )}
      displayColumnDefOptions={{
        'mrt-row-actions': { size: 60 },
        'mrt-row-expand': {
          size: 60,
          Header: ({ table }) => <MRT_ExpandAllButton table={table} />,
          Cell: ({ row, table, staticRowIndex }) =>
            row.getIsGrouped() && groupedBy ? (
              <GroupHeader
                row={row}
                table={table}
                staticRowIndex={staticRowIndex}
                grouping={groupedBy}
              />
            ) : null,
          // A group header runs across the empty cells beside it, so it paints above them.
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
        grouping: groupedBy ? [groupedBy] : [],
        expanded,
        columnVisibility,
      }}
      onExpandedChange={onExpandedChange}
      onColumnVisibilityChange={onColumnVisibilityChange}
      initialState={{ density: 'compact' }}
    />
  );
};

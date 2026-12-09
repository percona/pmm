import {
  type MRT_ColumnDef,
  type MRT_Row,
  type MRT_VisibilityState,
  type MaterialReactTableProps,
} from 'material-react-table';
import { EmptyState, Table, useNavigableRows } from '@percona/peak-ui';
import { useMemo, useState, type FC } from 'react';
import type { QueryData } from 'types/rta.types';
import { ServiceType } from 'types/services.types';
import {
  getOverviewTableColumns,
  TOGGLE_FILTER_COLUMN_IDS,
  TOGGLE_FILTERS,
} from './OverviewTable.constants';
import { RealtimeTableWrapper } from 'pages/rta/components/rta-table-wrapper';
import Box, { boxClasses } from '@mui/material/Box';
import { Messages } from './OverviewTable.messages';
import { filterCommaSeparated, filterElapsedTime } from './OverviewTable.utils';
import { useTableUrlState } from 'hooks/utils/useTableUrlState';

const OVERVIEW_TABLE_URL_STATE_OPTIONS = {
  paramPrefix: 'overview',
  defaults: {
    pagination: { pageIndex: 0, pageSize: 25 },
  },
};

// Hidden by default to keep the query text in view; held as state because
// peak-ui's stored columnVisibility cannot express hidden-by-default.
const DEFAULT_COLUMN_VISIBILITY: MRT_VisibilityState = {
  databaseName: false,
  username: false,
};

// Merged over the user's choice, so "Show all" cannot reveal the toolbar toggles' columns.
const TOGGLE_FILTER_COLUMNS_HIDDEN: MRT_VisibilityState = Object.fromEntries(
  TOGGLE_FILTER_COLUMN_IDS.map((id) => [id, false])
);

// MRT draws a pinned column's background only with pinning on, so it stays on
// but nothing is pinnable by hand. Hoisted: MRT memoizes the default column on it.
const DEFAULT_COLUMN: Partial<MRT_ColumnDef<QueryData>> = {
  enablePinning: false,
};

// Controlled rather than initialState so the Show/Hide menu's "Unpin all"
// cannot unpin Elapsed time.
const COLUMN_PINNING = { right: ['queryExecutionDurationMs'] };

interface Props {
  queries: QueryData[];
  // Technology of the services being watched; the selection cannot mix them.
  serviceType?: ServiceType;
  // Replaces the default empty-state text, e.g. with why a session failed.
  noDataMessage?: string;
  onQuerySelected: (query: QueryData) => void;
  onNavigableQueriesChange: (queries: QueryData[]) => void;
  actions?: MaterialReactTableProps<QueryData>['renderTopToolbarCustomActions'];
  onRowHover?: () => void;
}

const OverviewTable: FC<Props> = ({
  queries,
  serviceType,
  noDataMessage = Messages.noData,
  onQuerySelected,
  onNavigableQueriesChange,
  actions,
  onRowHover,
}) => {
  const { tableProps: navigableTableProps, refresh } =
    useNavigableRows<QueryData>({
      data: queries,
      onChange: onNavigableQueriesChange,
    });
  const { tableProps: urlStateTableProps } = useTableUrlState(
    OVERVIEW_TABLE_URL_STATE_OPTIONS
  );
  const [columnVisibility, setColumnVisibility] = useState<MRT_VisibilityState>(
    DEFAULT_COLUMN_VISIBILITY
  );
  const columns = useMemo(
    () => getOverviewTableColumns(serviceType),
    [serviceType]
  );
  const urlColumnFilters = urlStateTableProps.state.columnFilters;
  // The toolbar toggles are MySQL-only, and a toggle that reads off must not filter its hidden
  // column; their filters stay in the URL for when MySQL is back.
  const columnFilters = useMemo(
    () =>
      urlColumnFilters.filter((filter) => {
        const toggle = TOGGLE_FILTERS.find(({ id }) => id === filter.id);

        return (
          !toggle ||
          (serviceType === ServiceType.mysql && toggle.value === filter.value)
        );
      }),
    [serviceType, urlColumnFilters]
  );

  return (
    <RealtimeTableWrapper>
      <Table
        tableName="realtime-overview-table"
        columns={columns}
        data={queries}
        noDataMessage={noDataMessage}
        // The empty row is as wide as all the columns; keep the message, which can be a long
        // error, inside the visible part of the table so that it wraps instead of being cut off.
        emptyState={
          <Box
            data-testid="overview-table-empty-state"
            sx={{
              position: 'sticky',
              left: 0,
              width: '100cqw',
              whiteSpace: 'pre-line',
            }}
          >
            <EmptyState
              size="small"
              width="100%"
              title={noDataMessage}
              titleComponent="p"
            />
          </Box>
        }
        muiTopToolbarProps={{
          sx: {
            mb: 0.5,
            [`& > .${boxClasses.root}`]: {
              alignItems: 'flex-start',
              alignContent: 'flex-start',
              flexDirection: 'row-reverse',
            },
          },
        }}
        {...navigableTableProps}
        {...urlStateTableProps}
        // Both spreads carry a `state`; merged explicitly so neither is dropped.
        state={{
          ...navigableTableProps.state,
          ...urlStateTableProps.state,
          columnFilters,
          columnVisibility: {
            ...columnVisibility,
            ...TOGGLE_FILTER_COLUMNS_HIDDEN,
          },
          columnPinning: COLUMN_PINNING,
        }}
        onColumnVisibilityChange={setColumnVisibility}
        enableStickyHeader
        enableColumnPinning
        defaultColumn={DEFAULT_COLUMN}
        enableGlobalFilter={false}
        enableHiding
        enableRowHoverAction
        rowHoverAction={(row) => {
          refresh();
          onQuerySelected(row.original);
        }}
        renderTopToolbarCustomActions={actions}
        filterFns={{
          commaSeparatedFilterFn: (row, id, filterValue) =>
            filterCommaSeparated(row as MRT_Row<QueryData>, id, filterValue),
          // default 'betweenInclusive' filter fails on values like '1.50', discarding the row that has 1.5 seconds
          timeRangeFilterFn: (row, id, filterValue) =>
            filterElapsedTime(row as MRT_Row<QueryData>, id, filterValue),
        }}
        muiTableContainerProps={{
          sx: {
            flex: 1,
            // Lets the empty state size itself to the visible width with cqw.
            containerType: 'inline-size',
            // TODO: use theme.shape.borderRadiusMd (8px) once percona-ui
            // publishes the Shape tokens (percona-ui#37, not in 1.0.23)
            borderRadius: '8px',
            border: '1px solid',
            borderColor: 'divider',
          },
        }}
        muiTableBodyRowProps={({ row }) => ({
          onMouseEnter: onRowHover,
          'data-testid': `query-${row.original.queryId}-row`,
        })}
        muiTableBodyCellProps={{
          sx: { py: 1, px: 1 },
        }}
        muiTableHeadCellProps={{
          sx: { px: 1 },
        }}
      />
    </RealtimeTableWrapper>
  );
};

export default OverviewTable;

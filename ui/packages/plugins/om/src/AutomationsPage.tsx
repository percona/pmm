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
import { Link as RouterLink, useSearchParams } from 'react-router-dom';
import {
  Box,
  Button,
  Chip,
  CircularProgress,
  Stack,
  Tab,
  Tabs,
  Typography,
} from '@mui/material';
import { Table, type MRT_ColumnDef } from '@percona/percona-ui';
import { RunTime } from '@pmm-extensions/framework';
import {
  OM_ROUTE_NODES,
  OPERATION_STATUS_COLOR,
  OPERATION_STATUS_LABEL,
} from './constants';
import { useAuth } from '@pmm-extensions/api';
import { AdminAction } from './components/AdminAction';
import { OmHeader } from './components/OmHeader';
import { EmptyState } from './components/EmptyState';
import { RunProgress } from './components/RunProgress';
import { UninstallProgress } from './components/UninstallProgress';
import { AutomationsScansTab } from './AutomationsScansTab';
import { formatRunElapsed, runDurationSeconds } from './format';
import { useOmBootstrapRuns } from './inventoryHooks';
import {
  isOperationProgressing,
  useOmOperations,
  useUninstallReport,
} from './operationHooks';
import { tabPanelProps, tabProps } from './tabA11y';
import { useOmBase } from './useOmBase';
import { useNow } from './useNow';
import type { OmGetBootstrapRunResponse, OmOperation } from './types';
import { OmError } from './components/OmError';

/**
 * How many runs to ask for.
 *
 * Asked for explicitly because this page has no pagination: left unset, the
 * server's own default of 20 would silently cut the history off, and 100 is the
 * most it will serve (ListInventoryRunsRequest.limit is validated lte: 100, and
 * pmm-managed's maxInventoryRunLimit caps it again).
 */
const RUN_HISTORY_LIMIT = 100;

/**
 * One install: the operation that drives it, and the om_bootstrap run it created once it
 * reached running. An install is an operation that spends a checking phase before it has a
 * run, so the operation is what the row is keyed on and the run enriches it once it exists.
 */
interface InstallRow {
  operation: OmOperation;
  run?: OmGetBootstrapRunResponse;
}

/**
 * An install's duration, counting up until the operation settles. Anchored on the
 * operation's creation so it does not jump when the run starts, and sorted on a number
 * that stays null in flight - same reasoning as {@link UninstallDuration}.
 */
const InstallDuration = ({ operation }: { operation: OmOperation }) => {
  const now = useNow(
    isOperationProgressing(operation) && !operation.finished_at
  );
  const start = operation.started_at ?? operation.created_at;
  return <>{formatRunElapsed(start, operation.finished_at, now)}</>;
};

/** The step-by-step detail, or the operation's own state while it has no run yet. */
const InstallDetail = ({ row }: { row: InstallRow }) => {
  if (row.run) {
    return <RunProgress run={row.run} />;
  }
  const { operation } = row;
  if (isOperationProgressing(operation)) {
    return (
      <Stack direction="row" gap={1.5} alignItems="center" sx={{ p: 2 }}>
        <CircularProgress size={18} />
        <Typography variant="body2" color="text.secondary">
          Preparing the install. Per-node progress appears once it starts.
        </Typography>
      </Stack>
    );
  }
  return (
    <Box sx={{ p: 2 }}>
      <Typography variant="body2" color="text.secondary">
        {operation.error_code
          ? `This install did not start (${operation.error_code}).`
          : 'This install did not start.'}
      </Typography>
    </Box>
  );
};

const INSTALL_COLUMNS: MRT_ColumnDef<InstallRow>[] = [
  {
    accessorFn: (row) =>
      OPERATION_STATUS_LABEL[row.operation.status] ?? row.operation.status,
    id: 'status',
    header: 'Status',
    Cell: ({ row: { original } }) => (
      <Chip
        size="small"
        label={
          OPERATION_STATUS_LABEL[original.operation.status] ??
          original.operation.status
        }
        color={OPERATION_STATUS_COLOR[original.operation.status] ?? 'default'}
      />
    ),
  },
  {
    accessorFn: (row) => row.run?.replica_set_name ?? '—',
    id: 'replica_set',
    header: 'Replica set',
  },
  {
    accessorFn: (row) => row.run?.mongodb_version ?? '—',
    id: 'mongodb_version',
    header: 'MongoDB version',
  },
  {
    accessorFn: (row) => row.run?.environment || '—',
    id: 'environment',
    header: 'Environment',
  },
  {
    accessorFn: (row) => row.run?.cluster || '—',
    id: 'cluster',
    header: 'Cluster',
  },
  {
    accessorFn: (row) => row.run?.hosts.length ?? null,
    id: 'hosts',
    header: 'Nodes',
    Cell: ({ row: { original } }) => (
      <>{original.run ? original.run.hosts.length : '—'}</>
    ),
  },
  {
    accessorFn: (row) => row.operation.started_at ?? row.operation.created_at,
    id: 'started',
    header: 'Started',
    // Room for the widest en-US date and time ("12/28/2025, 10:57:01 PM"): the cell
    // does not wrap, and the table ellipsizes anything wider.
    size: 230,
    muiTableBodyCellProps: { sx: { whiteSpace: 'nowrap' } },
    Cell: ({ row: { original } }) => (
      <RunTime
        value={original.operation.started_at ?? original.operation.created_at}
      />
    ),
  },
  {
    // Sorts on elapsed seconds, not the formatted string -- see AutomationsScansTab's own
    // duration column for why.
    accessorFn: (row) =>
      isOperationProgressing(row.operation)
        ? null
        : runDurationSeconds(
            row.operation.started_at ?? row.operation.created_at,
            row.operation.finished_at
          ),
    id: 'duration',
    header: 'Duration',
    Cell: ({ row: { original } }) => (
      <InstallDuration operation={original.operation} />
    ),
  },
];

/**
 * Install history: every install this server has driven, newest first, each expandable in
 * place to the same step-by-step progress {@link BootstrapPage} would show live.
 *
 * Keyed on the install operation, not its om_bootstrap run: an install spends a checking
 * phase before it has a run, so reading the runs alone would leave a just-triggered install
 * invisible until its run appeared and the estate poll next fired. Listing the operations
 * shows it the moment it is triggered and joins the run in once it exists, under one stable
 * row. The run drives the fast poll while it is active; an operation still checking drives it
 * too, so its run appears within a tick of being created rather than after the idle minute.
 *
 * `?expand=<operation_id>` unfolds that install's row on landing -- BootstrapPage navigates
 * here with it set the moment the install is accepted, so triggering one goes straight to
 * watching it rather than to a page that still needs a click to find the install just started.
 */
const AutomationsInstallsTab = () => {
  const omBase = useOmBase();
  const { canMutate } = useAuth();
  const { data: operations, isLoading, error } = useOmOperations();
  const installOps = useMemo(
    () => (operations ?? []).filter((op) => op.kind === 'install'),
    [operations]
  );
  const fastPoll = useMemo(
    () => installOps.some((op) => isOperationProgressing(op)),
    [installOps]
  );
  const { data: runs } = useOmBootstrapRuns(RUN_HISTORY_LIMIT, fastPoll);
  const rows = useMemo<InstallRow[]>(() => {
    const runById = new Map((runs ?? []).map((run) => [run.run_id, run]));
    return installOps.map((operation) => ({
      operation,
      run: operation.bootstrap_run_id
        ? runById.get(operation.bootstrap_run_id)
        : undefined,
    }));
  }, [installOps, runs]);
  const [params] = useSearchParams();
  const expandId = params.get('expand');

  if (isLoading && !operations) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
        <CircularProgress />
      </Box>
    );
  }

  // Returns rather than rendering above the table: a failed load has no rows to
  // show, and an empty table under the error reads as "there are no installs", which
  // is a different thing from "we could not find out". Same shape as NodesPage's
  // own isError branch.
  if (error) {
    return (
      <OmError
        placement="load"
        title="Could not load installs"
        messages={(error as Error).message}
      />
    );
  }

  return (
    <Stack gap={2}>
      {rows.length === 0 ? (
        <EmptyState
          title="No installs yet"
          action={{ label: 'Go to Nodes', to: `${omBase}/${OM_ROUTE_NODES}` }}
        >
          Every MongoDB install Operations runs is recorded here, so you can
          watch one happen and come back to what it did.
          {canMutate && ' Start one from a node.'}
        </EmptyState>
      ) : (
        <Table
          tableName="om-automations-runs"
          columns={INSTALL_COLUMNS}
          data={rows}
          getRowId={(row) => row.operation.id}
          enableGlobalFilter={false}
          enableColumnFilters={false}
          enableHiding={false}
          enablePagination={false}
          enableStickyHeader
          enableExpanding
          initialState={
            expandId ? { expanded: { [expandId]: true } } : undefined
          }
          renderDetailPanel={({ row }) => <InstallDetail row={row.original} />}
        />
      )}
    </Stack>
  );
};

/**
 * An uninstall's duration, counting up until it settles. Same reasoning as
 * {@link RunDuration}: sorted on a number that stays null in flight.
 */
const UninstallDuration = ({ operation }: { operation: OmOperation }) => {
  const now = useNow(
    isOperationProgressing(operation) && !operation.finished_at
  );
  return operation.started_at ? (
    <>{formatRunElapsed(operation.started_at, operation.finished_at, now)}</>
  ) : null;
};

/**
 * The cluster an uninstall removes, and how many nodes it covers. The operation row
 * does not carry the name (its params are withheld, they can hold secrets), so both
 * come from the redacted uninstall report - the same query the expanded row reads, so
 * opening a row costs nothing more.
 */
const UninstallTarget = ({
  operation,
  part,
}: {
  operation: OmOperation;
  part: 'cluster' | 'nodes';
}) => {
  const { data: report } = useUninstallReport(
    operation.id,
    true,
    operation.version
  );
  if (part === 'nodes') {
    return <>{report ? report.members.length : '—'}</>;
  }
  return <>{report?.cluster_name ?? report?.cluster_id ?? '—'}</>;
};

const UNINSTALL_COLUMNS: MRT_ColumnDef<OmOperation>[] = [
  {
    accessorFn: (row) => OPERATION_STATUS_LABEL[row.status] ?? row.status,
    id: 'status',
    header: 'Status',
    Cell: ({ row: { original } }) => (
      <Chip
        size="small"
        label={OPERATION_STATUS_LABEL[original.status] ?? original.status}
        color={OPERATION_STATUS_COLOR[original.status] ?? 'default'}
      />
    ),
  },
  {
    accessorFn: () => '',
    id: 'cluster',
    header: 'Cluster',
    enableSorting: false,
    Cell: ({ row: { original } }) => (
      <UninstallTarget operation={original} part="cluster" />
    ),
  },
  {
    accessorFn: () => '',
    id: 'nodes',
    header: 'Nodes',
    enableSorting: false,
    Cell: ({ row: { original } }) => (
      <UninstallTarget operation={original} part="nodes" />
    ),
  },
  {
    accessorKey: 'started_at',
    header: 'Started',
    size: 230,
    muiTableBodyCellProps: { sx: { whiteSpace: 'nowrap' } },
    Cell: ({ row: { original } }) =>
      original.started_at ? <RunTime value={original.started_at} /> : null,
  },
  {
    accessorFn: (row) =>
      isOperationProgressing(row) || !row.started_at
        ? null
        : runDurationSeconds(row.started_at, row.finished_at),
    id: 'duration',
    header: 'Duration',
    Cell: ({ row: { original } }) => <UninstallDuration operation={original} />,
  },
];

/**
 * Every uninstall this server has run, newest first, each expandable to the teardown's
 * steps per node - the uninstall counterpart of {@link AutomationsInstallsTab}.
 *
 * Only uninstalls that were confirmed appear. One that was dismissed while still
 * checking or awaiting confirmation never started, so it removed nothing and is not a
 * thing that ran.
 *
 * `?expand=<operation_id>` unfolds that row on landing - the uninstall dialog navigates
 * here with it set the moment the operator confirms, as an install does, so confirming
 * goes straight to watching the teardown.
 */
const AutomationsUninstallsTab = () => {
  const omBase = useOmBase();
  const { data: operations, isLoading, error } = useOmOperations();
  const rows = useMemo(
    () =>
      (operations ?? []).filter(
        (operation) => operation.kind === 'uninstall' && operation.started_at
      ),
    [operations]
  );
  const [params] = useSearchParams();
  const expandId = params.get('expand');

  if (isLoading && !operations) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
        <CircularProgress />
      </Box>
    );
  }

  if (error) {
    return (
      <OmError
        placement="load"
        title="Could not load uninstalls"
        messages={(error as Error).message}
      />
    );
  }

  return (
    <Stack gap={2}>
      {rows.length === 0 ? (
        <EmptyState
          title="No uninstalls yet"
          action={{ label: 'Go to Clusters', to: omBase }}
        >
          Every cluster Operations removes is recorded here, so you can watch
          one happen and come back to what it did.
        </EmptyState>
      ) : (
        <Table
          tableName="om-automations-uninstalls"
          columns={UNINSTALL_COLUMNS}
          data={rows}
          getRowId={(row) => row.id}
          enableGlobalFilter={false}
          enableColumnFilters={false}
          enableHiding={false}
          enablePagination={false}
          enableStickyHeader
          enableExpanding
          initialState={
            expandId ? { expanded: { [expandId]: true } } : undefined
          }
          renderDetailPanel={({ row }) => (
            <UninstallProgress operation={row.original} />
          )}
        />
      )}
    </Stack>
  );
};

/** The tabs, and the query-parameter values that address them. */
const TABS = ['installs', 'uninstalls', 'scans'] as const;

type TabId = (typeof TABS)[number];

const SUBTITLE: Record<TabId, string> = {
  installs:
    'Every MongoDB install this server has driven, newest first. Expand one to watch it live or review what it did.',
  uninstalls:
    'Every cluster this server has removed, newest first. Expand one to watch the teardown live or review what it did.',
  scans: 'Every pass Operations made over your nodes, and what each one found.',
};

/**
 * Everything Operations has run, in one place.
 *
 * Installs and scans were two pages, and the scan half was called "Inventory" -- a page
 * that was not an inventory, sitting directly below PMM's own Inventory, which is the
 * single worst naming collision the design review found. They are the same job at heart
 * ("what has run, and did it work"), so they are tabs on one entry, and the entry is
 * named for the job rather than for either half.
 *
 * The tab is in the query string so a link to a particular run's kind survives being
 * pasted into a ticket, and so the legacy `inventory` route can redirect straight to
 * the scans reading.
 */
export const AutomationsPage = () => {
  const omBase = useOmBase();
  const [params, setParams] = useSearchParams();
  const requested = params.get('tab');
  const tab: TabId = TABS.includes(requested as TabId)
    ? (requested as TabId)
    : 'installs';

  return (
    <Box>
      <OmHeader
        title="Automations"
        subtitle={
          <Typography variant="body2" color="text.secondary">
            {SUBTITLE[tab]}
          </Typography>
        }
        actions={
          // Installs start from a node, so this opens Nodes on the ones with nothing
          // monitored on them yet.
          <AdminAction>
            <Button
              variant="contained"
              component={RouterLink}
              to={`${omBase}/${OM_ROUTE_NODES}?filter=unmonitored`}
            >
              Install MongoDB
            </Button>
          </AdminAction>
        }
      />
      <Tabs
        value={tab}
        onChange={(_event, next: TabId) => {
          const nextParams = new URLSearchParams(params);
          nextParams.set('tab', next);
          setParams(nextParams, { replace: true });
        }}
        sx={{ mb: 2 }}
      >
        <Tab
          value="installs"
          label="Installs"
          {...tabProps('automations', 'installs')}
        />
        <Tab
          value="uninstalls"
          label="Uninstalls"
          {...tabProps('automations', 'uninstalls')}
        />
        <Tab
          value="scans"
          label="Scans"
          {...tabProps('automations', 'scans')}
        />
      </Tabs>
      <Box {...tabPanelProps('automations', tab)}>
        {tab === 'installs' && <AutomationsInstallsTab />}
        {tab === 'uninstalls' && <AutomationsUninstallsTab />}
        {tab === 'scans' && <AutomationsScansTab />}
      </Box>
    </Box>
  );
};

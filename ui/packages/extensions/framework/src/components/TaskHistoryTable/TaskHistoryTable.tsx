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

import { useCallback, useMemo, useState } from 'react';
import DownloadIcon from '@mui/icons-material/Download';
import StopCircleIcon from '@mui/icons-material/StopCircle';
import VisibilityIcon from '@mui/icons-material/Visibility';
import WarningAmberIcon from '@mui/icons-material/WarningAmber';
import Button from '@mui/material/Button';
import Dialog from '@mui/material/Dialog';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogContentText from '@mui/material/DialogContentText';
import DialogTitle from '@mui/material/DialogTitle';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { MaterialReactTable, type MRT_ColumnDef } from 'material-react-table';
import { useAuth } from '@pmm-extensions/api';
import { capitalize } from '@pmm-extensions/shared';
import { ActionErrorAlert } from '../ActionErrorAlert';
import {
  isRunningStatus,
  useStopTaskHistory,
  useTaskHistory,
  useTaskHistoryByName,
} from '../../hooks/useTaskHistory';
import { useHasDownloadableFiles } from '../../hooks/useHasDownloadableFiles';
import { EXTENSIONS_TABLE_CLASS } from '../../constants';
import { ChainDisplay } from './ChainDisplay';
import { StatusBadge } from './StatusBadge';
import Box from '@mui/material/Box';
import { formatDuration } from '../../utils/formatDuration';
import { formatTimestamp } from '../../utils/formatTimestamp';
import { TaskFilesDialog } from './TaskFilesDialog';
import type {
  TaskHistoryEntry,
  TaskHistoryStopContract,
  TaskHistoryTableBaseProps,
  TaskHistoryTableProps,
} from './TaskHistoryTable.types';

/** Cache file-list probes across history-table poll ticks. */
const DOWNLOADABLE_FILES_STALE_TIME_MS = 30_000;

/**
 * The em-dash belongs to this column rather than to {@link formatTimestamp}: a
 * history row with no `started_at` is a run still waiting to start, worth
 * marking rather than leaving as the empty cell a never-executed task's list
 * row has.
 */
function startedAtCell(value?: string | null): {
  display: string;
  title?: string;
} {
  const formatted = formatTimestamp(value);
  return formatted ? formatted : { display: '—' };
}

interface MetaShape {
  _chain_task_names?: string[];
  _chain_depth?: number;
}

function readMeta(entry: TaskHistoryEntry): MetaShape {
  const meta = entry.execution_request?.meta as MetaShape | null | undefined;
  return meta ?? {};
}

function canProbeDownloadableFiles(entry: TaskHistoryEntry): boolean {
  return (
    !isRunningStatus(entry.status) &&
    entry.id !== null &&
    entry.id !== undefined &&
    Boolean(entry.task?.output_files_path)
  );
}

const INCOMPLETE_LOGS_LABEL = 'Captured logs are incomplete';

/**
 * Flags a finished run whose log output was partly or wholly lost before it
 * could be stored. Running rows are skipped: their streams report
 * `incomplete` until the terminal capture verdict, and `unknown` covers runs
 * that predate capture tracking, so neither is a loss.
 */
function IncompleteLogsIndicator({ entry }: { entry: TaskHistoryEntry }) {
  if (entry.log_capture !== 'incomplete' || isRunningStatus(entry.status)) {
    return null;
  }
  return (
    <Tooltip
      describeChild
      title={`${INCOMPLETE_LOGS_LABEL}: some of this run's log output was lost before it could be stored.`}
    >
      <Box
        component="span"
        role="img"
        aria-label={INCOMPLETE_LOGS_LABEL}
        // Focusable so keyboard users can reach the tooltip.
        tabIndex={0}
        data-testid="incomplete-logs-indicator"
        sx={{ display: 'inline-flex' }}
      >
        <WarningAmberIcon color="warning" fontSize="small" />
      </Box>
    </Tooltip>
  );
}

function stopConfirmLabel(entry: TaskHistoryEntry): string {
  return entry.task?.name ?? `#${entry.id ?? ''}`;
}

interface DownloadFilesButtonProps {
  entry: TaskHistoryEntry;
  onDownloadFiles: TaskHistoryTableProps['onDownloadFiles'];
  onOpenBuiltIn: (entry: TaskHistoryEntry) => void;
}

/**
 * Render the Download files action only when the run has user-visible files.
 *
 * ``has_logs`` is the wrong signal: logs can exist when the output directory
 * is empty (e.g. only the hidden ``.pmm-extensions-run-result.json`` marker). Probe the
 * files API and hide the button until a non-empty listing is confirmed.
 */
function DownloadFilesButton({
  entry,
  onDownloadFiles,
  onOpenBuiltIn,
}: DownloadFilesButtonProps) {
  const hasFiles = useHasDownloadableFiles(
    entry.id,
    canProbeDownloadableFiles(entry),
    { staleTime: DOWNLOADABLE_FILES_STALE_TIME_MS }
  );

  if (!hasFiles) {
    return null;
  }

  return (
    <Tooltip title="Download files">
      <span>
        <IconButton
          size="small"
          aria-label="Download files"
          onClick={() => {
            if (onDownloadFiles) {
              onDownloadFiles(entry);
            } else {
              onOpenBuiltIn(entry);
            }
          }}
        >
          <DownloadIcon fontSize="small" />
        </IconButton>
      </span>
    </Tooltip>
  );
}

interface ViewProps {
  rows: TaskHistoryEntry[];
  isLoading: boolean;
  resolveUserName: TaskHistoryTableProps['resolveUserName'];
  onViewLogs: TaskHistoryTableProps['onViewLogs'];
  onDownloadFiles: TaskHistoryTableProps['onDownloadFiles'];
  onChainItemClick: TaskHistoryTableProps['onChainItemClick'];
  hideTaskNameColumn?: boolean;
  itemName: string;
  /** Called once the user confirms the stop dialog. */
  onConfirmStop: (entry: TaskHistoryEntry) => void;
  isStopping: boolean;
  /** True when the row's stop action will resolve to a real handler (callback or internal mutation). */
  canStop: (entry: TaskHistoryEntry) => boolean;
  /** Failure of the last action fired from the table, or `null`/`undefined`. */
  actionError: unknown;
  /** Dismiss handler for `actionError`, when the owner supports clearing it. */
  onDismissActionError?: () => void;
}

function TaskHistoryTableView({
  rows,
  isLoading,
  resolveUserName,
  onViewLogs,
  onDownloadFiles,
  onChainItemClick,
  hideTaskNameColumn,
  itemName,
  onConfirmStop,
  isStopping,
  canStop,
  actionError,
  onDismissActionError,
}: ViewProps) {
  const { canMutate } = useAuth();
  const itemLabel = capitalize(itemName);
  const [pendingStopEntry, setPendingStopEntry] =
    useState<TaskHistoryEntry | null>(null);
  const [pendingFilesEntry, setPendingFilesEntry] =
    useState<TaskHistoryEntry | null>(null);

  const requestStop = useCallback(
    (entry: TaskHistoryEntry) => setPendingStopEntry(entry),
    []
  );
  const cancelStop = useCallback(() => setPendingStopEntry(null), []);
  const confirmStop = useCallback(() => {
    if (pendingStopEntry) {
      onConfirmStop(pendingStopEntry);
    }
    setPendingStopEntry(null);
  }, [onConfirmStop, pendingStopEntry]);
  const columns = useMemo<MRT_ColumnDef<TaskHistoryEntry>[]>(() => {
    const cols: MRT_ColumnDef<TaskHistoryEntry>[] = [
      {
        id: 'status',
        header: 'Status',
        size: 120,
        accessorFn: (row) => row.status,
        Cell: ({ row }) => (
          <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center' }}>
            <StatusBadge status={row.original.status} />
            <IncompleteLogsIndicator entry={row.original} />
          </Stack>
        ),
      },
      ...(hideTaskNameColumn
        ? []
        : [
            {
              id: 'task',
              header: itemLabel,
              accessorFn: (row: TaskHistoryEntry) => row.task?.name ?? '',
              size: 140,
            } satisfies MRT_ColumnDef<TaskHistoryEntry>,
          ]),
      {
        id: 'host',
        header: 'Host',
        accessorFn: (row) => row.execution_request?.target ?? '',
        size: 140,
      },
      {
        id: 'chain',
        header: 'Chain',
        enableSorting: false,
        size: 150,
        Cell: ({ row }) => {
          const meta = readMeta(row.original);
          return (
            // A chain chip navigates to another task, so it must not also open
            // this run's detail.
            <Box component="span" onClick={(event) => event.stopPropagation()}>
              <ChainDisplay
                chainNames={meta._chain_task_names}
                chainDepth={meta._chain_depth}
                itemName={itemName}
                onChainItemClick={
                  onChainItemClick
                    ? (name, index) =>
                        onChainItemClick(name, index, row.original)
                    : undefined
                }
              />
            </Box>
          );
        },
      },
      {
        id: 'started_at',
        header: 'Started',
        size: 160,
        accessorFn: (row) => row.started_at ?? '',
        sortingFn: 'datetime',
        Cell: ({ row }) => {
          // Plain body text rather than monospace: the value is a rendered
          // phrase ("3 hours ago"), not a fixed-width machine string.
          const { display, title } = startedAtCell(row.original.started_at);
          return (
            <Typography variant="body2" title={title}>
              {display}
            </Typography>
          );
        },
      },
      {
        id: 'duration',
        header: 'Duration',
        size: 90,
        accessorFn: (row) => row.duration ?? -1,
        Cell: ({ row }) => (
          <Typography variant="body2" sx={{ fontFamily: 'monospace' }}>
            {formatDuration(row.original.duration)}
          </Typography>
        ),
      },
      {
        id: 'executed_by',
        header: 'Executed By',
        size: 120,
        accessorFn: (row) =>
          (resolveUserName
            ? resolveUserName(row.executed_by)
            : (row.executed_by ?? '')) || '',
      },
      {
        id: 'actions',
        header: 'Actions',
        enableSorting: false,
        enableColumnFilter: false,
        size: 120,
        Cell: ({ row }) => {
          const entry = row.original;
          const running = isRunningStatus(entry.status);
          return (
            // Every control in this cell acts on the run without opening it, so
            // the cell swallows the click rather than each button repeating a
            // stopPropagation the next one added would forget.
            <Stack
              direction="row"
              spacing={0.5}
              onClick={(event) => event.stopPropagation()}
            >
              {/*
                Enabled whenever a handler exists, including for a run with no
                log: the execution detail also carries the status, timing and
                failure reason, which is the only way to establish that a run
                marked Done produced nothing. It used to be greyed out for
                exactly the log-less runs a reader most needs to inspect.
              */}
              <Tooltip title="View run details">
                <span>
                  <IconButton
                    size="small"
                    aria-label="View run details"
                    disabled={!onViewLogs}
                    onClick={() => onViewLogs?.(entry)}
                  >
                    <VisibilityIcon fontSize="small" />
                  </IconButton>
                </span>
              </Tooltip>
              {running && canMutate && (
                <Tooltip title={`Stop ${itemName}`}>
                  <span>
                    <IconButton
                      size="small"
                      color="warning"
                      aria-label={`Stop ${itemName}`}
                      onClick={() => requestStop(entry)}
                      disabled={isStopping || !canStop(entry)}
                    >
                      <StopCircleIcon fontSize="small" />
                    </IconButton>
                  </span>
                </Tooltip>
              )}
              <DownloadFilesButton
                entry={entry}
                onDownloadFiles={onDownloadFiles}
                onOpenBuiltIn={setPendingFilesEntry}
              />
            </Stack>
          );
        },
      },
    ];
    return cols;
  }, [
    canMutate,
    hideTaskNameColumn,
    itemLabel,
    itemName,
    onChainItemClick,
    onDownloadFiles,
    onViewLogs,
    requestStop,
    isStopping,
    canStop,
    resolveUserName,
  ]);

  return (
    <>
      {/* The stop dialog closes on confirm, so a refusal that arrives after it
          is gone has to land here, above the rows the user is left looking at. */}
      <ActionErrorAlert
        error={actionError}
        onClose={onDismissActionError}
        sx={{ mb: 2 }}
        testId="task-history-action-error"
      />
      <MaterialReactTable
        columns={columns}
        data={rows}
        state={{ isLoading }}
        enableColumnActions={false}
        enableDensityToggle={false}
        enableFullScreenToggle={false}
        enableHiding={false}
        enablePagination
        enableSorting
        muiTablePaperProps={{
          className: EXTENSIONS_TABLE_CLASS,
          elevation: 0,
        }}
        initialState={{
          density: 'compact',
          sorting: [{ id: 'started_at', desc: true }],
          pagination: { pageIndex: 0, pageSize: 10 },
        }}
        getRowId={(row, index) =>
          String(
            row.id ?? `${row.task?.name ?? 'row'}-${row.started_at ?? index}`
          )
        }
        muiTableBodyRowProps={({ row }) => {
          const running = isRunningStatus(row.original.status);
          // The whole row opens the run, not just the icon: the row was inert
          // before, which read as a dead end to anyone who clicked it.
          const clickable = onViewLogs
            ? {
                onClick: () => onViewLogs(row.original),
                sx: { cursor: 'pointer' },
              }
            : {};

          return running
            ? {
                ...clickable,
                'data-running': 'true',
                sx: { ...clickable.sx, backgroundColor: 'action.hover' },
              }
            : clickable;
        }}
        renderEmptyRowsFallback={() => (
          <Typography
            variant="body2"
            sx={{ p: 2, textAlign: 'center' }}
            color="text.secondary"
          >
            No {itemName} history
          </Typography>
        )}
      />
      <Dialog
        open={pendingStopEntry !== null}
        onClose={cancelStop}
        aria-labelledby="task-history-stop-title"
      >
        <DialogTitle id="task-history-stop-title">Stop {itemName}</DialogTitle>
        <DialogContent>
          <DialogContentText>
            {pendingStopEntry
              ? `Are you sure you want to stop the ${itemName} ${stopConfirmLabel(pendingStopEntry)}?`
              : ''}
          </DialogContentText>
        </DialogContent>
        <DialogActions>
          <Button onClick={cancelStop}>Cancel</Button>
          <Button onClick={confirmStop} variant="contained" autoFocus>
            Stop
          </Button>
        </DialogActions>
      </Dialog>
      <TaskFilesDialog
        open={pendingFilesEntry !== null}
        taskHistoryId={pendingFilesEntry?.id ?? null}
        onClose={() => setPendingFilesEntry(null)}
        itemName={itemName}
      />
    </>
  );
}

// Omit from the base rather than the props union: `Omit` is not distributive,
// so applying it to the union would collapse the stop contract's two branches.
type ConnectedProps = Omit<TaskHistoryTableBaseProps, 'data' | 'isLoading'> &
  TaskHistoryStopContract;

function ConnectedTaskHistoryTable({
  taskName,
  statusFilter,
  pollingIntervalMs,
  disablePolling,
  resolveUserName,
  onViewLogs,
  onStopTask,
  onDownloadFiles,
  onChainItemClick,
  hideTaskNameColumn,
  itemName = 'task',
  actionError,
  onDismissActionError,
}: ConnectedProps) {
  const allHistory = useTaskHistory({
    status: statusFilter,
    pollingIntervalMs,
    disablePolling,
    enabled: !taskName,
  });
  const byNameHistory = useTaskHistoryByName(taskName, {
    status: statusFilter,
    pollingIntervalMs,
    disablePolling,
  });
  const stopMutation = useStopTaskHistory();

  const queryResult = taskName ? byNameHistory : allHistory;
  const rows: TaskHistoryEntry[] = queryResult.data?.items ?? [];
  const isLoading = queryResult.isLoading;

  const onConfirmStop = useCallback(
    (entry: TaskHistoryEntry) => {
      if (onStopTask) {
        onStopTask(entry);
        return;
      }
      if (entry.id !== null && entry.id !== undefined) {
        stopMutation.mutate(entry.id);
      }
    },
    [onStopTask, stopMutation]
  );

  const canStop = useCallback(
    (entry: TaskHistoryEntry) =>
      !!onStopTask || (entry.id !== null && entry.id !== undefined),
    [onStopTask]
  );

  return (
    <TaskHistoryTableView
      rows={rows}
      isLoading={isLoading}
      resolveUserName={resolveUserName}
      onViewLogs={onViewLogs}
      onDownloadFiles={onDownloadFiles}
      onChainItemClick={onChainItemClick}
      hideTaskNameColumn={hideTaskNameColumn}
      itemName={itemName}
      onConfirmStop={onConfirmStop}
      isStopping={stopMutation.isPending}
      canStop={canStop}
      // With no `onStopTask` the stop is this component's own mutation, so it
      // reports itself; otherwise the caller owns the mutation and threads its
      // error back in.
      actionError={onStopTask ? actionError : stopMutation.error}
      onDismissActionError={
        onStopTask ? onDismissActionError : stopMutation.reset
      }
    />
  );
}

type PresentationalProps = Omit<
  TaskHistoryTableBaseProps,
  'taskName' | 'statusFilter' | 'pollingIntervalMs' | 'disablePolling' | 'data'
> &
  TaskHistoryStopContract & {
    data: TaskHistoryEntry[];
  };

function PresentationalTaskHistoryTable({
  data,
  isLoading,
  resolveUserName,
  onViewLogs,
  onStopTask,
  isStopping,
  onDownloadFiles,
  onChainItemClick,
  hideTaskNameColumn,
  itemName = 'task',
  actionError,
  onDismissActionError,
}: PresentationalProps) {
  const onConfirmStop = useCallback(
    (entry: TaskHistoryEntry) => onStopTask?.(entry),
    [onStopTask]
  );

  const canStop = useCallback(() => !!onStopTask, [onStopTask]);

  return (
    <TaskHistoryTableView
      rows={data}
      isLoading={!!isLoading}
      resolveUserName={resolveUserName}
      onViewLogs={onViewLogs}
      onDownloadFiles={onDownloadFiles}
      onChainItemClick={onChainItemClick}
      hideTaskNameColumn={hideTaskNameColumn}
      itemName={itemName}
      onConfirmStop={onConfirmStop}
      isStopping={!!isStopping}
      canStop={canStop}
      actionError={actionError}
      onDismissActionError={onDismissActionError}
    />
  );
}

/**
 * Render task-history rows.
 *
 * Two modes:
 * - Connected: when `data` is omitted, the component fetches via React Query
 *   (requires a `QueryClientProvider`) and polls while running rows exist.
 * - Presentational: when `data` is provided, the component renders the rows
 *   verbatim with no React Query usage — safe for stories, tests, and any
 *   consumer that already owns the data.
 */
export function TaskHistoryTable(props: TaskHistoryTableProps) {
  if (props.data !== undefined) {
    return <PresentationalTaskHistoryTable {...props} data={props.data} />;
  }
  return <ConnectedTaskHistoryTable {...props} />;
}

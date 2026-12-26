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

import { useMemo, useState } from 'react';
import {
  Alert,
  Button,
  Box,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  MenuItem,
  Stack,
  Tooltip,
  Typography,
} from '@mui/material';
import InfoOutlinedIcon from '@mui/icons-material/InfoOutlined';
import WarningAmberIcon from '@mui/icons-material/WarningAmber';
import { Table } from '@percona/peak-ui';
import type { MRT_ColumnDef, MRT_PaginationState } from 'material-react-table';
import { useAuth } from '@pmm-extensions/api';
import { formatTimestamp } from '@pmm-extensions/framework';
import { AllowWritesDialog } from './AllowWritesDialog';
import { BackupRisksDialog } from './BackupRisksDialog';
import { ClusterRestoreNotices } from './ClusterRestoreState';
import { DeleteBackupDialog } from './DeleteBackupDialog';
import { EmptyState } from './EmptyState';
import { MarkRepairedDialog } from './MarkRepairedDialog';
import { OmError } from './OmError';
import {
  LAST_RESTORE,
  PbmActionDialog,
  pbmActionsOf,
  type OfferedAction,
} from './PbmActions';
import { RestoreDialog } from './RestoreDialog';
import { RowOverflowMenu } from './RowOverflowMenu';
import { RunBackupDialog } from './RunBackupDialog';
import { useRowDialog } from './RowDialogHost';
import {
  BACKUPS_POLL_MS,
  useClusterBackups,
  useRefreshBackupsOnChange,
} from '../backupHooks';
import {
  BACKUP_STATUS_COLOR,
  BACKUP_STATUS_LABEL,
  backupRefusal,
  backupWarnings,
  deleteRefusal,
  hasCollectionsAtRisk,
  isBackupIncomplete,
  isBackupStalled,
  isFailedRestore,
  isFoundBackup,
  openPbmOperation,
  openRestoreOf,
  openWorkText,
  restoreRefusal,
  type BackupGateInput,
  type BackupWarning,
} from '../backups';
import { formatBytes, formatRunDuration, formatRunElapsed } from '../format';
import { isOperationProgressing, useOmOperations } from '../operationHooks';
import { pbmByClusterId, useClusterPbmSummaries } from '../pbmHooks';
import { useRestore } from '../restoreHooks';
import { partlyRestoredOf } from '../restores';
import { useOmSettings } from '../settingsHooks';
import { useNow } from '../useNow';
import type { OmBackup, OmOperation, OmPbmSummary } from '../types';

const PAGE_SIZES = [10, 25, 50];

/** A cell with nothing to show. */
const NONE = '-';

/** The link that opens a managed cluster's backups in the row dialog host, for every role, with how many PBM listed last. */
export const BackupsButton = ({
  summary,
  clusterName,
}: {
  summary: OmPbmSummary;
  clusterName: string | null;
}) => {
  const dialog = useRowDialog();
  const count = summary.read_at ? ` (${summary.backup_count})` : '';
  return (
    <Button
      size="small"
      aria-label={`Backups of ${clusterName ?? 'cluster'}${count}`}
      sx={{ whiteSpace: 'nowrap' }}
      onClick={() =>
        dialog.open(
          <BackupsDialog
            clusterId={summary.cluster_id}
            clusterName={clusterName}
            onClose={dialog.close}
          />
        )
      }
    >
      Backups{count}
    </Button>
  );
};

const When = ({ value }: { value: string | null | undefined }) => {
  const at = formatTimestamp(value);
  return at ? <span title={at.title}>{at.display}</span> : <>{NONE}</>;
};

const BackupStatus = ({
  backup,
  deleting,
}: {
  backup: OmBackup;
  deleting: boolean;
}) => {
  if (deleting) {
    return (
      <Chip size="small" variant="outlined" color="info" label="Deleting" />
    );
  }
  if (isBackupStalled(backup)) {
    return (
      <Chip size="small" variant="outlined" color="warning" label="Stalled" />
    );
  }
  if (isBackupIncomplete(backup)) {
    return (
      <Chip
        size="small"
        variant="outlined"
        color="warning"
        label="Incomplete"
      />
    );
  }
  const chip = (
    <Chip
      size="small"
      variant="outlined"
      color={BACKUP_STATUS_COLOR[backup.status] ?? 'default'}
      label={BACKUP_STATUS_LABEL[backup.status] ?? 'Unknown'}
    />
  );
  const since = formatTimestamp(backup.missing_since);
  return backup.status === 'BACKUP_STATUS_MISSING' && since ? (
    <Tooltip title={`Since ${since.title}`}>{chip}</Tooltip>
  ) : (
    chip
  );
};

const Warnings = ({ warnings }: { warnings: BackupWarning[] }) => (
  <Stack direction="row" sx={{ gap: 0.5 }}>
    {warnings.length === 0 && NONE}
    {warnings.map(({ code, severity, text }) => {
      const Icon = severity === 'info' ? InfoOutlinedIcon : WarningAmberIcon;
      return (
        <Tooltip key={code} title={text}>
          <Box
            component="span"
            role="img"
            aria-label={text}
            tabIndex={0}
            sx={{ display: 'inline-flex' }}
          >
            <Icon color={severity} fontSize="small" />
          </Box>
        </Tooltip>
      );
    })}
  </Stack>
);

const Duration = ({ backup }: { backup: OmBackup }) => {
  const running = backup.status === 'BACKUP_STATUS_RUNNING';
  const now = useNow(running);
  const startedAt = backup.started_at ?? '';
  return (
    <>
      {(running
        ? formatRunElapsed(startedAt, null, now)
        : formatRunDuration(startedAt, backup.finished_at)) || NONE}
    </>
  );
};

const useBackupColumns = (
  operations: OmOperation[] | undefined
): MRT_ColumnDef<OmBackup>[] =>
  useMemo(
    () => [
      {
        accessorKey: 'started_at',
        header: 'Started',
        size: 180,
        Cell: ({ row: { original } }) => (
          <Stack>
            <When value={original.started_at} />
            <Typography variant="caption" color="text.secondary">
              {original.name}
            </Typography>
          </Stack>
        ),
      },
      {
        accessorKey: 'status',
        header: 'Status',
        size: 205,
        Cell: ({ row: { original } }) => (
          <BackupStatus
            backup={original}
            deleting={
              !!operations?.some(
                (op) =>
                  op.id === original.open_operation_id &&
                  isOperationProgressing(op)
              )
            }
          />
        ),
      },
      {
        accessorKey: 'type',
        header: 'Type',
        size: 95,
        Cell: ({ row: { original } }) =>
          original.type.charAt(0).toUpperCase() + original.type.slice(1),
      },
      {
        accessorKey: 'size_bytes',
        header: 'Size',
        size: 105,
        Cell: ({ row: { original } }) =>
          formatBytes(original.size_bytes) || NONE,
      },
      {
        accessorKey: 'finished_at',
        header: 'Duration',
        size: 105,
        Cell: ({ row: { original } }) => <Duration backup={original} />,
      },
      {
        accessorKey: 'restore_to',
        header: 'Restore point',
        size: 150,
        Cell: ({ row: { original } }) => <When value={original.restore_to} />,
      },
      {
        accessorKey: 'origin',
        header: 'Taken by',
        size: 160,
        Cell: ({ row: { original } }) =>
          isFoundBackup(original) ? 'Found in storage' : 'PMM',
      },
      {
        accessorKey: 'warnings',
        header: 'Warnings',
        size: 105,
        Cell: ({ row: { original } }) => (
          <Warnings warnings={backupWarnings(original)} />
        ),
      },
    ],
    [operations]
  );

/** A cluster's backups, a page at a time, with what the given row menu offers. */
const BackupsTable = ({
  list,
  page,
  onPageChange,
  operations,
  renderActions,
}: {
  list: ReturnType<typeof useClusterBackups>;
  page: MRT_PaginationState;
  onPageChange: (page: MRT_PaginationState) => void;
  operations: OmOperation[] | undefined;
  /** None for a reader who cannot act. */
  renderActions?: (backup: OmBackup) => React.ReactNode;
}) => {
  const columns = useBackupColumns(operations);
  if (list.isPending) {
    return (
      <Stack alignItems="center" sx={{ py: 3 }}>
        <CircularProgress aria-label="Reading the backups" />
      </Stack>
    );
  }
  const error = list.isError && (
    <OmError
      placement="load"
      title="Could not read the backups"
      messages={list.error.message}
      action={
        <Button
          color="inherit"
          size="small"
          onClick={() => void list.refetch()}
        >
          Try again
        </Button>
      }
    />
  );
  if (!list.data) {
    return error;
  }
  if (list.data.total_items === 0) {
    return (
      <>
        {error}
        <EmptyState title="No backups yet">
          The backups PMM takes of this cluster show here, with the ones it
          finds in the cluster&apos;s storage.
        </EmptyState>
      </>
    );
  }
  return (
    <>
      {error}
      <Table<OmBackup>
        tableName="om-backups"
        columns={columns}
        data={list.data.backups ?? []}
        getRowId={(backup) => backup.backup_id}
        rowCount={list.data.total_items}
        manualPagination
        enablePagination
        // The API orders the list itself, so sorting would reorder one page only.
        enableSorting={false}
        enableTopToolbar={false}
        enableGlobalFilter={false}
        enableColumnFilters={false}
        enableColumnActions={false}
        enableHiding={false}
        muiPaginationProps={{ rowsPerPageOptions: PAGE_SIZES }}
        state={{
          pagination: page,
          showProgressBars: list.isPlaceholderData,
        }}
        onPaginationChange={(updater) =>
          onPageChange(typeof updater === 'function' ? updater(page) : updater)
        }
        enableRowActions={!!renderActions}
        renderRowActions={({ row }) => renderActions?.(row.original)}
      />
    </>
  );
};

/** What the dialog shows in place of the list. */
type Acting =
  | { action: 'backup' }
  | { action: 'delete'; backup: OmBackup }
  | { action: 'risks'; backup: OmBackup }
  | { action: 'restore'; backup: OmBackup }
  | { action: 'allow_writes' }
  | { action: 'mark_repaired' }
  | { action: 'open'; item: OfferedAction };

/** A managed cluster's backups and what a restore left behind, for every role, with what an admin can do about each. */
export const BackupsDialog = ({
  clusterId,
  clusterName,
  choosing: openChoosing = false,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  /** Whether it opens for the choice of a backup to restore. */
  choosing?: boolean;
  onClose: () => void;
}) => {
  const { canMutate } = useAuth();
  const [page, setPage] = useState<MRT_PaginationState>({
    pageIndex: 0,
    pageSize: PAGE_SIZES[0],
  });
  const [acting, setActing] = useState<Acting | null>(null);
  const [choosing, setChoosing] = useState(openChoosing);
  const list = useClusterBackups(clusterId, page);
  const summaries = useClusterPbmSummaries();
  const settings = useOmSettings(
    { cluster_id: clusterId },
    { pollMs: BACKUPS_POLL_MS }
  );
  const operations = useOmOperations();
  const open = openPbmOperation(operations.data, clusterId);
  useRefreshBackupsOnChange(operations.data && (open ?? null));

  const summary = pbmByClusterId(summaries.data).get(clusterId);
  const gate: BackupGateInput = {
    summary,
    settings: settings.data,
    operations: operations.data,
    clusterId,
  };
  const openRestore = openRestoreOf(operations.data, clusterId);
  const { restore: failedRestore } = useRestore(
    openRestore && isFailedRestore(openRestore) ? openRestore.id : null,
    openRestore,
    'list'
  );
  const back = () => setActing(null);
  const target = { clusterId, clusterName, onClose: back };
  const chooseBackup = () => {
    setChoosing(true);
    back();
  };

  // Everybody may see how far a restore is.
  if (acting?.action === 'open' && acting.item.action === 'restore') {
    return (
      <PbmActionDialog
        {...target}
        item={acting.item}
        onChooseBackup={chooseBackup}
      />
    );
  }
  if (acting && canMutate) {
    switch (acting.action) {
      case 'backup':
        return <RunBackupDialog {...target} />;
      case 'delete':
        return (
          <DeleteBackupDialog
            {...target}
            backup={acting.backup}
            operationId={acting.backup.open_operation_id || null}
          />
        );
      case 'restore':
        return (
          <RestoreDialog
            {...target}
            backup={acting.backup}
            onChooseBackup={chooseBackup}
          />
        );
      case 'allow_writes':
        return <AllowWritesDialog {...target} />;
      case 'mark_repaired':
        return (
          <MarkRepairedDialog
            {...target}
            phrase={summary?.mark_repaired_phrase ?? ''}
            writesBlocked={!!summary?.writes_blocked_since}
            mayStillRun={partlyRestoredOf(summary) === 'maybe'}
            onAllowWrites={() => setActing({ action: 'allow_writes' })}
          />
        );
      case 'risks':
        return <BackupRisksDialog backup={acting.backup} onClose={back} />;
      case 'open':
        return (
          <PbmActionDialog
            {...target}
            item={acting.item}
            onChooseBackup={chooseBackup}
          />
        );
    }
  }

  const openText = open && openWorkText(open);
  const openItems = summary
    ? pbmActionsOf(summary, operations.data ?? []).filter((item) => item.reopen)
    : [];
  const lastRestore = openItems.find(({ label }) => label === LAST_RESTORE);
  // The restore behind the work that is open has a line of its own.
  const openWork = [open, openRestore === open ? undefined : openRestore]
    .filter((op) => op !== undefined)
    .map((op) => ({
      op,
      ...openWorkText(op),
      // An install and an uninstall name no operation, and are alone.
      item:
        openItems.find(({ operationId }) => operationId === op.id) ??
        openItems.find(({ operationId }) => !operationId),
    }));
  const refusal = backupRefusal(gate);

  return (
    <Dialog open onClose={onClose} maxWidth="lg" fullWidth>
      <DialogTitle>Backups of {clusterName ?? 'cluster'}</DialogTitle>
      <DialogContent dividers>
        <Stack sx={{ gap: 1.5 }}>
          <ClusterRestoreNotices
            summary={summary}
            open={open}
            openRestore={openRestore}
            onRestore={chooseBackup}
            onMarkRepaired={() => setActing({ action: 'mark_repaired' })}
            onAllowWrites={() => setActing({ action: 'allow_writes' })}
          />
          {openWork.map(({ op, severity, text, hint, item }) => (
            <Alert
              key={op.id}
              severity={severity}
              data-testid={
                op === open ? 'om-backup-open-operation' : 'om-failed-restore'
              }
              action={
                item && (canMutate || item.action === 'restore') ? (
                  <Button
                    color="inherit"
                    size="small"
                    onClick={() => setActing({ action: 'open', item })}
                  >
                    {item.label}
                  </Button>
                ) : undefined
              }
            >
              {text}
              {canMutate && ` ${hint}`}
            </Alert>
          ))}
          {canMutate && choosing && (
            <Alert severity="info" data-testid="om-choose-backup">
              Choose the backup to restore, in the menu of its row. The same one
              is possible.
            </Alert>
          )}
          <BackupsTable
            list={list}
            page={page}
            onPageChange={setPage}
            operations={operations.data}
            renderActions={
              canMutate
                ? (backup) => (
                    <RowOverflowMenu
                      label={`Actions for backup ${backup.name}`}
                    >
                      {(close) => {
                        const reason = backup.open_operation_id
                          ? ''
                          : deleteRefusal(backup, gate);
                        const restoreReason = restoreRefusal(backup, {
                          ...gate,
                          failedRestore,
                        });
                        return [
                          <Tooltip key="restore" title={restoreReason}>
                            <Box component="span">
                              <MenuItem
                                disabled={restoreReason !== ''}
                                onClick={() => {
                                  setActing({ action: 'restore', backup });
                                  close();
                                }}
                              >
                                Restore
                              </MenuItem>
                            </Box>
                          </Tooltip>,
                          hasCollectionsAtRisk(backup) && (
                            <MenuItem
                              key="risks"
                              onClick={() => {
                                setActing({ action: 'risks', backup });
                                close();
                              }}
                            >
                              Show collections at risk
                            </MenuItem>
                          ),
                          <Tooltip key="delete" title={reason}>
                            <Box component="span">
                              <MenuItem
                                disabled={reason !== ''}
                                onClick={() => {
                                  setActing({ action: 'delete', backup });
                                  close();
                                }}
                              >
                                {backup.open_operation_id
                                  ? 'Show delete'
                                  : 'Delete backup'}
                              </MenuItem>
                            </Box>
                          </Tooltip>,
                        ];
                      }}
                    </RowOverflowMenu>
                  )
                : undefined
            }
          />
        </Stack>
      </DialogContent>
      <DialogActions>
        {canMutate && refusal && !openText && (
          <Typography
            id="om-backup-refusal"
            variant="body2"
            color="text.secondary"
            data-testid="om-backup-refusal"
          >
            {refusal}
          </Typography>
        )}
        {canMutate && lastRestore && (
          <Button
            onClick={() => setActing({ action: 'open', item: lastRestore })}
          >
            {lastRestore.label}
          </Button>
        )}
        <Button onClick={onClose}>Close</Button>
        {canMutate && (
          <Button
            variant="contained"
            disabled={refusal !== ''}
            aria-describedby={
              refusal && !openText ? 'om-backup-refusal' : undefined
            }
            onClick={() => setActing({ action: 'backup' })}
          >
            Back up now
          </Button>
        )}
      </DialogActions>
    </Dialog>
  );
};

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
import { Box, MenuItem, Tooltip } from '@mui/material';
import { useAuth } from '@pmm-extensions/api';
import { RowOverflowMenu } from './RowOverflowMenu';
import { useRowDialog } from './RowDialogHost';
import { AllowWritesDialog } from './AllowWritesDialog';
import { ConfigurePbmDialog } from './ConfigurePbmDialog';
import { InstallPbmDialog } from './InstallPbmDialog';
import { UninstallPbmDialog } from './UninstallPbmDialog';
import { DeleteBackupDialog } from './DeleteBackupDialog';
import { RestoreDialog } from './RestoreDialog';
import { RunBackupDialog } from './RunBackupDialog';
import {
  ALLOW_WRITES,
  BACKUP_DELETE,
  BACKUP_OWNER_OPERATIONS,
  BACKUP_RUN,
  PBM_CONFIGURE,
  PBM_INSTALL,
  PBM_KINDS,
  RESTORE_CHECK,
  RESTORE_RUN,
  backupRefusal,
  lastRestoreOf,
  openPbmOperation,
  openRestoreOf,
  wayOutOf,
} from '../backups';
import { pbmConfigureAbandonOnly } from '../constants';
import { isOperationBusy, useOmOperations } from '../operationHooks';
import { useOmSettings } from '../settingsHooks';
import type { OmOperation, OmPbmSummary } from '../types';

/** The kinds that work on a restore or on what it left behind. */
const RESTORE_KINDS = [RESTORE_CHECK, RESTORE_RUN, ALLOW_WRITES];

const BUSY_TITLE = 'This cluster already has an operation in progress.';

type PbmAction =
  | 'install'
  | 'uninstall'
  | 'configure'
  | 'backup'
  | 'delete_backup'
  | 'restore_check'
  | 'restore'
  | 'allow_writes';

/** The action a cluster offers; reopen when it shows the open operation rather than starting one. */
export interface OfferedAction {
  action: PbmAction;
  label: string;
  reopen: boolean;
  /** The open configure, backup, delete or restore a reopen shows. */
  operationId?: string;
}

/** What shows the last restore of a cluster after its end. */
export const LAST_RESTORE = 'Show last restore';

/** The backup-agent actions a cluster offers now: show the open one, to resume once it failed unless its reason rules that out, else back up and install where PMM's install did or did not succeed, configure where its settings can be applied, and uninstall what PMM put there. */
const currentActionsOf = (
  summary: OmPbmSummary,
  operations: OmOperation[]
): OfferedAction[] => {
  const open = openPbmOperation(operations, summary.cluster_id);
  if (open && RESTORE_KINDS.includes(open.kind)) {
    // A failed restore waits behind a check for the next one, or behind a lift of the write block.
    const restore = openRestoreOf(operations, summary.cluster_id);
    const shown: OfferedAction[] = [];
    if (open.kind === RESTORE_CHECK) {
      shown.push({
        action: 'restore_check',
        label: 'Show restore check',
        reopen: true,
        operationId: open.id,
      });
    }
    if (open.kind === ALLOW_WRITES && open.status === 'awaiting_confirmation') {
      shown.push({
        action: 'allow_writes',
        label: 'Allow writes',
        reopen: true,
        operationId: open.id,
      });
    }
    if (restore) {
      shown.push({
        action: 'restore',
        label: 'Show restore',
        reopen: true,
        operationId: restore.id,
      });
    }
    return shown;
  }
  if (open) {
    const abandonOnly =
      wayOutOf(open) !== 'resume' ||
      (summary.configure?.operation_id === open.id &&
        pbmConfigureAbandonOnly(summary.configure.reason));
    const verb = open.status === 'failed' && !abandonOnly ? 'Resume' : 'Show';
    if (open.kind === PBM_CONFIGURE) {
      return [
        {
          action: 'configure',
          label: `${verb} PBM configuration`,
          reopen: true,
          operationId: open.id,
        },
      ];
    }
    if (open.kind === BACKUP_RUN || open.kind === BACKUP_DELETE) {
      const running = open.kind === BACKUP_RUN;
      return [
        {
          action: running ? 'backup' : 'delete_backup',
          label: `${verb} ${running ? 'backup' : 'backup delete'}`,
          reopen: true,
          operationId: open.id,
        },
      ];
    }
    return [
      open.kind === PBM_INSTALL
        ? { action: 'install', label: `${verb} PBM install`, reopen: true }
        : { action: 'uninstall', label: `${verb} PBM uninstall`, reopen: true },
    ];
  }
  const offered: OfferedAction[] = [];
  if (summary.backup_owner === BACKUP_OWNER_OPERATIONS) {
    offered.push({ action: 'backup', label: 'Back up now', reopen: false });
  }
  if (
    summary.backup_owner !== BACKUP_OWNER_OPERATIONS &&
    (summary.installed_by_operations || summary.state === 'not_installed')
  ) {
    offered.push({ action: 'install', label: 'Install PBM', reopen: false });
  }
  const configure = summary.configure?.state;
  if (
    summary.backup_owner === BACKUP_OWNER_OPERATIONS &&
    (configure === 'pending_apply' || configure === 'applied')
  ) {
    offered.push({
      action: 'configure',
      label: 'Configure PBM',
      reopen: false,
    });
  }
  if (summary.installed_by_operations) {
    offered.push({
      action: 'uninstall',
      label: 'Uninstall PBM',
      reopen: false,
    });
  }
  return offered;
};

/** What a cluster offers now, and its last restore unless that is still open. */
export const pbmActionsOf = (
  summary: OmPbmSummary,
  operations: OmOperation[]
): OfferedAction[] => {
  const offered = currentActionsOf(summary, operations);
  const last = lastRestoreOf(operations, summary.cluster_id);
  return !last || offered.some(({ operationId }) => operationId === last.id)
    ? offered
    : [
        ...offered,
        {
          action: 'restore',
          label: LAST_RESTORE,
          reopen: true,
          operationId: last.id,
        },
      ];
};

/** The dialog an offered action opens. */
export const PbmActionDialog = ({
  item,
  clusterId,
  clusterName,
  onChooseBackup,
  onClose,
}: {
  item: OfferedAction;
  clusterId: string;
  clusterName: string | null;
  /** Lets the reader choose a backup for another restore. */
  onChooseBackup?: () => void;
  onClose: () => void;
}) => {
  if (item.action === 'install') {
    return (
      <InstallPbmDialog
        clusterId={clusterId}
        clusterName={clusterName}
        reopen={item.reopen}
        onClose={onClose}
      />
    );
  }
  if (item.action === 'configure') {
    return (
      <ConfigurePbmDialog
        clusterId={clusterId}
        clusterName={clusterName}
        operationId={item.operationId}
        onClose={onClose}
      />
    );
  }
  if (item.action === 'backup') {
    return (
      <RunBackupDialog
        clusterId={clusterId}
        clusterName={clusterName}
        operationId={item.operationId}
        onClose={onClose}
      />
    );
  }
  if (item.action === 'delete_backup') {
    return (
      <DeleteBackupDialog
        clusterId={clusterId}
        clusterName={clusterName}
        operationId={item.operationId}
        onClose={onClose}
      />
    );
  }
  if (item.action === 'allow_writes') {
    return (
      <AllowWritesDialog
        clusterId={clusterId}
        clusterName={clusterName}
        onClose={onClose}
      />
    );
  }
  if (item.action === 'restore_check' || item.action === 'restore') {
    const shown =
      item.action === 'restore'
        ? { operationId: item.operationId }
        : { checkId: item.operationId };
    return (
      <RestoreDialog
        clusterId={clusterId}
        clusterName={clusterName}
        {...shown}
        onChooseBackup={onChooseBackup}
        onClose={onClose}
      />
    );
  }
  return (
    <UninstallPbmDialog
      clusterId={clusterId}
      clusterName={clusterName}
      onClose={onClose}
    />
  );
};

/** A menu item with the reason it is disabled as its title. */
const ActionItem = ({
  label,
  refusal,
  onClick,
  ...rest
}: {
  label: string;
  refusal: string;
  onClick: () => void;
}) => (
  <Tooltip {...rest} title={refusal}>
    <Box component="span">
      <MenuItem disabled={refusal !== ''} onClick={onClick}>
        {label}
      </MenuItem>
    </Box>
  </Tooltip>
);

/** Back up now, whose settings are read only once the menu that holds it is open. */
const BackUpNowItem = ({
  summary,
  busy,
  ...item
}: {
  summary: OmPbmSummary;
  busy: boolean;
  label: string;
  onClick: () => void;
}) => {
  const settings = useOmSettings({ cluster_id: summary.cluster_id });
  const refusal = settings.isPending
    ? 'Reading the backup settings…'
    : backupRefusal({
        summary,
        settings: settings.data,
        operations: undefined,
        clusterId: summary.cluster_id,
      });
  return <ActionItem {...item} refusal={busy ? BUSY_TITLE : refusal} />;
};

/** A managed cluster's backup-agent action behind an overflow menu, for an admin, opening its dialog in the row dialog host. */
export const PbmActions = ({
  summary,
  clusterName,
  renderBackups,
}: {
  summary: OmPbmSummary;
  clusterName: string | null;
  /** The cluster's backups, opened to choose one to restore. */
  renderBackups?: (onClose: () => void) => ReactNode;
}) => {
  const { canMutate } = useAuth();
  const operations = useOmOperations();
  const dialog = useRowDialog();

  if (!canMutate) {
    return null;
  }
  const clusterOps = (operations.data ?? []).filter(
    (op) => op.cluster_id === summary.cluster_id
  );
  const offered = pbmActionsOf(summary, clusterOps);
  const busy =
    !offered[0]?.reopen &&
    clusterOps.some(
      (op) => !PBM_KINDS.includes(op.kind) && isOperationBusy(op)
    );

  if (offered.length === 0) {
    return null;
  }
  return (
    <RowOverflowMenu label={`Backup actions for ${clusterName ?? 'cluster'}`}>
      {(close) =>
        offered.map((item) => {
          const onClick = () => {
            dialog.open(
              <PbmActionDialog
                item={item}
                clusterId={summary.cluster_id}
                clusterName={clusterName}
                onChooseBackup={
                  renderBackups &&
                  (() => dialog.open(renderBackups(dialog.close)))
                }
                onClose={dialog.close}
              />
            );
            close();
          };
          return item.action === 'backup' && !item.reopen ? (
            <BackUpNowItem
              key={item.label}
              summary={summary}
              busy={busy}
              label={item.label}
              onClick={onClick}
            />
          ) : (
            <ActionItem
              key={item.label}
              label={item.label}
              refusal={busy && !item.reopen ? BUSY_TITLE : ''}
              onClick={onClick}
            />
          );
        })
      }
    </RowOverflowMenu>
  );
};

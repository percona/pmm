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
import { Box, MenuItem, Tooltip } from '@mui/material';
import { useAuth } from '@pmm-extensions/api';
import { RowOverflowMenu } from './RowOverflowMenu';
import { useRowDialog } from './RowDialogHost';
import { ConfigurePbmDialog } from './ConfigurePbmDialog';
import { InstallPbmDialog } from './InstallPbmDialog';
import { UninstallPbmDialog } from './UninstallPbmDialog';
import { pbmConfigureAbandonOnly } from '../constants';
import { isOperationBusy, useOmOperations } from '../operationHooks';
import type { OmOperation, OmPbmSummary } from '../types';

const PBM_INSTALL = 'pbm.install';
const PBM_UNINSTALL = 'pbm.uninstall';
const PBM_CONFIGURE = 'pbm.configure';
const PBM_KINDS = [PBM_INSTALL, PBM_UNINSTALL, PBM_CONFIGURE];
const BACKUP_OWNER_OPERATIONS = 'operations';

/** Statuses after which a backup-agent operation no longer answers its cluster's next trigger. */
const CLOSED_STATUSES: readonly OmOperation['status'][] = [
  'succeeded',
  'cancelled',
  'rolled_back',
  'abandoned',
  'external',
];

const BUSY_TITLE = 'This cluster already has an operation in progress.';

type PbmAction = 'install' | 'uninstall' | 'configure';

/** The action a cluster offers; reopen when it shows the open operation rather than starting one. */
interface OfferedAction {
  action: PbmAction;
  label: string;
  reopen: boolean;
  /** The open configure a reopen shows. */
  operationId?: string;
}

/** The backup-agent actions a cluster offers: show the open one, to resume once it failed unless its reason rules that out, else install unless PMM's install succeeded, configure where its settings can be applied, and uninstall what PMM put there. */
export const pbmActionsOf = (
  summary: OmPbmSummary,
  operations: OmOperation[]
): OfferedAction[] => {
  const open = operations.find(
    (op) =>
      op.cluster_id === summary.cluster_id &&
      PBM_KINDS.includes(op.kind) &&
      !CLOSED_STATUSES.includes(op.status)
  );
  if (open) {
    const abandonOnly =
      summary.configure?.operation_id === open.id &&
      pbmConfigureAbandonOnly(summary.configure.reason);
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
    return [
      open.kind === PBM_INSTALL
        ? { action: 'install', label: `${verb} PBM install`, reopen: true }
        : { action: 'uninstall', label: `${verb} PBM uninstall`, reopen: true },
    ];
  }
  const offered: OfferedAction[] = [];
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

const PbmActionDialog = ({
  item,
  clusterId,
  clusterName,
  onClose,
}: {
  item: OfferedAction;
  clusterId: string;
  clusterName: string | null;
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
  return (
    <UninstallPbmDialog
      clusterId={clusterId}
      clusterName={clusterName}
      onClose={onClose}
    />
  );
};

/** A managed cluster's backup-agent action behind an overflow menu, for an admin, opening its dialog in the row dialog host. */
export const PbmActions = ({
  summary,
  clusterName,
}: {
  summary: OmPbmSummary;
  clusterName: string | null;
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
        offered.map((item) => (
          <Tooltip key={item.action} title={busy ? BUSY_TITLE : ''}>
            <Box component="span">
              <MenuItem
                disabled={busy}
                onClick={() => {
                  dialog.open(
                    <PbmActionDialog
                      item={item}
                      clusterId={summary.cluster_id}
                      clusterName={clusterName}
                      onClose={dialog.close}
                    />
                  );
                  close();
                }}
              >
                {item.label}
              </MenuItem>
            </Box>
          </Tooltip>
        ))
      }
    </RowOverflowMenu>
  );
};

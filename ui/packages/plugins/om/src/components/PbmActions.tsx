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
import { useState } from 'react';
import { Box, MenuItem, Tooltip } from '@mui/material';
import { useAuth } from '@pmm-extensions/api';
import { RowOverflowMenu } from './RowOverflowMenu';
import { InstallPbmDialog } from './InstallPbmDialog';
import { UninstallPbmDialog } from './UninstallPbmDialog';
import { isOperationBusy, useOmOperations } from '../operationHooks';
import type { OmOperation, OmPbmSummary } from '../types';

const PBM_INSTALL = 'pbm.install';
const PBM_UNINSTALL = 'pbm.uninstall';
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

type PbmAction = 'install' | 'uninstall';

/** The action a cluster offers; reopen when it shows the open operation rather than starting one. */
interface OfferedAction {
  action: PbmAction;
  label: string;
  reopen: boolean;
}

/** The backup-agent actions a cluster offers: show the open one, to resume once it failed, else install unless PMM's install succeeded, and uninstall what PMM put there. */
export const pbmActionsOf = (
  summary: OmPbmSummary,
  operations: OmOperation[]
): OfferedAction[] => {
  const open = operations.find(
    (op) =>
      op.cluster_id === summary.cluster_id &&
      (op.kind === PBM_INSTALL || op.kind === PBM_UNINSTALL) &&
      !CLOSED_STATUSES.includes(op.status)
  );
  if (open) {
    const verb = open.status === 'failed' ? 'Resume' : 'Show';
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
  if (summary.installed_by_operations) {
    offered.push({
      action: 'uninstall',
      label: 'Uninstall PBM',
      reopen: false,
    });
  }
  return offered;
};

/** A managed cluster's backup-agent action behind an overflow menu, for an admin, with the dialog it opens. */
export const PbmActions = ({
  summary,
  clusterName,
}: {
  summary: OmPbmSummary;
  clusterName: string | null;
}) => {
  const { canMutate } = useAuth();
  const operations = useOmOperations();
  const [opened, setOpened] = useState<OfferedAction | null>(null);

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
      (op) =>
        op.kind !== PBM_INSTALL &&
        op.kind !== PBM_UNINSTALL &&
        isOperationBusy(op)
    );

  return (
    <>
      {offered.length > 0 && (
        <RowOverflowMenu
          label={`Backup actions for ${clusterName ?? 'cluster'}`}
        >
          {(close) =>
            offered.map((item) => (
              <Tooltip key={item.action} title={busy ? BUSY_TITLE : ''}>
                <Box component="span">
                  <MenuItem
                    disabled={busy}
                    onClick={() => {
                      setOpened(item);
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
      )}
      {opened?.action === 'install' && (
        <InstallPbmDialog
          clusterId={summary.cluster_id}
          clusterName={clusterName}
          reopen={opened.reopen}
          onClose={() => setOpened(null)}
        />
      )}
      {opened?.action === 'uninstall' && (
        <UninstallPbmDialog
          clusterId={summary.cluster_id}
          clusterName={clusterName}
          onClose={() => setOpened(null)}
        />
      )}
    </>
  );
};

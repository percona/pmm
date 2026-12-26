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

import {
  Alert,
  Box,
  Button,
  Chip,
  Stack,
  Tooltip,
  Typography,
} from '@mui/material';
import { useAuth } from '@pmm-extensions/api';
import { CommandField } from './CommandField';
import { OmError } from './OmError';
import { ALLOW_WRITES, RESTORE_RUN, openPbmOperation } from '../backups';
import { exactTime } from '../format';
import { useOmOperations } from '../operationHooks';
import type { OmOperation, OmPbmSummary } from '../types';

/** Lifts a write block without PMM, as pmm-managed names it. */
const ALLOW_WRITES_COMMAND =
  'db.adminCommand({ setUserWriteBlockMode: 1, global: false })';

/** The statuses of a restore that has begun to change the cluster or may do so. */
const RESTORING: readonly OmOperation['status'][] = [
  'queued',
  'running',
  'cancelling',
];

const isRestoring = (open: OmOperation | undefined): boolean =>
  open?.kind === RESTORE_RUN && RESTORING.includes(open.status);

/** Whether a lift of the write block goes on by itself. */
const isLifting = (open: OmOperation | undefined): boolean =>
  open?.kind === ALLOW_WRITES && open.status !== 'awaiting_confirmation';

/** Why a partly restored cluster cannot be marked as repaired now, else empty. */
const repairRefusalOf = (open: OmOperation | undefined): string => {
  if (open?.kind !== RESTORE_RUN) {
    return '';
  }
  return open.status === 'failed'
    ? 'Abandon the failed restore first.'
    : 'A restore of this cluster is open.';
};

/** What a restore did to a cluster, as chips for its row; none for a cluster without one. */
export const ClusterRestoreChips = ({ summary }: { summary: OmPbmSummary }) => {
  const operations = useOmOperations();
  const open = openPbmOperation(operations.data, summary.cluster_id);
  const restoring = isRestoring(open);
  const {
    partly_restored_since: partlySince,
    writes_blocked_since: blockedSince,
  } = summary;
  if (!partlySince && !blockedSince && open?.kind !== RESTORE_RUN) {
    return null;
  }
  return (
    <Stack direction="row" sx={{ gap: 0.5 }}>
      {partlySince && (
        <Tooltip
          title={`Do not use this cluster. Since ${exactTime(partlySince)}`}
        >
          <Chip
            size="small"
            color="error"
            label="Partly restored"
            data-testid="om-partly-restored"
          />
        </Tooltip>
      )}
      {/* A running restore blocks writes itself. */}
      {blockedSince && !restoring && (
        <Tooltip
          title={`Applications cannot write. Since ${exactTime(blockedSince)}`}
        >
          <Chip
            size="small"
            color="warning"
            label="Writes blocked"
            data-testid="om-writes-blocked"
          />
        </Tooltip>
      )}
      {open?.kind === RESTORE_RUN && (
        <Chip
          size="small"
          variant="outlined"
          color={open.status === 'failed' ? 'warning' : 'info'}
          label={
            open.status === 'failed'
              ? 'Restore failed'
              : restoring
                ? 'Restoring'
                : 'Restore not started'
          }
          data-testid="om-restore-open"
        />
      )}
    </Stack>
  );
};

/** What a restore left behind on a cluster, above its backups. */
export const ClusterRestoreNotices = ({
  summary,
  open,
  onRestore,
  onMarkRepaired,
  onAllowWrites,
}: {
  summary: OmPbmSummary | undefined;
  open: OmOperation | undefined;
  onRestore: () => void;
  onMarkRepaired: () => void;
  onAllowWrites: () => void;
}) => {
  const { canMutate } = useAuth();
  const partlySince = summary?.partly_restored_since;
  const blockedSince = summary?.writes_blocked_since;
  const repairRefusal = repairRefusalOf(open);
  return (
    <>
      {partlySince && (
        <OmError
          placement="load"
          title={`Partly restored since ${exactTime(partlySince)}: do not use this cluster`}
          messages="Backups are refused until a restore succeeds."
          action={
            canMutate && (
              <Stack direction="row" sx={{ gap: 0.5 }}>
                <Button color="inherit" size="small" onClick={onRestore}>
                  Restore a backup
                </Button>
                <Tooltip title={repairRefusal}>
                  <Box component="span">
                    <Button
                      color="inherit"
                      size="small"
                      disabled={repairRefusal !== ''}
                      onClick={onMarkRepaired}
                    >
                      Mark as repaired
                    </Button>
                  </Box>
                </Tooltip>
              </Stack>
            )
          }
        />
      )}
      {blockedSince && !isRestoring(open) && (
        <Alert
          severity="warning"
          data-testid="om-writes-blocked-notice"
          action={
            canMutate &&
            !isLifting(open) && (
              <Button color="inherit" size="small" onClick={onAllowWrites}>
                Allow writes
              </Button>
            )
          }
        >
          Applications cannot write to this cluster. PMM blocked writes for a
          restore on {exactTime(blockedSince)}.
          {canMutate && (
            <>
              <Typography variant="body2" sx={{ mt: 1, mb: 0.5 }}>
                Do it without PMM:
              </Typography>
              <CommandField command={ALLOW_WRITES_COMMAND} />
            </>
          )}
        </Alert>
      )}
    </>
  );
};

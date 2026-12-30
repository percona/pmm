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
import { AlertButton } from './AlertButton';
import { CommandField } from './CommandField';
import { OmError } from './OmError';
import { ALLOW_WRITES, isFailedRestore, openRestoreOf } from '../backups';
import { exactTime } from '../format';
import { useOmOperations } from '../operationHooks';
import {
  RESTART_AGENTS,
  WRITE_BLOCK_EFFECT,
  partlyRestoredOf,
} from '../restores';
import type { OmOperation, OmPbmSummary } from '../types';

/** Lifts a write block without PMM, as pmm-managed names it. */
const ALLOW_WRITES_COMMAND =
  'db.adminCommand({ setUserWriteBlockMode: 1, global: false })';

const BLOCKED_ELSEWHERE = 'Writes are blocked on this cluster, not by PMM';

const LiftByHand = ({
  intro,
  openRestore,
}: {
  intro: string;
  openRestore: OmOperation | undefined;
}) => (
  <>
    {isFailedRestore(openRestore) && (
      <Typography variant="body2" sx={{ mt: 1 }}>
        Do not lift it while a restore may still run. First click{' '}
        <strong>Resume</strong> in the failed restore, or restart pbm-agent on
        every member that holds data.
      </Typography>
    )}
    <Typography variant="body2" sx={{ mt: 1, mb: 0.5 }}>
      {intro}
    </Typography>
    <CommandField command={ALLOW_WRITES_COMMAND} />
  </>
);

/** The statuses of a restore that has begun to change the cluster or may do so. */
const RESTORING: readonly OmOperation['status'][] = [
  'queued',
  'running',
  'cancelling',
];

const isRestoring = (openRestore: OmOperation | undefined): boolean =>
  !!openRestore && RESTORING.includes(openRestore.status);

/** Why a partly restored cluster cannot be marked as repaired now, else empty. */
const repairRefusalOf = (openRestore: OmOperation | undefined): string => {
  if (!openRestore) {
    return '';
  }
  return openRestore.status === 'failed'
    ? 'Abandon the failed restore first.'
    : 'A restore of this cluster is open.';
};

/** What a restore did to a cluster, as chips for its row; none for a cluster without one. */
export const ClusterRestoreChips = ({ summary }: { summary: OmPbmSummary }) => {
  const operations = useOmOperations();
  const open = openRestoreOf(operations.data, summary.cluster_id);
  const restoring = isRestoring(open);
  const {
    partly_restored_since: partlySince,
    writes_blocked_since: blockedSince,
    writes_blocked_elsewhere: blockedElsewhere,
  } = summary;
  if (!partlySince && !blockedSince && !blockedElsewhere && !open) {
    return null;
  }
  return (
    <Stack direction="row" sx={{ gap: 0.5, flexWrap: 'wrap' }}>
      {partlySince && (
        <Tooltip
          describeChild
          title={`Do not use this cluster. Since ${exactTime(partlySince)}`}
        >
          <Chip
            tabIndex={0}
            size="small"
            color="error"
            label={
              partlyRestoredOf(summary) === 'maybe'
                ? 'May be partly restored'
                : 'Partly restored'
            }
            data-testid="om-partly-restored"
          />
        </Tooltip>
      )}
      {/* A running restore blocks writes itself. */}
      {(blockedSince || blockedElsewhere) && !restoring && (
        <Tooltip
          describeChild
          title={`${
            blockedSince
              ? `PMM's write block is on since ${exactTime(blockedSince)}`
              : BLOCKED_ELSEWHERE
          }: ${WRITE_BLOCK_EFFECT}`}
        >
          <Chip
            tabIndex={0}
            size="small"
            color="warning"
            label="Write block on"
            data-testid="om-writes-blocked"
          />
        </Tooltip>
      )}
      {open && (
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
  openRestore,
  onRestore,
  onMarkRepaired,
  onAllowWrites,
}: {
  summary: OmPbmSummary | undefined;
  /** The backup-agent operation at work. */
  open: OmOperation | undefined;
  /** The open restore, which can wait behind the operation at work. */
  openRestore: OmOperation | undefined;
  onRestore: () => void;
  onMarkRepaired: () => void;
  onAllowWrites: () => void;
}) => {
  const { canMutate } = useAuth();
  const partlySince = summary?.partly_restored_since;
  const blockedSince = summary?.writes_blocked_since;
  const repairRefusal = repairRefusalOf(openRestore);
  const uncertain = partlyRestoredOf(summary) === 'maybe';
  return (
    <>
      {partlySince && (
        <OmError
          placement="load"
          title={`${uncertain ? 'May be only partly' : 'Partly'} restored since ${exactTime(partlySince)}: do not use this cluster`}
          messages={[
            'Backups are refused until a restore succeeds or an admin marks the cluster as repaired.',
            ...(uncertain
              ? [`An abandoned restore may still run. ${RESTART_AGENTS}`]
              : []),
          ]}
          action={
            canMutate && (
              <Stack direction="row" sx={{ gap: 0.5 }}>
                {(!openRestore || isFailedRestore(openRestore)) && (
                  <Button color="inherit" size="small" onClick={onRestore}>
                    Restore a backup
                  </Button>
                )}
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
      {blockedSince && !isRestoring(openRestore) && (
        <Alert
          severity="warning"
          data-testid="om-writes-blocked-notice"
          action={
            canMutate &&
            open?.kind !== ALLOW_WRITES && (
              <AlertButton severity="warning" onClick={onAllowWrites}>
                Allow writes
              </AlertButton>
            )
          }
        >
          PMM's write block is on since a restore on {exactTime(blockedSince)}:{' '}
          {WRITE_BLOCK_EFFECT}
          {canMutate && (
            <LiftByHand intro="Do it without PMM:" openRestore={openRestore} />
          )}
        </Alert>
      )}
      {summary?.writes_blocked_elsewhere &&
        !blockedSince &&
        !isRestoring(openRestore) && (
          <Alert severity="warning" data-testid="om-writes-blocked-elsewhere">
            {BLOCKED_ELSEWHERE}: {WRITE_BLOCK_EFFECT} PMM does not lift this
            block.
            {canMutate && (
              <LiftByHand
                intro="If nobody blocks writes on purpose, lift it yourself:"
                openRestore={openRestore}
              />
            )}
          </Alert>
        )}
    </>
  );
};

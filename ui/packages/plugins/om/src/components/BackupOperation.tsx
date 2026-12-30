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
import {
  Alert,
  Button,
  CircularProgress,
  LinearProgress,
  Stack,
  Typography,
} from '@mui/material';
import { OmError } from './OmError';
import { ELEVATION_ERROR_CODES } from './ElevationFix';
import { latestStep } from './OperationStepMatrix';
import { PbmElevationBlocked, PbmFailureCause } from './PbmNotices';
import { PbmProgress, pbmStepRows } from './PbmProgress';
import {
  isOperationPending,
  useAbandonOperation,
  useCancelOperation,
  useOmOperation,
  useResumeOperation,
} from '../operationHooks';
import { useOperationActions } from '../operationActions';
import { BACKUP_KEYS } from '../backupHooks';
import { backupFailure, wayOutOf, type WayOut } from '../backups';
import { PBM_STEP_LABEL } from '../constants';
import { formatRunElapsed } from '../format';
import { useRefreshPbmAfterOperation } from '../pbmHooks';
import { useNow } from '../useNow';
import type { OmOperation } from '../types';

const WAY_OUT_TEXT: Record<WayOut, string> = {
  resume:
    'Until you resume or abandon it, no other backup operation can start on this cluster.',
  abandon:
    'Until you abandon it, no other backup operation can start on this cluster.',
  dismiss:
    'Until you dismiss it, no other backup operation can start on this cluster.',
};

/** Follows a backup or a delete to its end, through what others do to it; it acts once a read made since the dialog opened has answered or failed, as the server refuses a version that moved on. */
export const useBackupOperation = (operationId: string | null) => {
  const read = useOmOperation(operationId, { pollFailed: true });
  const operation = read.data?.operation;
  useRefreshPbmAfterOperation(operation, BACKUP_KEYS);
  const cancel = useCancelOperation();
  const resume = useResumeOperation();
  const abandon = useAbandonOperation();
  // The version an abandon was asked at, so one that moved on asks again.
  const [abandoning, setAbandoning] = useState<number | null>(null);

  const version = operation?.version;
  const sentNow = (action: typeof cancel) =>
    action.variables?.version === version &&
    (action.isPending || action.isSuccess);
  const { act, refused } = useOperationActions(operation);

  return {
    operation,
    steps: read.data?.steps ?? [],
    readError: read.error?.message ?? '',
    readAgain: () => void read.refetch(),
    // Until the operation is read again, one just acted on shows a state it has left.
    busy:
      !read.isFetchedAfterMount ||
      sentNow(cancel) ||
      sentNow(resume) ||
      sentNow(abandon),
    resuming: sentNow(resume),
    refused,
    confirmingAbandon: abandoning !== null && abandoning === version,
    askAbandon: () => setAbandoning(version ?? null),
    onCancel: (done: () => void) =>
      act('cancel', cancel, {
        onSuccess: done,
        onRefused: () => void read.refetch(),
      }),
    onResume: () => act('resume', resume),
    onAbandon: (done?: () => void) =>
      act('abandon', abandon, { onSuccess: done }),
  };
};

type Followed = ReturnType<typeof useBackupOperation>;

const isElevationBlocked = (operation: OmOperation) =>
  operation.status === 'failed' &&
  ELEVATION_ERROR_CODES.includes(operation.error_code ?? '');

const Elapsed = ({ since }: { since: string }) => {
  const now = useNow(true);
  return <> Running for {formatRunElapsed(since, null, now)}.</>;
};

/** How far an operation is: its check, its steps, its end, or why it failed and what to do about it. */
export const BackupOperationView = ({
  followed,
  clusterId,
  runningNote,
  succeededText,
  cancelledText,
  abandonedText,
}: {
  followed: Followed;
  clusterId: string;
  /** Said while its steps run. */
  runningNote: string;
  succeededText: string;
  cancelledText: string;
  abandonedText: string;
}) => {
  const { operation, steps } = followed;
  const readError = followed.readError && (
    <OmError
      placement="item"
      title="Could not read the operation"
      messages={followed.readError}
      action={
        <Button color="inherit" size="small" onClick={followed.readAgain}>
          Try again
        </Button>
      }
    />
  );
  if (!operation) {
    return (
      readError || (
        <Stack alignItems="center" sx={{ py: 3 }}>
          <CircularProgress aria-label="Reading the operation" />
        </Stack>
      )
    );
  }
  const { status } = operation;
  const checking = status === 'checking';
  const running = status === 'running' || status === 'queued';
  const elevationBlocked = isElevationBlocked(operation);
  const failure =
    status === 'failed' && !elevationBlocked
      ? backupFailure(operation, steps)
      : null;
  const nextStep = pbmStepRows(operation.kind, steps).find(
    (row) => latestStep(steps, row.step, null)?.status !== 'succeeded'
  )?.step;
  return (
    <Stack sx={{ gap: 1.5 }}>
      {readError}
      {status === 'succeeded' && (
        <Alert severity="success">{succeededText}</Alert>
      )}
      {status === 'cancelled' && <Alert severity="info">{cancelledText}</Alert>}
      {status === 'abandoned' && <Alert severity="info">{abandonedText}</Alert>}
      {failure && (
        <Alert severity={failure.severity} data-testid="om-backup-failure">
          {failure.text}
          <PbmFailureCause operation={operation} />
          <Typography variant="body2" sx={{ mt: 1 }}>
            {WAY_OUT_TEXT[wayOutOf(operation)]}
          </Typography>
        </Alert>
      )}
      {elevationBlocked && (
        <PbmElevationBlocked clusterId={clusterId} doing="runs" />
      )}
      {followed.confirmingAbandon && failure?.abandonWarning && (
        <Alert severity="warning">{failure.abandonWarning}</Alert>
      )}
      {followed.refused && (
        <OmError
          placement="item"
          title={`Could not ${followed.refused.verb} the operation`}
          messages={followed.refused.message}
        />
      )}
      {checking && (
        <Stack sx={{ gap: 1 }}>
          <Typography variant="body2">Checking the members…</Typography>
          <LinearProgress />
          {operation.waiting_detail && (
            <Alert severity="warning" data-testid="om-backup-waiting">
              {operation.waiting_detail}
            </Alert>
          )}
        </Stack>
      )}
      {running && (
        <Stack sx={{ gap: 0.5 }}>
          <Typography variant="body2">
            {nextStep ? `${PBM_STEP_LABEL[nextStep]}…` : 'Finishing…'}
            {operation.started_at && <Elapsed since={operation.started_at} />}
          </Typography>
          <Typography variant="body2" color="text.secondary">
            {runningNote}
          </Typography>
        </Stack>
      )}
      {!checking && (running || steps.length > 0) && (
        <PbmProgress
          clusterId={clusterId}
          operation={operation}
          steps={steps}
        />
      )}
    </Stack>
  );
};

/** What an admin can do to an operation: cancel its check, or resume, abandon or dismiss it once it failed. */
export const BackupOperationActions = ({
  followed,
  cancelLabel,
  onClose,
}: {
  followed: Followed;
  cancelLabel: string;
  onClose: () => void;
}) => {
  const { operation, busy, resuming } = followed;
  if (!operation) {
    return null;
  }
  // A running one cannot be cancelled.
  if (isOperationPending(operation)) {
    return (
      <Button disabled={busy} onClick={() => followed.onCancel(onClose)}>
        {cancelLabel}
      </Button>
    );
  }
  if (operation.status !== 'failed') {
    return null;
  }
  const wayOut = wayOutOf(operation);
  if (wayOut === 'dismiss') {
    return (
      <Button
        variant="contained"
        disabled={busy}
        onClick={() => followed.onAbandon(onClose)}
      >
        Dismiss
      </Button>
    );
  }
  const elevationBlocked = isElevationBlocked(operation);
  const resumeLabel = elevationBlocked ? 'Re-check' : 'Resume';
  const resumingLabel = elevationBlocked ? 'Re-checking…' : 'Resuming…';
  return (
    <>
      {wayOut === 'resume' && (
        <Button
          variant="contained"
          disabled={busy}
          onClick={followed.onResume}
          startIcon={
            resuming ? (
              <CircularProgress size={16} color="inherit" />
            ) : undefined
          }
        >
          {resuming ? resumingLabel : resumeLabel}
        </Button>
      )}
      {followed.confirmingAbandon ? (
        <Button
          variant="contained"
          color="error"
          disabled={busy}
          onClick={() => followed.onAbandon()}
        >
          Confirm abandon
        </Button>
      ) : (
        <Button color="error" disabled={busy} onClick={followed.askAbandon}>
          Abandon
        </Button>
      )}
    </>
  );
};

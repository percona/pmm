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

import { useEffect, useRef, useState } from 'react';
import {
  Alert,
  Button,
  Checkbox,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  LinearProgress,
  Stack,
  Typography,
} from '@mui/material';
import { OmError } from './OmError';
import {
  KeptStorageKeyText,
  RemovedStorageKeyText,
  StorageKeyResultText,
} from './ReleaseStorageKey';
import {
  isOperationBusy,
  useAbandonOperation,
  useCancelOperation,
  useConfirmOperation,
  useOmOperation,
  useRefreshAfterOperation,
  useReleasePlan,
  useReleaseReport,
  useResumeOperation,
  useTriggerRelease,
} from '../operationHooks';

/**
 * Releases a cluster and watches the operation: it asks first about a storage key PMM placed on the hosts, and otherwise
 * starts the check on opening; dismissing it cancels a release that does not run yet.
 */
export const ReleaseDialog = ({
  clusterId,
  clusterName,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  onClose: () => void;
}) => {
  const trigger = useTriggerRelease();
  const [operationId, setOperationId] = useState<string | null>(null);
  const [removeKey, setRemoveKey] = useState(true);
  const started = useRef(false);
  const plan = useReleasePlan(clusterId);

  const start = (keepStorageKey: boolean) => {
    started.current = true;
    trigger.mutate(
      { cluster_id: clusterId, keep_storage_key: keepStorageKey },
      { onSuccess: (response) => setOperationId(response.operation_id) }
    );
  };

  useEffect(() => {
    if (started.current || !plan.data) {
      return;
    }
    if (plan.data.operation_id) {
      started.current = true;
      setOperationId(plan.data.operation_id);
    } else if (!plan.data.storage_key) {
      start(false);
    }
    // It starts at most once per open; the mutation object is stable.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [plan.data]);

  const { data: opData } = useOmOperation(operationId);
  const operation = opData?.operation;
  useRefreshAfterOperation(operation);
  const confirm = useConfirmOperation();
  const cancel = useCancelOperation();
  const resume = useResumeOperation();
  const abandon = useAbandonOperation();
  const [confirmingAbandon, setConfirmingAbandon] = useState(false);

  const status = operation?.status;
  const awaiting = status === 'awaiting_confirmation';
  const running =
    status === 'running' || status === 'queued' || status === 'cancelling';
  const failed = status === 'failed';
  const cancelledUnstarted = status === 'cancelled' && !operation?.started_at;
  const waitingDetail =
    status === 'checking' ? operation?.waiting_detail : undefined;
  const terminal =
    status === 'succeeded' ||
    failed ||
    status === 'cancelled' ||
    status === 'rolled_back' ||
    status === 'abandoned';

  const {
    data: report,
    error: reportError,
    refetch: refetchReport,
  } = useReleaseReport(
    operationId,
    awaiting ||
      status === 'succeeded' ||
      failed ||
      cancelledUnstarted ||
      Boolean(waitingDetail),
    operation?.version,
    Boolean(waitingDetail)
  );
  const storageKey = plan.data?.storage_key ?? report?.storage_key;
  const choosing = !operationId && Boolean(storageKey) && !trigger.isPending;

  // Going back withdraws the waiting release, whose choice is fixed.
  const onBack = () => {
    if (!operation) {
      return;
    }
    cancel.mutate(
      { operationId: operation.id, version: operation.version },
      {
        onSuccess: () => {
          setRemoveKey(!report?.keep_storage_key);
          started.current = false;
          setOperationId(null);
          void plan.refetch();
        },
      }
    );
  };

  const dismiss = () => {
    // Cancel an operation still holding the cluster before it runs, so a dismissed trigger does
    // not block the next attempt; never cancel a running release or one already settled.
    if (operation && isOperationBusy(operation) && !running) {
      cancel.mutate(
        { operationId: operation.id, version: operation.version },
        { onSettled: onClose }
      );
      return;
    }
    onClose();
  };

  const onConfirm = () => {
    if (!operation) {
      return;
    }
    confirm.mutate({ operationId: operation.id, version: operation.version });
  };

  // Resume re-opens a failed release so the one short step runs again; the view tracks it onward.
  const onResume = () => {
    if (!operation) {
      return;
    }
    resume.mutate({ operationId: operation.id, version: operation.version });
  };

  // Abandon gives up a failed release, releasing its locks so the cluster can be released afresh.
  const onAbandon = () => {
    if (!operation) {
      return;
    }
    abandon.mutate({ operationId: operation.id, version: operation.version });
  };

  const busy =
    confirm.isPending ||
    cancel.isPending ||
    resume.isPending ||
    abandon.isPending;
  const title = `Stop managing ${clusterName ?? 'cluster'}`;

  return (
    <Dialog open onClose={dismiss} maxWidth="sm" fullWidth>
      <DialogTitle>{title}</DialogTitle>
      <DialogContent dividers>
        {trigger.isError && (
          <OmError
            placement="item"
            title="Could not start the release"
            messages={trigger.error.message}
          />
        )}

        {terminal && (
          <Alert
            severity={
              status === 'succeeded'
                ? 'success'
                : status === 'failed'
                  ? 'error'
                  : 'info'
            }
          >
            {status === 'succeeded'
              ? `${clusterName ?? 'The cluster'} is no longer managed. It keeps running and returns to monitored.`
              : failed
                ? operation?.error_detail
                  ? `The release did not finish. ${operation.error_detail}`
                  : 'The release did not finish. Its automation user may still be present. Resume to retry it, or abandon it.'
                : `The release is ${status?.replace('_', ' ')}.`}
            {(status === 'succeeded' || failed || cancelledUnstarted) &&
              report && (
                <StorageKeyResultText
                  report={report}
                  finished={status === 'succeeded'}
                  started={
                    status === 'succeeded' || Boolean(operation?.started_at)
                  }
                />
              )}
          </Alert>
        )}

        {failed && (resume.isError || abandon.isError) && (
          <OmError
            placement="item"
            title="Could not recover the release"
            messages={(resume.error ?? abandon.error)?.message ?? ''}
          />
        )}

        {running && (
          <Stack spacing={1}>
            <Typography variant="body2">Releasing…</Typography>
            <LinearProgress />
          </Stack>
        )}

        {plan.isError && !operationId && (
          <OmError
            placement="item"
            title="Could not read what this release has to do"
            messages={plan.error.message}
            action={
              <Button size="small" onClick={() => void plan.refetch()}>
                Try again
              </Button>
            }
          />
        )}

        {choosing && storageKey && (
          <Stack spacing={1.5}>
            <FormControlLabel
              control={
                <Checkbox
                  checked={removeKey}
                  onChange={(event) => setRemoveKey(event.target.checked)}
                />
              }
              label="Remove the storage key PMM placed on the hosts"
            />
            {removeKey ? (
              <RemovedStorageKeyText />
            ) : (
              <KeptStorageKeyText storageKey={storageKey} />
            )}
          </Stack>
        )}

        {!running &&
          !terminal &&
          !awaiting &&
          !choosing &&
          !plan.isError &&
          !trigger.isError && (
            <Stack alignItems="center" sx={{ py: 3 }}>
              <CircularProgress aria-label="Preparing the release" />
            </Stack>
          )}

        {waitingDetail && (
          <Alert severity="warning" data-testid="om-release-waiting">
            {waitingDetail}
            {Boolean(report?.unread_hosts?.length) && (
              <Typography variant="body2" sx={{ mt: 1 }}>
                PMM waits for {report?.unread_hosts?.join(', ')}.
              </Typography>
            )}
          </Alert>
        )}

        {awaiting && (
          <Stack spacing={1.5}>
            <Typography variant="body2">
              This stops PMM managing{' '}
              <strong>{clusterName ?? clusterId}</strong>. PMM drops the
              automation user it created and deletes the credentials it stored.
              The cluster keeps running and its data is unchanged; it returns to
              monitored.
            </Typography>
            {report?.storage_key && !report.keep_storage_key ? (
              <Alert severity="warning">
                <RemovedStorageKeyText hosts={report.storage_key.hosts} />
              </Alert>
            ) : (
              <Alert severity="info">
                The database is not restarted and its data is not changed.
              </Alert>
            )}
            {report?.storage_key && report.keep_storage_key && (
              <Alert severity="warning">
                <KeptStorageKeyText storageKey={report.storage_key} />
              </Alert>
            )}
            {reportError && (
              <OmError
                placement="item"
                title="Could not read what this release does"
                messages={reportError.message}
                action={
                  <Button size="small" onClick={() => void refetchReport()}>
                    Try again
                  </Button>
                }
              />
            )}
            {cancel.isError && (
              <OmError
                placement="item"
                title="Could not go back"
                messages={cancel.error.message}
              />
            )}
            {confirm.isError && (
              <OmError
                placement="item"
                title="Could not confirm"
                messages={confirm.error.message}
              />
            )}
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={dismiss} disabled={busy}>
          {terminal ? 'Close' : 'Cancel'}
        </Button>
        {choosing && (
          <Button variant="contained" onClick={() => start(!removeKey)}>
            Continue
          </Button>
        )}
        {awaiting && report?.storage_key && (
          <Button disabled={busy} onClick={onBack}>
            Back
          </Button>
        )}
        {awaiting && (
          <Button
            variant="contained"
            color="warning"
            disabled={busy || !report}
            onClick={onConfirm}
          >
            Stop managing
          </Button>
        )}
        {failed && (
          <>
            <Button
              variant="contained"
              disabled={busy}
              onClick={onResume}
              startIcon={
                resume.isPending ? (
                  <CircularProgress size={16} color="inherit" />
                ) : undefined
              }
            >
              {resume.isPending ? 'Resuming…' : 'Resume'}
            </Button>
            {confirmingAbandon ? (
              <Button
                variant="contained"
                color="error"
                disabled={busy}
                onClick={onAbandon}
              >
                {abandon.isPending ? 'Abandoning…' : 'Confirm abandon'}
              </Button>
            ) : (
              <Button
                color="error"
                disabled={busy}
                onClick={() => setConfirmingAbandon(true)}
              >
                Abandon
              </Button>
            )}
          </>
        )}
      </DialogActions>
    </Dialog>
  );
};

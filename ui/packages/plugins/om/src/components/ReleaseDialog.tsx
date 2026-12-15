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
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  LinearProgress,
  Stack,
  Typography,
} from '@mui/material';
import { OmError } from './OmError';
import {
  ElevationFix,
  ELEVATION_ERROR_CODES,
  needsElevationFix,
} from './ElevationFix';
import {
  isOperationBusy,
  useAbandonOperation,
  useCancelOperation,
  useConfirmOperation,
  useOmOperation,
  useRefreshAfterOperation,
  useResumeOperation,
  useTriggerRelease,
} from '../operationHooks';
import { useOmInventoryHosts } from '../inventoryHooks';

/**
 * The dialog that stops PMM managing a cluster and watches the release to a result.
 *
 * It follows the operation lifecycle rather than a one-shot call: opening it triggers the
 * release once (to `checking`), it polls to `awaiting_confirmation`, states what the release
 * removes, and a plain confirm releases it - there is no typed phrase, since the cluster keeps
 * running and nothing on the database is changed. Unlike an uninstall it watches the run here
 * rather than handing over: the one step (dropping PMM's automation user) is short. Dismissing
 * before it runs cancels the operation so it does not hold the cluster; dismissing a running one
 * leaves it alone.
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
  const triggered = useRef(false);

  useEffect(() => {
    if (triggered.current) {
      return;
    }
    triggered.current = true;
    trigger.mutate(clusterId, {
      onSuccess: (response) => setOperationId(response.operation_id),
    });
    // The trigger fires exactly once per open; the mutation object is stable.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [clusterId]);

  const { data: opData } = useOmOperation(operationId);
  const operation = opData?.operation;
  useRefreshAfterOperation(operation);
  const confirm = useConfirmOperation();
  const cancel = useCancelOperation();
  const resume = useResumeOperation();
  const abandon = useAbandonOperation();
  const [confirmingAbandon, setConfirmingAbandon] = useState(false);
  const [recheckBase, setRecheckBase] = useState<number | null>(null);
  const hosts = useOmInventoryHosts();

  const status = operation?.status;
  const awaiting = status === 'awaiting_confirmation';
  const running =
    status === 'running' || status === 'queued' || status === 'cancelling';
  const failed = status === 'failed';
  const terminal =
    status === 'succeeded' ||
    failed ||
    status === 'cancelled' ||
    status === 'rolled_back' ||
    status === 'abandoned';

  const elevationBlocked =
    failed && ELEVATION_ERROR_CODES.includes(operation?.error_code ?? '');

  // Best-effort from the inventory snapshot: the cluster's data-member hosts whose pmm-agent cannot elevate
  // to drop the automation user; an arbiter carries no such user and the PMM Server node is never managed.
  const blockedHosts = (hosts.data ?? []).filter(
    (host) =>
      !host.is_pmm_server_node &&
      needsElevationFix(host.agent_elevation) &&
      host.services.some((service) => service.om_cluster_id === clusterId)
  );

  // A re-check resumes the blocked release so it re-enters checking and re-measures elevation;
  // one progress state spans the resume and the slow scan it triggers.
  const rechecking = recheckBase !== null;
  useEffect(() => {
    if (recheckBase === null || !operation) {
      return;
    }
    const settled =
      awaiting ||
      running ||
      (terminal && (status !== 'failed' || operation.version > recheckBase));
    if (settled) {
      setRecheckBase(null);
    }
  }, [awaiting, running, terminal, status, operation, recheckBase]);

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

  // Re-check resumes an elevation-blocked release so its scan re-measures the members' agents.
  const onRecheck = () => {
    if (!operation) {
      return;
    }
    setRecheckBase(operation.version);
    resume.mutate(
      { operationId: operation.id, version: operation.version },
      { onError: () => setRecheckBase(null) }
    );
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

        {terminal && !elevationBlocked && (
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
                ? 'The release did not finish. Its automation user may still be present. Resume to retry it, or abandon it.'
                : `The release is ${status?.replace('_', ' ')}.`}
          </Alert>
        )}

        {failed && !elevationBlocked && (resume.isError || abandon.isError) && (
          <OmError
            placement="item"
            title="Could not recover the release"
            messages={(resume.error ?? abandon.error)?.message ?? ''}
          />
        )}

        {elevationBlocked && !rechecking && (
          <Stack spacing={1.5}>
            <Alert severity="warning">
              {blockedHosts.length > 0 ? (
                <>
                  PMM drops its automation user through each member&apos;s
                  pmm-agent, and{' '}
                  {blockedHosts.length === 1
                    ? 'one member runs'
                    : 'some members run'}{' '}
                  an agent that cannot become root. Grant it the sudo access
                  below, then re-check.
                </>
              ) : (
                <>
                  PMM drops its automation user through each member&apos;s
                  pmm-agent, and one runs an agent that cannot become root. Open
                  the member on the Nodes page to see what it needs, grant it,
                  then re-check.
                </>
              )}
            </Alert>
            {blockedHosts.map((host) => (
              <ElevationFix
                key={host.node_id}
                host={host.name}
                user={host.agent_user}
                elevation={host.agent_elevation}
              />
            ))}
            {resume.isError && (
              <OmError
                placement="item"
                title="Could not retry the release"
                messages={resume.error.message}
              />
            )}
          </Stack>
        )}

        {running && (
          <Stack spacing={1}>
            <Typography variant="body2">Releasing…</Typography>
            <LinearProgress />
          </Stack>
        )}

        {rechecking && (
          <Stack spacing={1}>
            <Typography variant="body2">
              Re-checking the members&apos; agents. This can take up to a
              minute.
            </Typography>
            <LinearProgress />
          </Stack>
        )}

        {!running && !terminal && !awaiting && !rechecking && (
          <Stack alignItems="center" sx={{ py: 3 }}>
            <CircularProgress aria-label="Preparing the release" />
          </Stack>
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
            <Alert severity="info">
              No member is restarted and nothing on the database is changed.
            </Alert>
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
        {awaiting && (
          <Button
            variant="contained"
            color="warning"
            disabled={busy}
            onClick={onConfirm}
          >
            Stop managing
          </Button>
        )}
        {(elevationBlocked || rechecking) && !awaiting && !running && (
          <Button
            variant="contained"
            disabled={rechecking || resume.isPending}
            onClick={onRecheck}
            startIcon={
              rechecking || resume.isPending ? (
                <CircularProgress size={16} color="inherit" />
              ) : undefined
            }
          >
            {rechecking || resume.isPending
              ? 'Re-checking…'
              : 'Re-check and retry'}
          </Button>
        )}
        {failed && !elevationBlocked && !rechecking && (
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

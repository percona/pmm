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
  useAbandonOperation,
  useOmOperation,
  useRefreshAfterOperation,
  useResumeOperation,
  useTriggerElevationFix,
} from '../operationHooks';
import { useOmInventoryHosts } from '../inventoryHooks';
import type { OmInventoryService } from '../types';

/** Whether a cluster service only votes, so a host that runs only it carries no agent to fix. */
const isArbiterService = (service: OmInventoryService): boolean =>
  (service.role ?? '').toUpperCase() === 'ARBITER';

/** The check-only dialog that verifies a managed cluster's member agents can become root, showing each blocked member's sudoers remediation and a Re-check. */
export const FixElevationDialog = ({
  clusterId,
  clusterName,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  onClose: () => void;
}) => {
  const trigger = useTriggerElevationFix();
  const [operationId, setOperationId] = useState<string | null>(null);
  const triggered = useRef(false);

  useEffect(() => {
    if (triggered.current) {
      return;
    }
    triggered.current = true;
    trigger.mutate(
      { cluster_id: clusterId },
      { onSuccess: (response) => setOperationId(response.operation_id) }
    );
    // The trigger fires exactly once per open; the mutation object is stable.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [clusterId]);

  const { data: opData } = useOmOperation(operationId);
  const operation = opData?.operation;
  useRefreshAfterOperation(operation);
  const resume = useResumeOperation();
  const abandon = useAbandonOperation();
  const [confirmingAbandon, setConfirmingAbandon] = useState(false);
  const [recheckBase, setRecheckBase] = useState<number | null>(null);
  const hosts = useOmInventoryHosts();

  const status = operation?.status;
  const running =
    status === 'running' ||
    status === 'queued' ||
    status === 'checking' ||
    status === 'cancelling';
  const failed = status === 'failed';
  const succeeded = status === 'succeeded';
  const terminal =
    succeeded ||
    failed ||
    status === 'cancelled' ||
    status === 'rolled_back' ||
    status === 'abandoned';

  const elevationBlocked =
    failed && ELEVATION_ERROR_CODES.includes(operation?.error_code ?? '');

  // The target hosts whose pmm-agent cannot elevate: a data member of this cluster (never the PMM
  // Server node, nor an arbiter, which carries no agent to fix).
  const blockedHosts = (hosts.data ?? []).filter(
    (host) =>
      !host.is_pmm_server_node &&
      needsElevationFix(host.agent_elevation) &&
      host.services.some(
        (service) =>
          service.om_cluster_id === clusterId && !isArbiterService(service)
      )
  );

  // A re-check resumes the blocked check so it re-enters checking and re-measures elevation; one
  // progress state spans the resume and the slow scan it triggers.
  const rechecking = recheckBase !== null;
  useEffect(() => {
    if (recheckBase === null || !operation) {
      return;
    }
    const settled =
      running ||
      (terminal && (status !== 'failed' || operation.version > recheckBase));
    if (settled) {
      setRecheckBase(null);
    }
  }, [running, terminal, status, operation, recheckBase]);

  // A dismissed check needs no cancel: it runs no step, holds only shared locks, and finishes on its own.
  const dismiss = onClose;

  // Re-check resumes an elevation-blocked check so its scan re-measures the members' agents.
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

  // Resume re-opens a failed check so it runs again; the view tracks it onward.
  const onResume = () => {
    if (!operation) {
      return;
    }
    resume.mutate({ operationId: operation.id, version: operation.version });
  };

  // Abandon gives up a failed check, releasing its locks.
  const onAbandon = () => {
    if (!operation) {
      return;
    }
    abandon.mutate({ operationId: operation.id, version: operation.version });
  };

  const busy = resume.isPending || abandon.isPending;
  const title = `Fix agent elevation on ${clusterName ?? 'cluster'}`;

  return (
    <Dialog open onClose={dismiss} maxWidth="sm" fullWidth>
      <DialogTitle>{title}</DialogTitle>
      <DialogContent dividers>
        {trigger.isError && (
          <OmError
            placement="item"
            title="Could not start the elevation check"
            messages={trigger.error.message}
          />
        )}

        {succeeded && (
          <Alert severity="success">
            Every member&apos;s pmm-agent can become root. Operations can manage{' '}
            {clusterName ?? 'this cluster'}.
          </Alert>
        )}

        {terminal && !succeeded && !elevationBlocked && (
          <Alert severity={failed ? 'error' : 'info'}>
            {failed
              ? 'The elevation check did not finish. Resume to run it again, or abandon it.'
              : `The check is ${status?.replace('_', ' ')}.`}
          </Alert>
        )}

        {failed && !elevationBlocked && (resume.isError || abandon.isError) && (
          <OmError
            placement="item"
            title="Could not recover the check"
            messages={(resume.error ?? abandon.error)?.message ?? ''}
          />
        )}

        {elevationBlocked && !rechecking && (
          <Stack spacing={1.5}>
            <Alert severity="warning">
              {blockedHosts.length > 0 ? (
                <>
                  Operations manages MongoDB through each member&apos;s
                  pmm-agent, and{' '}
                  {blockedHosts.length === 1
                    ? 'one member runs'
                    : 'some members run'}{' '}
                  an agent that cannot become root. Grant it the sudo access
                  below, then re-check.
                </>
              ) : (
                <>
                  Operations manages MongoDB through each member&apos;s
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
                title="Could not re-check"
                messages={resume.error.message}
              />
            )}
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

        {running && !rechecking && (
          <Stack spacing={1}>
            <Typography variant="body2">
              Checking the members&apos; agents…
            </Typography>
            <LinearProgress />
          </Stack>
        )}

        {!running && !terminal && !rechecking && (
          <Stack alignItems="center" sx={{ py: 3 }}>
            <CircularProgress aria-label="Preparing the elevation check" />
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={dismiss} disabled={busy}>
          {terminal ? 'Close' : 'Cancel'}
        </Button>
        {(elevationBlocked || rechecking) && !running && (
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
            {rechecking || resume.isPending ? 'Re-checking…' : 'Re-check'}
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

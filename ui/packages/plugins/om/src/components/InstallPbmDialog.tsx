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
import { ELEVATION_ERROR_CODES } from './ElevationFix';
import {
  PBM_AGENT_PRESENT,
  PbmAtRestWarning,
  PbmElevationBlocked,
  PbmFailureCause,
} from './PbmNotices';
import { PbmProgress } from './PbmProgress';
import { wayOutOf } from '../backups';
import {
  useAbandonOperation,
  useOmOperation,
  useResumeOperation,
  useTriggerInstallPbm,
} from '../operationHooks';
import { useOperationActions } from '../operationActions';
import {
  pbmByClusterId,
  unencryptedPbmMembers,
  useClusterPbmSummaries,
  useRefreshPbmAfterOperation,
} from '../pbmHooks';

/** The dialog that asks, then installs Percona Backup for MongoDB on a managed cluster and watches the install to a result. */
export const InstallPbmDialog = ({
  clusterId,
  clusterName,
  reopen = false,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  /** An install is already open for the cluster, so the dialog shows it rather than asking. */
  reopen?: boolean;
  onClose: () => void;
}) => {
  const trigger = useTriggerInstallPbm();
  const [operationId, setOperationId] = useState<string | null>(null);
  const triggered = useRef(false);

  const start = () => {
    if (triggered.current) {
      return;
    }
    triggered.current = true;
    trigger.mutate(
      { cluster_id: clusterId },
      {
        onSuccess: (response) => setOperationId(response.operation_id),
        onError: () => {
          triggered.current = false;
        },
      }
    );
  };

  useEffect(() => {
    if (reopen) {
      start();
    }
    // Reopening shows the open install once per open; the mutation object is stable.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [clusterId, reopen]);

  const { data: opData } = useOmOperation(operationId);
  const operation = opData?.operation;
  const steps = opData?.steps ?? [];
  useRefreshPbmAfterOperation(operation);
  const resume = useResumeOperation();
  const abandon = useAbandonOperation();
  const { act, refused } = useOperationActions(operation);
  const [confirmingAbandon, setConfirmingAbandon] = useState(false);
  const [recheckBase, setRecheckBase] = useState<number | null>(null);
  const summaries = useClusterPbmSummaries();

  const status = operation?.status;
  const checking = status === 'checking';
  const running =
    checking ||
    status === 'queued' ||
    status === 'running' ||
    status === 'cancelling';
  const failed = status === 'failed';
  const succeeded = status === 'succeeded';
  const terminal =
    succeeded ||
    failed ||
    status === 'cancelled' ||
    status === 'rolled_back' ||
    status === 'abandoned';
  const errorCode = operation?.error_code ?? '';
  const elevationBlocked = failed && ELEVATION_ERROR_CODES.includes(errorCode);
  const agentPresent = failed && errorCode === PBM_AGENT_PRESENT;
  const blocked = elevationBlocked || agentPresent;
  const abandonOnly =
    failed && !!operation && wayOutOf(operation) === 'abandon';

  // A re-check resumes the blocked install so its check runs again; one progress state spans the
  // resume and the scan it waits for.
  const rechecking = recheckBase !== null;
  useEffect(() => {
    if (recheckBase === null || !operation) {
      return;
    }
    if (running || (terminal && (!failed || operation.version > recheckBase))) {
      setRecheckBase(null);
    }
  }, [running, terminal, failed, operation, recheckBase]);

  const onRecheck = () => {
    if (!operation) {
      return;
    }
    setRecheckBase(operation.version);
    act('resume', resume, { onRefused: () => setRecheckBase(null) });
  };

  const onResume = () => act('resume', resume);

  const onAbandon = () => act('abandon', abandon);

  const summary = pbmByClusterId(summaries.data).get(clusterId);
  const atRest = succeeded ? unencryptedPbmMembers(summary) : [];
  const asking = !reopen && !operationId && !trigger.isPending;
  const busy = trigger.isPending || resume.isPending || abandon.isPending;
  const name = clusterName ?? 'this cluster';

  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>Install PBM on {clusterName ?? 'cluster'}</DialogTitle>
      <DialogContent dividers>
        {trigger.isError && (
          <OmError
            placement="item"
            title="Could not start the install"
            messages={trigger.error.message}
          />
        )}

        {asking && !trigger.isError && (
          <Stack spacing={1.5}>
            <Typography variant="body2">
              PMM installs Percona Backup for MongoDB on every data-bearing
              member of <strong>{name}</strong>: it creates the{' '}
              <code>om_pbm</code> database user with a password PMM generates,
              installs the release PMM ships, and starts pbm-agent on each
              member.
            </Typography>
            <Alert severity="info">
              It runs as root through each member&apos;s pmm-agent and checks
              first that every agent can become root and that no member already
              runs a backup agent. MongoDB is not restarted.
            </Alert>
          </Stack>
        )}

        {succeeded && (
          <Stack spacing={1.5}>
            <Alert severity="success">
              Percona Backup for MongoDB is installed on {name} and every agent
              reports healthy.
            </Alert>
            {summary?.configure?.state === 'pending_apply' && (
              <Typography variant="body2">
                Next, configure PBM: until then, it does not have this
                cluster&apos;s backup settings.
              </Typography>
            )}
            <PbmAtRestWarning members={atRest} />
          </Stack>
        )}

        {terminal && !succeeded && !blocked && (
          <Alert severity={failed ? 'error' : 'info'}>
            {failed
              ? abandonOnly
                ? 'The install did not finish and cannot be resumed.'
                : 'The install did not finish. Resume to run it again, or abandon it and uninstall PBM to remove what it put on the members.'
              : `The install is ${status?.replace('_', ' ')}.`}
            {failed && operation && <PbmFailureCause operation={operation} />}
          </Alert>
        )}

        {refused && (
          <OmError
            placement="item"
            title={`Could not ${refused.verb} the install`}
            messages={refused.message}
          />
        )}

        {elevationBlocked && !rechecking && (
          <PbmElevationBlocked clusterId={clusterId} />
        )}

        {agentPresent && !rechecking && (
          <Alert severity="warning">
            A member already runs a Percona Backup for MongoDB agent that PMM
            did not install. PMM installs it only where none runs: remove that
            agent, or keep managing backups of {name} outside PMM.
          </Alert>
        )}

        {rechecking && (
          <Stack spacing={1}>
            <Typography variant="body2">
              Re-checking the members. This can take up to a minute.
            </Typography>
            <LinearProgress />
          </Stack>
        )}

        {running && !rechecking && (
          <Stack spacing={1}>
            <Typography variant="body2">
              {checking
                ? 'Checking the members…'
                : 'Installing Percona Backup for MongoDB…'}
            </Typography>
            {checking && <LinearProgress />}
          </Stack>
        )}

        {operation &&
          !checking &&
          !rechecking &&
          (running || steps.length > 0) && (
            <PbmProgress
              clusterId={clusterId}
              operation={operation}
              steps={steps}
            />
          )}

        {!asking &&
          !running &&
          !terminal &&
          !rechecking &&
          !trigger.isError && (
            <Stack alignItems="center" sx={{ py: 3 }}>
              <CircularProgress aria-label="Preparing the install" />
            </Stack>
          )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={busy}>
          {terminal || running ? 'Close' : 'Cancel'}
        </Button>
        {asking && (
          <Button variant="contained" disabled={busy} onClick={start}>
            Install PBM
          </Button>
        )}
        {(blocked || rechecking) && !running && (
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
        {failed && !rechecking && (
          <>
            {!blocked && !abandonOnly && (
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
            )}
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

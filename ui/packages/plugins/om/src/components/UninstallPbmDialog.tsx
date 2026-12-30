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
import { PbmElevationBlocked, PbmFailureCause } from './PbmNotices';
import { PbmProgress } from './PbmProgress';
import {
  isOperationBusy,
  useAbandonOperation,
  useCancelOperation,
  useConfirmOperation,
  useOmOperation,
  useResumeOperation,
  useTriggerUninstallPbm,
} from '../operationHooks';
import { useOperationActions } from '../operationActions';
import { BACKUP_CREDENTIALS_KEY } from '../backupSettings';
import { useRefreshPbmAfterOperation } from '../pbmHooks';
import { useOmSettings } from '../settingsHooks';

/** The dialog that removes the Percona Backup for MongoDB PMM installed, once confirmed, and watches the removal to a result. */
export const UninstallPbmDialog = ({
  clusterId,
  clusterName,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  onClose: () => void;
}) => {
  const trigger = useTriggerUninstallPbm();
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

  const { data: opData, refetch } = useOmOperation(operationId);
  const operation = opData?.operation;
  const steps = opData?.steps ?? [];
  useRefreshPbmAfterOperation(operation);
  const settings = useOmSettings({ cluster_id: clusterId });
  const ownKey = settings.data?.some(
    (setting) =>
      setting.key === BACKUP_CREDENTIALS_KEY &&
      setting.source === 'OM_SETTING_SOURCE_CLUSTER' &&
      setting.is_set
  );
  const confirm = useConfirmOperation();
  const cancel = useCancelOperation();
  const resume = useResumeOperation();
  const abandon = useAbandonOperation();
  const { act, refused } = useOperationActions(operation);
  const [confirmingAbandon, setConfirmingAbandon] = useState(false);
  const [recheckBase, setRecheckBase] = useState<number | null>(null);

  const status = operation?.status;
  const awaiting = status === 'awaiting_confirmation';
  const checking = status === 'checking';
  const running =
    status === 'running' || status === 'queued' || status === 'cancelling';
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

  const rechecking = recheckBase !== null;
  useEffect(() => {
    if (recheckBase === null || !operation) {
      return;
    }
    const moved = checking || awaiting || running;
    if (moved || (terminal && (!failed || operation.version > recheckBase))) {
      setRecheckBase(null);
    }
  }, [checking, awaiting, running, terminal, failed, operation, recheckBase]);

  const cancelRefused = refused?.verb === 'cancel';

  // Cancel an uninstall that has not started, and stay open once when that is refused, to show it still holds the cluster.
  const dismiss = () => {
    if (operation && isOperationBusy(operation) && !running && !cancelRefused) {
      act('cancel', cancel, {
        onSuccess: onClose,
        onRefused: () => void refetch(),
      });
      return;
    }
    onClose();
  };

  // A refusal can mean the operation moved on, and it is not polled while it waits for a confirm.
  const onConfirm = () =>
    act('confirm', confirm, { onRefused: () => void refetch() });

  const onRecheck = () => {
    if (!operation) {
      return;
    }
    setRecheckBase(operation.version);
    act('resume', resume, { onRefused: () => setRecheckBase(null) });
  };

  const onResume = () => act('resume', resume);

  const onAbandon = () => act('abandon', abandon);

  const busy =
    confirm.isPending ||
    cancel.isPending ||
    resume.isPending ||
    abandon.isPending;
  const name = clusterName ?? 'this cluster';

  return (
    <Dialog open onClose={dismiss} maxWidth="sm" fullWidth>
      <DialogTitle>Uninstall PBM from {clusterName ?? 'cluster'}</DialogTitle>
      <DialogContent dividers>
        {trigger.isError && (
          <OmError
            placement="item"
            title="Could not start the uninstall"
            messages={trigger.error.message}
          />
        )}

        {succeeded && (
          <Alert severity="success">
            Percona Backup for MongoDB is removed from {name}.
          </Alert>
        )}

        {terminal && !succeeded && !elevationBlocked && (
          <Alert severity={failed ? 'error' : 'info'}>
            {failed
              ? 'The uninstall did not finish. Resume to run it again, or abandon it.'
              : `The uninstall is ${status?.replace('_', ' ')}.`}
            {failed && operation && <PbmFailureCause operation={operation} />}
          </Alert>
        )}

        {elevationBlocked && !rechecking && (
          <PbmElevationBlocked clusterId={clusterId} />
        )}

        {rechecking && (
          <Stack spacing={1}>
            <Typography variant="body2">
              Re-checking the members. This can take up to a minute.
            </Typography>
            <LinearProgress />
          </Stack>
        )}

        {(checking || running) && !rechecking && (
          <Stack spacing={1}>
            <Typography variant="body2">
              {checking
                ? 'Checking the members…'
                : 'Removing Percona Backup for MongoDB…'}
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

        {!checking &&
          !running &&
          !terminal &&
          !awaiting &&
          !rechecking &&
          !trigger.isError && (
            <Stack alignItems="center" sx={{ py: 3 }}>
              <CircularProgress aria-label="Preparing the uninstall" />
            </Stack>
          )}

        {awaiting && (
          <Stack spacing={1.5}>
            <Typography variant="body2">
              This removes the Percona Backup for MongoDB that PMM installed on{' '}
              <strong>{name}</strong>: it stops pbm-agent and removes it, its
              connection file and the package from each member, then drops the{' '}
              <code>om_pbm</code> database user.
            </Typography>
            <Alert severity="warning">
              Without it, {name} cannot be backed up or restored until PBM is
              installed again. Backups already in storage are not deleted.
            </Alert>
            <Alert severity="warning">
              PMM also removes storage keys and encryption keys from PBM's
              records in this cluster's database, including keys that you set
              yourself. If you encrypt backups with your own key, save it first:
              those backups cannot be read without it.
            </Alert>
            {(ownKey || settings.isError) && (
              <Alert severity="warning">
                {ownKey
                  ? 'PMM also deletes the storage key typed for this cluster. Type it again before you back up this cluster with PMM.'
                  : 'If a storage key was typed for this cluster, PMM also deletes it.'}
              </Alert>
            )}
          </Stack>
        )}
        {refused && (
          <OmError
            placement="item"
            title={`Could not ${refused.verb} the uninstall`}
            messages={refused.message}
          />
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={dismiss} disabled={busy}>
          {terminal || cancelRefused ? 'Close' : 'Cancel'}
        </Button>
        {awaiting && (
          <Button
            variant="contained"
            color="error"
            disabled={busy || settings.isLoading}
            onClick={onConfirm}
          >
            Uninstall PBM
          </Button>
        )}
        {(elevationBlocked || rechecking) && (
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
            {!elevationBlocked && (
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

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
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  Typography,
} from '@mui/material';
import { useQueryClient, type UseQueryResult } from '@tanstack/react-query';
import { useAuth } from '@pmm-extensions/api';
import { OmError } from './OmError';
import { ELEVATION_ERROR_CODES } from './ElevationFix';
import { PbmElevationBlocked, PbmFailureCause } from './PbmNotices';
import { PbmProgress, pbmStepRows } from './PbmProgress';
import { latestStep } from './OperationStepMatrix';
import {
  isOperationBusy,
  isOperationTerminal,
  useAbandonOperation,
  useBackupConfigurePlan,
  useCancelOperation,
  useConfirmOperation,
  useOmOperation,
  useResumeOperation,
  useTriggerConfigurePbm,
} from '../operationHooks';
import { useOperationActions } from '../operationActions';
import {
  PBM_REASON_MEMBERS_UNREAD,
  pbmConfigureAbandonOnly,
} from '../constants';
import {
  PBM_KEY,
  pbmByClusterId,
  useClusterPbmSummaries,
  useRefreshPbmAfterOperation,
} from '../pbmHooks';
import { useInvalidateSettings } from '../settingsHooks';
import type { OmBackupConfigureChange, OmBackupConfigurePlan } from '../types';

/** What each PBM key PMM writes means, keyed by the key's dotted path. */
const PBM_KEY_LABEL: Record<string, string> = {
  'storage.type': 'Storage type',
  'storage.s3.region': 'Region',
  'storage.s3.bucket': 'Bucket',
  'storage.s3.prefix': 'Prefix',
  'storage.s3.endpointUrl': 'Endpoint',
  'storage.s3.forcePathStyle': 'Path-style addressing',
  'storage.s3.credentials.access-key-id': 'Access key ID',
  'storage.s3.credentials.secret-access-key': 'Secret access key',
  'storage.filesystem.path': 'Path',
  'pitr.enabled': 'Point-in-time recovery',
  'backup.oplogSpanMin': 'Oplog span (minutes)',
};

const SECRET_STATE_LABEL: Record<string, string> = {
  set: 'Set',
  changed: 'Changed',
  unchanged: 'Unchanged',
  removed: 'Removed',
};

const STALE_TEXT =
  'The backup settings changed since this was proposed. Cancel it, then configure PBM again.';

/** Who cancels a configure left awaiting approval past its window. */
const APPROVAL_WINDOW = 'approval_window';

const CURRENT_UNKNOWN_TEXT =
  'PMM does not know which settings PBM has now, as an earlier change that did not finish may have reached it.';

const CONFIGURE_FAILED_TEXT = 'Configuring PBM did not finish.';

/** Said of a configure that failed before any apply was sent, so PBM keeps the configuration it had. */
const UNCHANGED_FAILED_TEXT =
  "Configuring PBM did not finish, and PBM's configuration on this cluster was not changed.";

const RESUME_TEXT = 'Resume to run it again.';

/** Said of a configure whose reason rules out a resume. */
const ABANDON_TEXT = 'Abandon this operation, then configure PBM again.';

/** Said only of a configure that failed after its approval, which started it. */
const APPROVED_FAILED_TEXT =
  'If the backup settings changed after this was approved, abandon this operation, then configure PBM again.';

/** A storage key's row, judged by its path too, so a value sent with one is never shown. */
const isSecretChange = (change: OmBackupConfigureChange) =>
  change.secret_state !== '' || change.path.includes('.credentials.');

/** A key's JSON value as plain text; an empty value reads as the given word. */
const planValue = (json: string, empty: string): string => {
  if (json === '') {
    return empty;
  }
  try {
    const value: unknown = JSON.parse(json);
    return typeof value === 'string' ? value : JSON.stringify(value);
  } catch {
    return json;
  }
};

/** The storage keys' rows: one "Storage keys" row when they all change alike, else one per key. */
const secretRows = (changes: OmBackupConfigureChange[]) => {
  const states = new Set(changes.map((change) => change.secret_state));
  if (states.size === 1) {
    return [{ label: 'Storage keys', state: changes[0].secret_state }];
  }
  return changes.map((change) => ({
    label: PBM_KEY_LABEL[change.path] ?? change.path,
    state: change.secret_state,
  }));
};

/** Whether a storage key is set now, by how the configure changes it. */
const SECRET_BEFORE_LABEL: Record<string, string> = {
  set: 'Not set',
  changed: 'Set',
  unchanged: 'Set',
  removed: 'Set',
};

/** Each PBM key a configure changes, Now and After; a storage key shows only whether it is set, changed, unchanged or removed. */
const BackupConfigureDiff = ({ plan }: { plan: OmBackupConfigurePlan }) => {
  const changes = plan.changes ?? [];
  const plain = changes.filter((change) => !isSecretChange(change));
  const secrets = changes.filter(isSecretChange);
  if (
    plain.length === 0 &&
    secrets.every((change) => change.secret_state === 'unchanged')
  ) {
    return (
      <Typography variant="body2" data-testid="om-pbm-configure-no-change">
        PBM&apos;s configuration stays the same.
      </Typography>
    );
  }
  return (
    <Table size="small" data-testid="om-pbm-configure-diff">
      <TableHead>
        <TableRow>
          <TableCell>Setting</TableCell>
          <TableCell>Now</TableCell>
          <TableCell>After</TableCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {plain.map((change) => (
          <TableRow key={change.path}>
            <TableCell title={change.path}>
              {PBM_KEY_LABEL[change.path] ?? change.path}
            </TableCell>
            <TableCell>
              {plan.current_unknown
                ? 'Not known'
                : planValue(change.old_value, 'Not set')}
            </TableCell>
            <TableCell>{planValue(change.new_value, 'Removed')}</TableCell>
          </TableRow>
        ))}
        {secrets.length > 0 &&
          secretRows(secrets).map((row) => (
            <TableRow key={row.label}>
              <TableCell>{row.label}</TableCell>
              <TableCell>
                {plan.current_unknown
                  ? 'Not known'
                  : (SECRET_BEFORE_LABEL[row.state] ?? 'Not known')}
              </TableCell>
              <TableCell>
                {SECRET_STATE_LABEL[row.state] ?? 'Changed'}
              </TableCell>
            </TableRow>
          ))}
      </TableBody>
    </Table>
  );
};

/** An admin's review of a configure awaiting approval: the diff, what applying it does, and whether it went stale. */
const ConfigurePlanReview = ({
  plan,
  name,
}: {
  plan: UseQueryResult<OmBackupConfigurePlan>;
  name: string;
}) => {
  if (plan.isPending) {
    return (
      <Stack alignItems="center" sx={{ py: 2 }}>
        <CircularProgress aria-label="Reading the change" />
      </Stack>
    );
  }
  if (plan.isError) {
    return (
      <OmError
        placement="item"
        title="Could not read the change"
        messages={plan.error.message}
      />
    );
  }
  return (
    <Stack sx={{ gap: 1.5 }}>
      <Typography variant="body2">
        Once you approve it, PMM applies this configuration to Percona Backup
        for MongoDB on <strong>{name}</strong>. Until then, nothing changes.
      </Typography>
      {plan.data.stale && <Alert severity="warning">{STALE_TEXT}</Alert>}
      {plan.data.current_unknown && (
        <Alert severity="warning">{CURRENT_UNKNOWN_TEXT}</Alert>
      )}
      {!plan.data.configured_before && !plan.data.current_unknown && (
        <Typography variant="body2" color="text.secondary">
          PMM has not configured PBM on this cluster before.
        </Typography>
      )}
      <BackupConfigureDiff plan={plan.data} />
      {(plan.data.impact ?? []).length > 0 && (
        <Alert severity="info">
          <Stack sx={{ gap: 0.75 }} data-testid="om-pbm-configure-impact">
            {(plan.data.impact ?? []).map((line) => (
              <Typography key={line} variant="body2">
                {line}
              </Typography>
            ))}
          </Stack>
        </Alert>
      )}
      {plan.data.pbm_version && (
        <Typography variant="caption" color="text.secondary">
          Built for PBM {plan.data.pbm_version}.
        </Typography>
      )}
    </Stack>
  );
};

/** A configure's step grid and failure cause, read only, for a cluster's backup settings. */
export const ConfigurePbmProgress = ({
  clusterId,
  operationId,
}: {
  clusterId: string;
  operationId: string;
}) => {
  const { data } = useOmOperation(operationId);
  if (!data) {
    return null;
  }
  return (
    <Stack sx={{ gap: 1 }}>
      {data.operation.status === 'failed' && (
        <PbmFailureCause operation={data.operation} />
      )}
      {data.steps.length > 0 && (
        <PbmProgress
          clusterId={clusterId}
          operation={data.operation}
          steps={data.steps}
        />
      )}
    </Stack>
  );
};

/**
 * The dialog that applies a managed cluster's backup settings to the PBM PMM installed: it shows the open configure
 * given, else starts one, then shows the change for approval and follows it to a result.
 */
export const ConfigurePbmDialog = ({
  clusterId,
  clusterName,
  operationId: openId = null,
  cleanUpStorageKeys = false,
  onClose,
  onCancelled = onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  /** The configure to show; none starts one. */
  operationId?: string | null;
  /** Whether the configure it starts only removes what an earlier change of the storage key left. */
  cleanUpStorageKeys?: boolean;
  onClose: () => void;
  /** Called once a configure that had not started is cancelled. */
  onCancelled?: () => void;
}) => {
  const { isAdmin, canMutate } = useAuth();
  const queryClient = useQueryClient();
  const invalidateSettings = useInvalidateSettings();
  const trigger = useTriggerConfigurePbm();
  const [operationId, setOperationId] = useState<string | null>(openId);
  const triggered = useRef(false);

  useEffect(() => {
    if (openId || triggered.current) {
      return;
    }
    triggered.current = true;
    trigger.mutate(
      { clusterId, cleanUpStorageKeys },
      { onSuccess: (response) => setOperationId(response.operation_id) }
    );
    // The trigger fires at most once per open; the mutation object is stable.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [clusterId, openId]);

  // Polled while it awaits approval too, so a confirm or cancel sent elsewhere shows here.
  const { data: opData, refetch: refetchOperation } = useOmOperation(
    operationId,
    { pollAwaiting: true }
  );
  const operation = opData?.operation;
  const steps = opData?.steps ?? [];
  useRefreshPbmAfterOperation(operation);
  const confirm = useConfirmOperation();
  const cancel = useCancelOperation();
  const resume = useResumeOperation();
  const abandon = useAbandonOperation();
  const { act, refused } = useOperationActions(operation);
  const [confirmingAbandon, setConfirmingAbandon] = useState(false);
  const [recheckBase, setRecheckBase] = useState<number | null>(null);
  // A refused approval may have moved the operation on: no approve or cancel until it and its plan are read again.
  const [rereading, setRereading] = useState(false);

  const status = operation?.status;
  const awaiting = status === 'awaiting_confirmation';
  const checking = status === 'checking';
  const running =
    status === 'running' || status === 'queued' || status === 'cancelling';
  const failed = status === 'failed';
  const succeeded = status === 'succeeded';
  const terminal = operation ? isOperationTerminal(operation) : false;
  const elevationBlocked =
    failed && ELEVATION_ERROR_CODES.includes(operation?.error_code ?? '');
  // A planned apply was reopened, not sent; any other apply row may have reached PBM.
  const applySent = steps.some(
    (step) => step.step === 'pbm_config_apply' && step.status !== 'planned'
  );
  // While it runs, the first step its latest attempt has not done runs now or next, a resume's too.
  const nextStep =
    running && operation
      ? pbmStepRows(operation.kind, steps).find(
          (row) => latestStep(steps, row.step, null)?.status !== 'succeeded'
        )?.step
      : undefined;
  const fsChecking = nextStep === 'pbm_fs_check';
  const plan = useBackupConfigurePlan(
    operationId,
    isAdmin && awaiting,
    operation?.version
  );
  const summaries = useClusterPbmSummaries();
  // Whether a resume can clear a failure is known only from summaries read after it.
  const failure =
    failed && operation ? `${operation.id}:${operation.version}` : null;
  const [seen, setSeen] = useState<{ failure: string | null; at: number }>({
    failure: null,
    at: 0,
  });
  useEffect(() => {
    setSeen({ failure, at: Date.now() });
  }, [failure]);
  const configure = pbmByClusterId(summaries.data).get(clusterId)?.configure;
  const showsFailure =
    configure?.operation_id === operation?.id && configure?.state === 'failed';
  // Summaries that show this failure tell its reason; when the cluster's cannot be read, a resume is offered without it.
  const causeRead =
    failure !== null &&
    seen.failure === failure &&
    (((showsFailure || !configure) && summaries.dataUpdatedAt >= seen.at) ||
      (summaries.errorUpdatedAt >= seen.at &&
        summaries.errorUpdatedAt > summaries.dataUpdatedAt));
  // A summary read after the failure that does not show it means the operation moved on: read it again, once per summary.
  const movedOnAt =
    failure !== null &&
    seen.failure === failure &&
    configure &&
    !showsFailure &&
    summaries.dataUpdatedAt >= seen.at
      ? summaries.dataUpdatedAt
      : null;
  useEffect(() => {
    if (movedOnAt !== null) {
      void refetchOperation();
    }
  }, [movedOnAt, refetchOperation]);
  // The members the applied configure has not read, as the server names them.
  const unread =
    operation &&
    configure?.operation_id === operation.id &&
    configure.reason === PBM_REASON_MEMBERS_UNREAD
      ? configure.detail
      : '';
  const abandonOnly =
    causeRead && showsFailure && pbmConfigureAbandonOnly(configure.reason);
  const approvable =
    !rereading && plan.isSuccess && !plan.isPlaceholderData && !plan.data.stale;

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

  const pending =
    canMutate &&
    operation !== undefined &&
    isOperationBusy(operation) &&
    !running;

  const onCancelChange = () =>
    act('cancel', cancel, {
      onSuccess: onCancelled,
      onRefused: () => void refetchOperation(),
    });

  const onConfirm = () =>
    act('confirm', confirm, {
      onSuccess: () => {
        invalidateSettings();
        queryClient.invalidateQueries({ queryKey: PBM_KEY });
      },
      // A refusal can mean the settings changed or the operation went back to checking.
      onRefused: () => {
        setRereading(true);
        void Promise.allSettled([refetchOperation(), plan.refetch()]).then(() =>
          setRereading(false)
        );
      },
    });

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
    trigger.isPending ||
    confirm.isPending ||
    cancel.isPending ||
    resume.isPending ||
    abandon.isPending;
  const name = clusterName ?? 'this cluster';

  const resumable = causeRead && !abandonOnly;
  let endText = [
    applySent ? CONFIGURE_FAILED_TEXT : UNCHANGED_FAILED_TEXT,
    abandonOnly && ABANDON_TEXT,
    resumable && RESUME_TEXT,
    resumable && operation?.started_at && APPROVED_FAILED_TEXT,
  ]
    .filter(Boolean)
    .join(' ');
  if (status === 'abandoned') {
    endText =
      "The operation is abandoned. Configure PBM again to apply the cluster's backup settings.";
  } else if (operation?.cancelled_by === APPROVAL_WINDOW) {
    endText = 'The change expired while waiting for approval.';
  } else if (!failed) {
    endText = `The change is ${status?.replace('_', ' ')}.`;
  }

  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>Configure PBM on {clusterName ?? 'cluster'}</DialogTitle>
      <DialogContent dividers>
        <Stack sx={{ gap: 1.5 }}>
          {trigger.isError && (
            <OmError
              placement="item"
              title="Could not start configuring PBM"
              messages={trigger.error.message}
            />
          )}

          {succeeded && (
            <Alert severity="success">
              PBM on {name} now uses this storage.
              {unread && configure?.state === 'applied' && (
                <Typography
                  variant="body2"
                  sx={{ mt: 0.5 }}
                  data-testid="om-pbm-configure-unread"
                >
                  {unread}
                </Typography>
              )}
            </Alert>
          )}

          {terminal && !succeeded && !elevationBlocked && (
            <Alert severity={failed ? 'error' : 'info'}>
              {endText}
              {failed && operation && <PbmFailureCause operation={operation} />}
            </Alert>
          )}

          {elevationBlocked && !rechecking && (
            <PbmElevationBlocked clusterId={clusterId} doing="configures" />
          )}

          {rechecking && (
            <Stack sx={{ gap: 1 }}>
              <Typography variant="body2">
                Re-checking the members. This can take up to a minute.
              </Typography>
              <LinearProgress />
            </Stack>
          )}

          {(checking || running) && !rechecking && (
            <Stack sx={{ gap: 1 }}>
              <Typography variant="body2">
                {checking
                  ? 'Checking the members…'
                  : fsChecking
                    ? 'Checking that every member shares the storage directory. This can take a minute or more.'
                    : nextStep === 'pbm_verify'
                      ? 'Checking that every backup agent reports…'
                      : 'Applying the configuration…'}
              </Typography>
              {(checking || fsChecking) && <LinearProgress />}
              {operation?.waiting_detail && (
                <Alert
                  severity="warning"
                  data-testid="om-pbm-configure-waiting"
                >
                  {operation.waiting_detail}
                </Alert>
              )}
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

          {!operation && !trigger.isError && (
            <Stack alignItems="center" sx={{ py: 3 }}>
              <CircularProgress aria-label="Preparing the configure" />
            </Stack>
          )}

          {awaiting && isAdmin && (
            <ConfigurePlanReview plan={plan} name={name} />
          )}
          {/* A stale plan already says why the approval was refused. */}
          {refused &&
            !(
              refused.verb === 'confirm' &&
              awaiting &&
              plan.isSuccess &&
              plan.data.stale
            ) && (
              <OmError
                placement="item"
                title={`Could not ${
                  refused.verb === 'confirm' ? 'approve' : refused.verb
                } the change`}
                messages={refused.message}
              />
            )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Close</Button>
        {pending && (
          <Button disabled={busy || rereading} onClick={onCancelChange}>
            {cancel.isPending ? 'Cancelling…' : 'Cancel change'}
          </Button>
        )}
        {awaiting && canMutate && (
          <Button
            variant="contained"
            disabled={busy || !approvable}
            onClick={onConfirm}
            startIcon={
              confirm.isPending ? (
                <CircularProgress size={16} color="inherit" />
              ) : undefined
            }
          >
            {confirm.isPending ? 'Approving…' : 'Approve and apply'}
          </Button>
        )}
        {canMutate && (elevationBlocked || rechecking) && (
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
        {canMutate && failed && !rechecking && (
          <>
            {!elevationBlocked && !abandonOnly && (
              <Button
                variant="contained"
                disabled={busy || !causeRead}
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

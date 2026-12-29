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

import { useEffect, useState, type ReactNode } from 'react';
import {
  Alert,
  Box,
  Button,
  Checkbox,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  LinearProgress,
  MenuItem,
  Stack,
  Tooltip,
  Typography,
} from '@mui/material';
import { useAuth } from '@pmm-extensions/api';
import { AbandonRestore } from './AbandonRestore';
import { AllowWritesDialog } from './AllowWritesDialog';
import { BackupScheduleHold } from './BackupScheduleHold';
import { ConfirmPhraseField } from './ConfirmPhraseField';
import { OmError } from './OmError';
import { PbmFailureCause } from './PbmNotices';
import { PbmProgress } from './PbmProgress';
import {
  RestoreAbandoned,
  RestoreDone,
  RestoreFailure,
  RestoreRunning,
} from './RestoreFollow';
import {
  RestoreClients,
  RestoreDatabases,
  RestoreFindings,
  RestorePart,
  RestoreReport,
  RestoreRisks,
} from './RestoreReport';
import { RowOverflowMenu } from './RowOverflowMenu';
import { OmApiError } from '../api';
import { useClusterBackups } from '../backupHooks';
import { ALLOW_WRITES, RESTORE_RUN, openPbmOperation } from '../backups';
import { exactTime } from '../format';
import {
  isOperationProgressing,
  useOmOperation,
  useOmOperations,
} from '../operationHooks';
import { NO_POLICY } from '../backupSchedule';
import { pbmByClusterId, useClusterPbmSummaries } from '../pbmHooks';
import {
  useBackupRisks,
  useCheckRestore,
  useRestoreOperation,
  useRestoreReport,
  useRunRestore,
} from '../restoreHooks';
import {
  blocksWrites,
  clientsRead,
  isCheckTooOld,
  isRiskFinding,
  partlyRestoredOf,
  partlyRestoredText,
  repairedAfter,
  restoreOutcome,
  restorePoint,
  type RestoreActionName,
  type RestoreOutcome,
} from '../restores';
import { useNow } from '../useNow';
import type {
  OmBackup,
  OmOperation,
  OmRestore,
  OmRestoreReport,
} from '../types';

const TOO_OLD = 'This check is older than an hour. Check again.';

/** Who cancels a restore that nobody confirmed in time. */
const APPROVAL_WINDOW = 'approval_window';

const ADMIN_ONLY_TEXT =
  'Only admins see which databases, users and applications a restore concerns.';

const Reading = ({ what }: { what: string }) => (
  <Stack alignItems="center" sx={{ py: 3 }}>
    <CircularProgress aria-label={what} />
  </Stack>
);

const TryAgain = ({ onClick }: { onClick: () => void }) => (
  <Button color="inherit" size="small" onClick={onClick}>
    Try again
  </Button>
);

const RestoreShell = ({
  clusterName,
  from,
  endedAt = '',
  onClose,
  actions,
  children,
}: {
  clusterName: string | null;
  /** The backup it is from, where it is known. */
  from: string;
  /** When it ended, once it has. */
  endedAt?: string;
  onClose: () => void;
  actions: ReactNode;
  children: ReactNode;
}) => (
  <Dialog open onClose={onClose} maxWidth="md" fullWidth>
    <DialogTitle>Restore {clusterName ?? 'cluster'}</DialogTitle>
    <DialogContent dividers>
      <Stack sx={{ gap: 2 }}>
        {from && (
          <Typography variant="body2">From the backup of {from}</Typography>
        )}
        {endedAt && (
          <Typography variant="body2">The restore ended {endedAt}</Typography>
        )}
        {children}
      </Stack>
    </DialogContent>
    <DialogActions>
      <Button onClick={onClose}>Close</Button>
      {actions}
    </DialogActions>
  </Dialog>
);

const fromText = (point: string, name: string): string =>
  point && name && point !== name ? `${point} (${name})` : point || name;

/** Starts a restore from a report until the report is too old for one. */
const ContinueButton = ({
  report,
  pending,
  onContinue,
}: {
  report: OmRestoreReport;
  pending: boolean;
  onContinue: () => void;
}) => {
  const tooOld = isCheckTooOld(report, useNow(true));
  return (
    <>
      {tooOld && (
        <Typography
          id="om-restore-too-old"
          variant="body2"
          color="text.secondary"
        >
          {TOO_OLD}
        </Typography>
      )}
      <Button
        variant="contained"
        disabled={tooOld || pending}
        aria-describedby={tooOld ? 'om-restore-too-old' : undefined}
        onClick={onContinue}
      >
        {pending ? 'Continuing…' : 'Continue'}
      </Button>
    </>
  );
};

/** Checks what a restore of a backup would change, shows the report, and hands over to the restore it starts. */
const RestoreCheckDialog = ({
  clusterId,
  clusterName,
  backup,
  checkId: openId,
  onStarted,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  backup: OmBackup | null;
  checkId: string | null;
  onStarted: (operationId: string) => void;
  onClose: () => void;
}) => {
  const [checkId, setCheckId] = useState(openId);
  const trigger = useCheckRestore();
  const start = useRunRestore();
  const read = useOmOperation(checkId);
  const operation = read.data?.operation;
  const done = operation?.status === 'succeeded';
  const report = useRestoreReport(done ? checkId : null);
  const backupId = backup?.backup_id ?? report.data?.backup_id;

  const check = (id: string) =>
    trigger.mutate(id, {
      onSuccess: (response) => {
        start.reset();
        setCheckId(response.operation_id);
      },
    });

  useEffect(() => {
    if (!backup || openId) {
      return undefined;
    }
    // Strict mode mounts twice, and a mutation sent by the first mount never answers the second.
    const timer = setTimeout(() => check(backup.backup_id));
    return () => clearTimeout(timer);
    // The check starts once for each opening of the dialog.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const checking =
    trigger.isPending ||
    (trigger.isIdle && !checkId) ||
    (!!operation && isOperationProgressing(operation));
  const failed = !!operation && !checking && !done;
  const shown = !checking && done ? report.data : undefined;

  return (
    <RestoreShell
      clusterName={clusterName}
      from={fromText(
        exactTime(shown?.restore_to ?? backup?.restore_to),
        shown?.backup_name ?? backup?.name ?? ''
      )}
      onClose={onClose}
      actions={
        <>
          {backupId && !checking && (
            <Button onClick={() => check(backupId)}>Check again</Button>
          )}
          {shown?.restorable && checkId && (
            <ContinueButton
              report={shown}
              pending={start.isPending}
              onContinue={() =>
                start.mutate(
                  { backupId: shown.backup_id, checkId },
                  { onSuccess: (response) => onStarted(response.operation_id) }
                )
              }
            />
          )}
        </>
      }
    >
      {trigger.isError && (
        <OmError
          placement="item"
          title="Could not check the backup"
          messages={trigger.error.message}
        />
      )}
      {read.isError && (
        <OmError
          placement="item"
          title="Could not read the check"
          messages={read.error.message}
          action={<TryAgain onClick={() => void read.refetch()} />}
        />
      )}
      {checking && (
        <Stack sx={{ gap: 1 }}>
          <Typography variant="body2">
            PMM compares the backup with the cluster. Nothing is changed.
          </Typography>
          {!trigger.isPending && operation ? (
            <PbmProgress
              clusterId={clusterId}
              operation={operation}
              steps={read.data?.steps ?? []}
            />
          ) : (
            <LinearProgress aria-label="Starting the check" />
          )}
          {!trigger.isPending && operation?.waiting_detail && (
            <Alert severity="warning" data-testid="om-restore-waiting">
              {operation.waiting_detail}
            </Alert>
          )}
        </Stack>
      )}
      {failed && (
        <Alert severity="warning" data-testid="om-restore-check-failed">
          PMM could not finish the check. Nothing was changed.
          <PbmFailureCause operation={operation} />
        </Alert>
      )}
      {!checking && checkId && read.isPending && (
        <Reading what="Reading the check" />
      )}
      {!checking && done && report.isPending && (
        <Reading what="Reading the report" />
      )}
      {!checking && done && report.isError && !report.data && (
        <OmError
          placement="load"
          title="Could not read the report of the check"
          messages={report.error.message}
          action={<TryAgain onClick={() => void report.refetch()} />}
        />
      )}
      {start.isError && (
        <OmError
          placement="item"
          title="Could not start the restore"
          messages={start.error.message}
        />
      )}
      {shown && <RestoreReport report={shown} />}
    </RestoreShell>
  );
};

/** What an admin gave to release a restore, void once the operation moves on. */
interface Consent {
  version: number;
  phrase: string;
  accepted: boolean;
  /** Whether the scheduled backups go on after a good restore. */
  resumeSchedules: boolean;
}

/** Everything a restore changes, for the admin who releases it. */
const RestoreConfirmation = ({
  clusterName,
  restore,
  report,
  point,
  deadline,
  consent,
  needsTick,
  hasSchedule,
  scheduleRead,
  onConsent,
}: {
  clusterName: string | null;
  restore: OmRestore;
  report: ReturnType<typeof useRestoreReport>;
  /** The time it brings the data back to. */
  point: string;
  deadline: string;
  consent: Consent;
  needsTick: boolean;
  /** Whether a backup policy applies to the cluster, or may. */
  hasSchedule: boolean;
  /** Whether PMM read how the schedule stands. */
  scheduleRead: boolean;
  onConsent: (consent: Consent) => void;
}) => {
  const notices = restore.notices ?? [];
  const gone =
    report.error instanceof OmApiError && report.error.status === 404;
  return (
    <Stack sx={{ gap: 2 }}>
      <OmError
        placement="load"
        title={`This deletes all data of ${clusterName ?? 'the cluster'} and replaces it with the backup of ${point}.`}
      />
      <RestoreDatabases
        databases={restore.databases ?? []}
        comparison={report.data?.comparison}
        reading={report.isPending}
      />
      <RestoreFindings
        findings={notices.filter((notice) => !isRiskFinding(notice))}
        testId="om-restore-notices"
      />
      <RestoreRisks backupId={restore.backup_id} findings={notices} />
      {report.data ? (
        <RestoreClients report={report.data} />
      ) : (
        <RestorePart title="Connected applications" testId="om-restore-clients">
          {report.isPending ? (
            <LinearProgress aria-label="Reading the connected applications" />
          ) : (
            <Typography variant="body2">
              {gone
                ? "PMM no longer has the check's list."
                : "PMM could not read the check's list."}
            </Typography>
          )}
        </RestorePart>
      )}
      {needsTick && (
        <FormControlLabel
          control={
            <Checkbox
              checked={consent.accepted}
              onChange={(event) =>
                onConsent({ ...consent, accepted: event.target.checked })
              }
            />
          }
          label="I stopped these applications, or I accept that what they write can be lost or stay in the cluster."
        />
      )}
      {blocksWrites(restore) && (
        <Typography variant="body2">
          PMM blocks writes of applications during the restore. The block starts
          about a minute after you confirm. What applications write until then
          can be lost or stay in the cluster. Users with the root role can still
          write.
        </Typography>
      )}
      {hasSchedule && (
        <Stack data-testid="om-restore-schedules">
          <Typography variant="body2">
            {!scheduleRead &&
              'PMM could not read whether a backup policy applies to this cluster. If one does: '}
            PMM puts the scheduled backups of this cluster on hold and deletes
            no old backups until an admin resumes them.
          </Typography>
          <FormControlLabel
            control={
              <Checkbox
                checked={consent.resumeSchedules}
                onChange={(event) =>
                  onConsent({
                    ...consent,
                    resumeSchedules: event.target.checked,
                  })
                }
              />
            }
            label="Resume them when the restore succeeds"
          />
        </Stack>
      )}
      {restore.confirm_phrase && (
        <ConfirmPhraseField
          phrase={restore.confirm_phrase}
          value={consent.phrase}
          onChange={(phrase) => onConsent({ ...consent, phrase })}
        />
      )}
      <Typography variant="body2">
        Once it starts, it cannot be cancelled.
        {deadline && ` Confirm before ${deadline}.`}
      </Typography>
    </Stack>
  );
};

/** The two best things to do about a failed restore, the others behind a menu. */
const OutcomeActions = ({
  outcome,
  busy,
  onAction,
}: {
  outcome: RestoreOutcome;
  busy: boolean;
  onAction: (name: RestoreActionName) => void;
}) => (
  <>
    {outcome.more.length > 0 && (
      <RowOverflowMenu label="More actions for this restore">
        {(close) =>
          outcome.more.map(({ name, label, refusal }) => (
            <Tooltip key={name} title={refusal}>
              <Box component="span">
                <MenuItem
                  disabled={busy || refusal !== ''}
                  onClick={() => {
                    close();
                    onAction(name);
                  }}
                >
                  {label}
                </MenuItem>
              </Box>
            </Tooltip>
          ))
        }
      </RowOverflowMenu>
    )}
    {outcome.actions
      .map(({ name, label, refusal }, index) => (
        <Tooltip key={name} title={refusal}>
          <Box component="span">
            <Button
              variant={index === 0 ? 'contained' : 'text'}
              disabled={busy || refusal !== ''}
              onClick={() => onAction(name)}
            >
              {label}
            </Button>
          </Box>
        </Tooltip>
      ))
      .reverse()}
  </>
);

/** Another open restore of the cluster, which holds this one up or waits for it. */
const OtherRestore = ({
  operation,
  other,
  onShow,
}: {
  operation: OmOperation;
  other: OmOperation;
  onShow: (operationId: string) => void;
}) => (
  <Alert
    severity="info"
    data-testid="om-restore-other"
    action={
      <Button color="inherit" size="small" onClick={() => onShow(other.id)}>
        Show
      </Button>
    }
  >
    {other.created_at > operation.created_at
      ? 'A newer restore of this cluster is open. This one cannot be resumed or abandoned until that one has started or is gone.'
      : 'An earlier restore of this cluster did not finish.'}
  </Alert>
);

/** A restore from its last check of the members to its end; only its confirmation changes the cluster. */
const RestoreOperationDialog = ({
  clusterId,
  clusterName,
  backup,
  operationId,
  onShow,
  onChooseBackup,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  backup: OmBackup | null;
  operationId: string;
  onShow: (operationId: string) => void;
  onChooseBackup: () => void;
  onClose: () => void;
}) => {
  const { canMutate } = useAuth();
  const [view, setView] = useState<'abandon' | 'allow_writes' | null>(null);
  const operations = useOmOperations();
  const summaries = useClusterPbmSummaries();
  const followed = useRestoreOperation(operationId);
  const { operation, busy, refused } = followed;
  const { restore, current, error: restoreError } = followed.restore;
  const report = useRestoreReport(restore?.check_operation_id || null);
  const listed = useClusterBackups(clusterId, null, {
    enabled: !backup && !!restore,
  });
  const from =
    backup ??
    listed.data?.backups?.find((item) => item.backup_id === restore?.backup_id);
  const name = restore?.backup_name ?? backup?.name ?? '';

  const status = operation?.status;
  const checking = status === 'checking';
  const awaiting = status === 'awaiting_confirmation';
  const cancelled = status === 'cancelled';
  const failed = status === 'failed';
  const point = restore ? restorePoint(from, name) : '';
  const schedule = pbmByClusterId(summaries.data).get(clusterId)?.schedule;
  // One that could not be read may well be on.
  const hasSchedule = !summaries.isPending && schedule?.state !== NO_POLICY;
  const partlyRestored = partlyRestoredOf(
    pbmByClusterId(summaries.data).get(clusterId)
  );
  const other = openPbmOperation(
    operations.data?.filter((op) => op.id !== operationId),
    clusterId
  );
  // How it ended is known only once it is read as it stands now.
  const ended = current ? restore : undefined;
  const readingEnd = canMutate && !ended && !restoreError;
  const outcome =
    canMutate && operation && ended
      ? restoreOutcome(operation, ended, {
          partlyRestored,
          repaired: repairedAfter(operation, operations.data),
          other,
        })
      : undefined;
  // What it drops and the phrase are those of the version that is confirmed.
  const confirmable = awaiting && canMutate && current ? restore : undefined;

  const version = operation?.version ?? 0;
  const [given, setGiven] = useState<Consent | null>(null);
  const consent =
    given?.version === version
      ? given
      : { version, phrase: '', accepted: false, resumeSchedules: false };
  const needsTick =
    !report.data ||
    !clientsRead(report.data) ||
    report.data.client_connections > 0;
  // Shares its read with the list of risks on the screen.
  const risks = useBackupRisks(confirmable?.backup_id ?? null);
  const reading =
    confirmable !== undefined && (report.isPending || risks.isPending);
  const missing = [
    ...(consent.phrase === confirmable?.confirm_phrase ? [] : ['the phrase']),
    ...(needsTick && !consent.accepted ? ['the tick'] : []),
  ];
  const needs = missing.length > 0 ? `It needs ${missing.join(' and ')}.` : '';
  const held = reading ? 'PMM is reading the risks and the clients.' : needs;
  const unreadRisks =
    risks.isError && !risks.data
      ? 'PMM could not read all risks of this backup. See Risks above.'
      : '';
  const note = held || unreadRisks;

  const onAction = (action: RestoreActionName) => {
    switch (action) {
      case 'resume':
        return followed.onResume();
      case 'restore_again':
        return onChooseBackup();
      default:
        return setView(action);
    }
  };
  const refusal = refused && (
    <OmError
      placement="item"
      title={`Could not ${refused.verb} the restore`}
      messages={refused.message}
    />
  );

  if (view === 'allow_writes') {
    return (
      <AllowWritesDialog
        clusterId={clusterId}
        clusterName={clusterName}
        onClose={() => setView(null)}
      />
    );
  }
  const abandoning = view === 'abandon' && failed && ended;

  return (
    <RestoreShell
      clusterName={clusterName}
      from={restore ? fromText(exactTime(from?.restore_to), name) : ''}
      endedAt={
        status === 'succeeded' || status === 'abandoned'
          ? exactTime(operation?.finished_at)
          : ''
      }
      onClose={onClose}
      actions={
        canMutate && (
          <>
            {(checking || awaiting) && (
              <Button
                disabled={busy}
                onClick={() => followed.onCancel(onClose)}
              >
                Cancel restore
              </Button>
            )}
            {failed && outcome && !abandoning && (
              <OutcomeActions
                outcome={outcome}
                busy={busy}
                onAction={onAction}
              />
            )}
            {confirmable && (
              <>
                {note && (
                  <Typography
                    id="om-restore-note"
                    variant="body2"
                    color="text.secondary"
                  >
                    {note}
                  </Typography>
                )}
                <Button
                  variant="contained"
                  color="error"
                  aria-describedby={note ? 'om-restore-note' : undefined}
                  disabled={busy || !confirmable.confirm_phrase || held !== ''}
                  onClick={() =>
                    followed.onConfirm({
                      confirmPhrase: consent.phrase,
                      ...(hasSchedule && {
                        resumeBackupSchedules: consent.resumeSchedules,
                      }),
                    })
                  }
                >
                  Restore
                </Button>
              </>
            )}
          </>
        )
      }
    >
      {followed.readError && (
        <OmError
          placement="item"
          title="Could not read the operation"
          messages={followed.readError}
          action={<TryAgain onClick={followed.readAgain} />}
        />
      )}
      {restoreError && (
        <OmError
          placement="item"
          title="Could not read the restore"
          messages={restoreError}
          action={<TryAgain onClick={followed.restore.readAgain} />}
        />
      )}
      {!operation && !followed.readError && (
        <Reading what="Reading the restore" />
      )}
      {checking && (
        <Stack sx={{ gap: 1 }}>
          <Typography variant="body2">
            PMM checks every member. Nothing is changed.
          </Typography>
          <LinearProgress aria-label="Checking the members" />
          {operation?.waiting_detail && (
            <Alert severity="warning" data-testid="om-restore-waiting">
              {operation.waiting_detail}
            </Alert>
          )}
        </Stack>
      )}
      {awaiting && !canMutate && (
        <Alert severity="info">
          A restore of this cluster awaits confirmation. Nothing is changed.
        </Alert>
      )}
      {awaiting && canMutate && !confirmable && !restoreError && (
        <Reading what="Reading the restore" />
      )}
      {confirmable && (
        <RestoreConfirmation
          clusterName={clusterName}
          restore={confirmable}
          report={report}
          point={point}
          deadline={exactTime(operation?.deadline_at)}
          consent={consent}
          needsTick={needsTick && !report.isPending}
          hasSchedule={hasSchedule}
          scheduleRead={!!schedule}
          onConsent={setGiven}
        />
      )}
      {cancelled && (
        <Alert severity="info">
          {operation?.cancelled_by === APPROVAL_WINDOW
            ? 'Nobody confirmed the restore in time. Nothing was changed.'
            : 'The restore was cancelled. Nothing was changed.'}
        </Alert>
      )}
      {operation && isOperationProgressing(operation) && !checking && (
        <RestoreRunning
          clusterId={clusterId}
          operation={operation}
          steps={followed.steps}
          restore={restore}
        />
      )}
      {(status === 'succeeded' || failed) && readingEnd && (
        <Reading what="Reading how the restore ended" />
      )}
      {status === 'succeeded' && !readingEnd && (
        <RestoreDone restore={ended} admin={canMutate} point={point} />
      )}
      {operation && failed && other?.kind === RESTORE_RUN && (
        <OtherRestore operation={operation} other={other} onShow={onShow} />
      )}
      {/* The mark on the cluster is all that can be told without the restore itself. */}
      {(failed || status === 'abandoned') &&
        !readingEnd &&
        !ended &&
        partlyRestored && (
          <RestorePart title="The data" testId="om-restore-data">
            <OmError
              placement="load"
              messages={partlyRestoredText(partlyRestored)}
            />
          </RestorePart>
        )}
      {operation && failed && !readingEnd && !abandoning && (
        <RestoreFailure
          clusterId={clusterId}
          operation={operation}
          steps={followed.steps}
          restore={ended}
          outcome={outcome}
        />
      )}
      {abandoning && (
        <AbandonRestore
          restore={abandoning}
          partlyRestored={abandoning.data_dropped || (partlyRestored ?? false)}
          busy={busy}
          error={refusal}
          onBack={() => setView(null)}
          onAbandon={(choice) =>
            followed.onAbandon(choice, () => setView(null))
          }
        />
      )}
      {operation && status === 'abandoned' && (
        <RestoreAbandoned
          operation={operation}
          liftId={
            other?.kind === ALLOW_WRITES
              ? other.id
              : followed.abandoned?.allow_writes_operation_id
          }
          restore={ended}
          outcome={outcome}
          onAllowWrites={canMutate ? () => setView('allow_writes') : undefined}
          onShow={onShow}
        />
      )}
      {!abandoning && refusal}
      {hasSchedule &&
        !awaiting &&
        schedule?.held_by_operation_id === operationId &&
        !(operation && isOperationProgressing(operation)) && (
          <BackupScheduleHold
            clusterId={clusterId}
            since={schedule.held_since}
            canMutate={canMutate && status !== 'failed'}
          />
        )}
      {!canMutate && operation && (
        <Typography variant="body2" color="text.secondary">
          {ADMIN_ONLY_TEXT}
        </Typography>
      )}
    </RestoreShell>
  );
};

/** The one dialog of a restore: it checks the backup given, or shows the check or the restore given, and follows it to its end. */
export const RestoreDialog = ({
  clusterId,
  clusterName,
  backup = null,
  checkId = null,
  operationId: openId = null,
  onChooseBackup,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  backup?: OmBackup | null;
  /** The open check to show. */
  checkId?: string | null;
  /** The restore to show. */
  operationId?: string | null;
  /** Lets the reader choose a backup for another restore. */
  onChooseBackup?: () => void;
  onClose: () => void;
}) => {
  const [operationId, setOperationId] = useState(openId);
  return operationId ? (
    <RestoreOperationDialog
      key={operationId}
      clusterId={clusterId}
      clusterName={clusterName}
      backup={operationId === openId || !openId ? backup : null}
      operationId={operationId}
      onShow={setOperationId}
      onChooseBackup={onChooseBackup ?? onClose}
      onClose={onClose}
    />
  ) : (
    <RestoreCheckDialog
      clusterId={clusterId}
      clusterName={clusterName}
      backup={backup}
      checkId={checkId}
      onStarted={setOperationId}
      onClose={onClose}
    />
  );
};

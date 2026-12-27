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

import { Alert, Button, Stack, Typography } from '@mui/material';
import { AlertButton } from './AlertButton';
import { DbText } from './DbText';
import { OmError } from './OmError';
import { PbmFailureCause } from './PbmNotices';
import { PbmProgress } from './PbmProgress';
import {
  ClientsTable,
  RestoreDifferencesView,
  RestoreFindings,
  RestorePart,
} from './RestoreReport';
import { PBM_STEP_LABEL } from '../constants';
import { formatRunElapsed } from '../format';
import { useOmOperation } from '../operationHooks';
import { useRestoreReport } from '../restoreHooks';
import {
  RESTART_AGENTS,
  doneWarnings,
  failedHead,
  newDatabases,
  unsureText,
  writesText,
  type RestoreOutcome,
} from '../restores';
import { useNow } from '../useNow';
import type { OmOperation, OmOperationStep, OmRestore } from '../types';

/** The label of the step at work, else empty. */
const currentStep = (steps: OmOperationStep[]): string => {
  const current = steps.find(
    ({ status }) => !['succeeded', 'failed', 'planned'].includes(status)
  );
  return current ? (PBM_STEP_LABEL[current.step] ?? '') : '';
};

/** The applications that were connected while the restore ran; nothing when none was seen. */
const ClientsDuringRestore = ({
  restore,
}: {
  restore: OmRestore | undefined;
}) =>
  restore?.clients?.length ? (
    <RestorePart
      title="Applications were connected during the restore"
      testId="om-restore-clients"
    >
      <Alert severity="warning">
        What they wrote can be lost or stay in the cluster.
      </Alert>
      <ClientsTable clients={restore.clients} />
    </RestorePart>
  ) : null;

/** A restore at work: what it does, what it did to the data and what PMM is not sure of. */
export const RestoreRunning = ({
  clusterId,
  operation,
  steps,
  restore,
}: {
  clusterId: string;
  operation: OmOperation;
  steps: OmOperationStep[];
  /** Unset for a reader who is no admin. */
  restore: OmRestore | undefined;
}) => {
  const now = useNow(true);
  const label = currentStep(steps);
  const elapsed = formatRunElapsed(operation.started_at ?? '', null, now);
  const unsure = restore && unsureText(restore, now);
  return (
    <Stack sx={{ gap: 1.5 }}>
      <Typography variant="body1" data-testid="om-restore-step">
        {label ? `${label}. ` : ''}
        {elapsed && `Running for ${elapsed}.`}
      </Typography>
      <Typography variant="body2">
        This cannot be cancelled. You can close this dialog; PMM goes on.
        Monitoring of this cluster is off meanwhile.
      </Typography>
      {restore?.data_dropped && (
        <Alert severity="warning">
          The old data is being replaced. Do not use this cluster until the
          restore has ended.
        </Alert>
      )}
      {unsure && (
        <Alert severity="info" data-testid="om-restore-unsure">
          <DbText value={unsure} />
        </Alert>
      )}
      <ClientsDuringRestore restore={restore} />
      <PbmProgress clusterId={clusterId} operation={operation} steps={steps} />
    </Stack>
  );
};

/** The first line of a restore that is done; plainly done only when what to check is known to be nothing. */
const doneHead = (
  restore: OmRestore | undefined,
  hasWarnings: boolean,
  admin: boolean
): { severity: 'success' | 'info' | 'warning'; text: string } => {
  if (!admin) {
    return {
      severity: 'info',
      text: 'The restore is done. An admin can see what to check.',
    };
  }
  if (!restore) {
    return {
      severity: 'warning',
      text: 'The restore is done, but PMM could not read what to check.',
    };
  }
  return hasWarnings
    ? {
        severity: 'warning',
        text: 'The restore is done, but check the points below.',
      }
    : { severity: 'success', text: 'The restore is done.' };
};

/** A restore that ended well, with what to check afterwards. */
export const RestoreDone = ({
  restore,
  admin,
  point,
}: {
  /** The restore as it ended; unset when it was not read. */
  restore: OmRestore | undefined;
  admin: boolean;
  /** The time it brought the data back to, where it is known. */
  point: string;
}) => {
  const warnings = restore ? doneWarnings(restore) : [];
  const { severity, text } = doneHead(restore, warnings.length > 0, admin);
  return (
    <Stack sx={{ gap: 2 }}>
      <Alert severity={severity} data-testid="om-restore-done">
        {text}
        {point && ` The cluster is back at ${point}.`}
      </Alert>
      <Alert severity="warning" data-testid="om-restore-users">
        <strong>Users and passwords are those of the backup.</strong> Users
        deleted since then can log in again, and changed passwords are the old
        ones.{' '}
        {restore?.write_block === 'WRITE_BLOCK_STATE_OFF'
          ? 'Applications can write now: check the users first.'
          : 'Check the users before applications start.'}
      </Alert>
      <RestoreFindings findings={warnings} testId="om-restore-warnings" />
      <ClientsDuringRestore restore={restore} />
      <Typography variant="body2">
        PMM compared collections, indexes and the names of users, not documents.
      </Typography>
      {restore?.comparison && (
        <RestoreDifferencesView comparison={restore.comparison} after />
      )}
    </Stack>
  );
};

/** What a report made just before the start adds to the reason a restore did not start. */
const NotStartedDetail = ({
  operation,
  restore,
}: {
  operation: OmOperation;
  restore: OmRestore;
}) => {
  const blocked = operation.failure_reason === 'restore_not_ready';
  const changed = operation.failure_reason === 'databases_changed';
  const report = useRestoreReport(blocked || changed ? operation.id : null);
  if (blocked) {
    return (
      <RestoreFindings
        findings={(report.data?.findings ?? []).filter((item) => item.blocking)}
        testId="om-restore-blocking"
      />
    );
  }
  const names = changed ? newDatabases(restore, report.data) : [];
  return names.length > 0 ? (
    <Typography variant="body2" data-testid="om-restore-new-databases">
      New since the check:{' '}
      {names.map((name, index) => (
        <span key={name}>
          {index > 0 && ', '}
          <DbText value={name} name />
        </span>
      ))}
    </Typography>
  ) : null;
};

const RestoreData = ({ outcome }: { outcome: RestoreOutcome }) => (
  <RestorePart title="The data" testId="om-restore-data">
    {outcome.dataDoubtful ? (
      <OmError placement="load" messages={outcome.data} />
    ) : (
      <Typography variant="body2">{outcome.data}</Typography>
    )}
  </RestorePart>
);

/** The state of the data and of writes after a restore that did not end well. */
export const RestoreAftermath = ({ outcome }: { outcome: RestoreOutcome }) => (
  <>
    <RestoreData outcome={outcome} />
    <RestorePart title="Writes" testId="om-restore-writes">
      <Typography variant="body2">{outcome.writes}</Typography>
    </RestorePart>
  </>
);

/** A failed restore: what happened, the data, the writes and what to do. */
export const RestoreFailure = ({
  clusterId,
  operation,
  steps,
  restore,
  outcome,
}: {
  clusterId: string;
  operation: OmOperation;
  steps: OmOperationStep[];
  /** Unset for a reader who is no admin. */
  restore: OmRestore | undefined;
  outcome: RestoreOutcome | undefined;
}) => (
  <Stack sx={{ gap: 2 }}>
    <RestorePart title="What happened" testId="om-restore-failure">
      <Typography variant="body2">{failedHead(restore)}</Typography>
      <PbmFailureCause operation={operation} />
      {restore?.error_namespace && (
        <Typography variant="body2">
          The restore stopped at <DbText value={restore.error_namespace} name />
          .
        </Typography>
      )}
      {restore && <NotStartedDetail operation={operation} restore={restore} />}
    </RestorePart>
    {outcome && (
      <>
        <RestoreAftermath outcome={outcome} />
        <RestorePart title="What to do" testId="om-restore-actions">
          {[...outcome.actions, ...outcome.more].map((action) => (
            <Typography key={action.name} variant="body2">
              <strong>{action.label}</strong>: {action.text}
              {action.refusal && ` ${action.refusal}`}
            </Typography>
          ))}
        </RestorePart>
      </>
    )}
    {!!restore?.warnings?.length && (
      <RestoreFindings
        findings={doneWarnings(restore)}
        testId="om-restore-warnings"
      />
    )}
    {restore?.comparison && (
      <RestoreDifferencesView comparison={restore.comparison} after />
    )}
    <PbmProgress clusterId={clusterId} operation={operation} steps={steps} />
  </Stack>
);

/** Follows a lift of the write block that somebody else, or PMM, started. */
const LiftFollow = ({
  operationId,
  unblocked,
  onAllowWrites,
}: {
  operationId: string;
  /** Whether the block was read as lifted, so that a lift without effect does not matter. */
  unblocked: boolean;
  onAllowWrites?: () => void;
}) => {
  const read = useOmOperation(operationId, { pollAwaiting: true });
  const operation = read.data?.operation;
  const allowWrites = (severity: 'info' | 'warning') =>
    onAllowWrites && (
      <AlertButton severity={severity} onClick={onAllowWrites}>
        Allow writes
      </AlertButton>
    );
  if (read.isError) {
    return (
      <OmError
        placement="item"
        title="Could not read whether PMM allows writes again"
        messages={read.error.message}
        action={
          <Button
            color="inherit"
            size="small"
            onClick={() => void read.refetch()}
          >
            Try again
          </Button>
        }
      />
    );
  }
  if (operation?.status === 'awaiting_confirmation') {
    return (
      <Alert severity="info" action={allowWrites('info')}>
        Allowing writes again awaits confirmation.
      </Alert>
    );
  }
  if (operation?.status === 'succeeded') {
    return <Alert severity="success">PMM allowed writes again.</Alert>;
  }
  if (
    unblocked &&
    operation &&
    ['cancelled', 'abandoned', 'failed'].includes(operation.status)
  ) {
    return null;
  }
  if (operation?.status === 'cancelled') {
    return (
      <Alert severity="warning" action={allowWrites('warning')}>
        Allowing writes again was cancelled.
      </Alert>
    );
  }
  if (operation?.status === 'abandoned' || operation?.status === 'failed') {
    return (
      <Alert severity="warning" action={allowWrites('warning')}>
        PMM could not allow writes again. Applications may still be unable to
        write.
        <PbmFailureCause operation={operation} />
      </Alert>
    );
  }
  return <Alert severity="info">PMM is allowing writes again.</Alert>;
};

/** A restore that was given up or replaced, and what became of the write block. */
export const RestoreAbandoned = ({
  operation,
  liftId,
  restore,
  outcome,
  onAllowWrites,
  onShow,
}: {
  operation: OmOperation;
  /** The lift of the write block that the abandon started, or the open one. */
  liftId: string | undefined;
  /** Unset for a reader who is no admin. */
  restore: OmRestore | undefined;
  outcome: RestoreOutcome | undefined;
  /** Unset for a reader who is no admin. */
  onAllowWrites?: () => void;
  onShow: (operationId: string) => void;
}) => {
  const newer = operation.superseded_by;
  const blockKept =
    !liftId && !!restore && restore.write_block !== 'WRITE_BLOCK_STATE_OFF';
  if (newer) {
    return (
      <Alert
        severity="info"
        action={
          <Button color="inherit" size="small" onClick={() => onShow(newer)}>
            Show
          </Button>
        }
      >
        Replaced by a newer restore.
      </Alert>
    );
  }
  return (
    <Stack sx={{ gap: 2 }}>
      {blockKept ? (
        <Alert
          severity="warning"
          action={
            onAllowWrites && (
              <AlertButton severity="warning" onClick={onAllowWrites}>
                Allow writes
              </AlertButton>
            )
          }
        >
          The restore is abandoned. {writesText(restore)}
        </Alert>
      ) : (
        <Alert severity="info">The restore is abandoned.</Alert>
      )}
      <PbmFailureCause operation={operation} />
      {liftId && (
        <LiftFollow
          operationId={liftId}
          unblocked={restore?.write_block === 'WRITE_BLOCK_STATE_OFF'}
          onAllowWrites={onAllowWrites}
        />
      )}
      {restore?.may_be_writing && !outcome?.repairedSince && (
        <Alert severity="warning" data-testid="om-restore-restart-agents">
          {RESTART_AGENTS}
        </Alert>
      )}
      {outcome && <RestoreData outcome={outcome} />}
    </Stack>
  );
};

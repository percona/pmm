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

import { useMemo, useState } from 'react';
import {
  Alert,
  Button,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  MenuItem,
  Stack,
  Switch,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material';
import { Table } from '@percona/peak-ui';
import type { MRT_ColumnDef, MRT_PaginationState } from 'material-react-table';
import { useAuth } from '@pmm-extensions/api';
import { formatAbsoluteTime } from '@pmm-extensions/framework';
import { AlertButton } from './AlertButton';
import { BackupScheduleHold } from './BackupScheduleHold';
import { ConfirmDeletionDialog } from './ConfirmDeletionDialog';
import { OmError } from './OmError';
import { useRowDialog } from './RowDialogHost';
import { RunBackupDialog } from './RunBackupDialog';
import {
  NO_BACKUP_POLICY,
  localTimeZone,
  retentionText,
  scheduleText,
} from '../backupPolicies';
import {
  useBackupPolicies,
  useBackupSchedule,
  useConfirmBackupDeletions,
  useInvalidateSchedules,
  useScheduledBackups,
} from '../backupPolicyHooks';
import {
  NO_POLICY,
  OVERDUE_CHIP,
  backupsText,
  deletedInStepsText,
  deletionText,
  oldBackupsText,
  problemChip,
  problemReason,
  scheduleChips,
  scheduleStateText,
  scheduledBackupChip,
  scheduledBackupReason,
  spanText,
  undeletableText,
  unjudgedText,
  type DeletionSteps,
} from '../backupSchedule';
import {
  BACKUP_POLICY_KEY,
  BACKUP_SCHEDULES_PAUSED_KEY,
  findSetting,
  scopeName,
} from '../backupSettings';
import { exactTime } from '../format';
import {
  useOmSettings,
  useUpdateSettings,
  writeErrorText,
} from '../settingsHooks';
import type {
  OmBackupPolicyRule,
  OmBackupSchedule,
  OmBackupScheduleSummary,
  OmPbmSummary,
  OmScheduledBackup,
  OmScheduledRule,
} from '../types';

const PAGE_SIZES = [10, 25, 50];

/** How a cluster's scheduled backups stand, in one line above its backups; nothing until its summary is read. */
export const ScheduleLine = ({
  summary,
  onShow,
}: {
  summary: OmPbmSummary | undefined;
  onShow: () => void;
}) => {
  const { canMutate } = useAuth();
  if (!summary) {
    return null;
  }
  const { schedule } = summary;
  const problem = schedule?.last_problem;
  const attention = scheduleChips(schedule, canMutate).some(
    ({ color }) => color !== 'default'
  );
  return (
    <Alert
      severity={attention ? 'warning' : 'info'}
      data-testid="om-schedule-line"
      action={
        <AlertButton severity={attention ? 'warning' : 'info'} onClick={onShow}>
          Backup schedule
        </AlertButton>
      }
    >
      {scheduleStateText(
        schedule?.state ?? 'BACKUP_SCHEDULE_STATE_UNSPECIFIED',
        schedule?.unreadable_rules
      )}
      {problem && (
        <>
          {` ${problemChip(problem, canMutate).label}, due `}
          {exactTime(problem.due_at)}.
        </>
      )}
      {schedule?.overdue && ` ${OVERDUE_CHIP.title}`}
      {schedule && ` ${oldBackupsText(schedule)}`.trimEnd()}
    </Alert>
  );
};

/** One rule on the cluster: when it is due, what it keeps, and what went wrong last. */
const ScheduledRuleView = ({
  rule,
  details,
  canMutate,
}: {
  rule: OmScheduledRule;
  /** The rule as its policy has it; unset until the policies are read. */
  details: OmBackupPolicyRule | undefined;
  canMutate: boolean;
}) => {
  const problem = rule.last_problem;
  return (
    <Stack sx={{ gap: 0.25 }} data-testid={`om-schedule-rule-${rule.name}`}>
      <Stack direction="row" sx={{ gap: 0.75, flexWrap: 'wrap' }}>
        <Typography variant="body2">
          <strong>{rule.name}</strong>
        </Typography>
        {!rule.enabled && <Chip size="small" label="Off" />}
        {rule.overdue && (
          <Tooltip title={OVERDUE_CHIP.title}>
            <Chip
              size="small"
              variant="outlined"
              color={OVERDUE_CHIP.color}
              label="Overdue"
            />
          </Tooltip>
        )}
      </Stack>
      {details && (
        <Typography variant="body2">
          {scheduleText(details)}, {retentionText(details)}
        </Typography>
      )}
      {rule.schedule_error ? (
        <OmError
          placement="item"
          title="PMM cannot read this schedule, so the rule takes no backups"
          messages={rule.schedule_error}
        />
      ) : (
        <Typography variant="body2" color="text.secondary">
          Next backup: {exactTime(rule.next_due_at) || 'none'}
        </Typography>
      )}
      {problem && (
        <Alert severity="warning">
          {problemChip(problem, canMutate).label}, due{' '}
          {exactTime(problem.due_at)}. {problemReason(problem, canMutate)}
        </Alert>
      )}
    </Stack>
  );
};

const unconfirmedSteps = (
  schedule: Partial<OmBackupSchedule>
): DeletionSteps => ({
  count: schedule.unconfirmed_backups ?? 0,
  now: schedule.unconfirmed_now ?? 0,
  checked: schedule.unconfirmed_checked,
});

/** The old backups that wait until an admin says that the policy may delete them. */
const UnconfirmedBackups = ({
  clusterId,
  schedule,
  canMutate,
}: {
  clusterId: string;
  schedule: OmBackupSchedule;
  canMutate: boolean;
}) => {
  const confirm = useConfirmBackupDeletions();
  // What the reader agrees to is the set shown then, and PMM refuses it once another one waits.
  const [asked, setAsked] = useState<OmBackupSchedule | null>(null);
  // The number is not right before PMM compared all backups with the rules.
  const count = schedule.comparing ? 0 : (schedule.unconfirmed_backups ?? 0);
  const askedSteps = unconfirmedSteps(asked ?? {});
  const askedCount = askedSteps.count;
  const span = spanText(
    asked?.unconfirmed_oldest_at,
    asked?.unconfirmed_newest_at
  );
  return (
    <>
      {schedule.comparing && (
        <Alert severity="info" data-testid="om-schedule-comparing">
          PMM has not compared the backups of this cluster with the policy yet.
          It deletes none of them before, and then shows here which ones wait
          for an admin.
        </Alert>
      )}
      {count > 0 && (
        <Alert
          severity="info"
          data-testid="om-schedule-unconfirmed"
          action={
            canMutate ? (
              <AlertButton
                severity="info"
                onClick={() => {
                  confirm.reset();
                  setAsked(schedule);
                }}
              >
                Allow deletion
              </AlertButton>
            ) : undefined
          }
        >
          {`PMM deletes ${backupsText(count)} only once an admin allows it: ${deletedInStepsText(unconfirmedSteps(schedule))}. The list of backups marks ${count === 1 ? 'it' : 'them'}.`}
        </Alert>
      )}
      {asked && (
        <ConfirmDeletionDialog
          title="Delete old backups?"
          confirmLabel={`Allow deletion of ${backupsText(askedCount)}`}
          pending={confirm.isPending}
          onKeep={() => setAsked(null)}
          onConfirm={() =>
            confirm.mutate(
              { clusterId, digest: asked.unconfirmed_digest ?? '' },
              { onSettled: () => setAsked(null) }
            )
          }
        >
          <Typography
            variant="body2"
            data-testid="om-schedule-confirm-deletion"
          >
            {[
              deletionText(askedSteps),
              span && `${askedCount === 1 ? 'It is' : 'They are'} ${span}.`,
              'The newest good backup always stays. A deletion cannot be undone.',
            ]
              .filter(Boolean)
              .join(' ')}
          </Typography>
        </ConfirmDeletionDialog>
      )}
      {confirm.isError && (
        <OmError
          placement="item"
          title="Could not allow the deletion"
          messages={writeErrorText(confirm.error)}
        />
      )}
    </>
  );
};

/** Stands in the choice for a value that is no policy. */
const UNKNOWN_POLICY = 'unknown';

/** Which policy backs up the cluster and whether it is paused, each saved at once. */
const ScheduleSettings = ({ clusterId }: { clusterId: string }) => {
  const settings = useOmSettings({ cluster_id: clusterId });
  const policies = useBackupPolicies();
  const update = useUpdateSettings();
  const invalidate = useInvalidateSchedules();
  if (settings.isPending || policies.isPending) {
    return <CircularProgress size={20} aria-label="Reading the policies" />;
  }
  const policy = findSetting(settings.data, BACKUP_POLICY_KEY);
  const paused = findSetting(settings.data, BACKUP_SCHEDULES_PAUSED_KEY);
  const value =
    typeof policy?.value === 'string' ? policy.value : UNKNOWN_POLICY;
  const names = policies.data ?? [];
  const save = (key: string, next: unknown) =>
    update.mutate(
      { cluster_id: clusterId, values: { [key]: next } },
      { onSettled: invalidate }
    );
  const unread = settings.error ?? policies.error;
  return (
    <Stack sx={{ gap: 1 }}>
      {unread && (
        <OmError
          placement="item"
          title="Could not read the policies"
          messages={unread.message}
        />
      )}
      {settings.data && policies.data && (
        <TextField
          select
          size="small"
          label="Backup policy"
          value={value}
          disabled={update.isPending}
          onChange={(event) => save(BACKUP_POLICY_KEY, event.target.value)}
          helperText={
            policy?.source === 'OM_SETTING_SOURCE_CLUSTER'
              ? 'Set on this cluster. A policy counts from now: it takes no backup for a time that has passed.'
              : `Inherited from ${scopeName(policy?.source)}. A change here applies to this cluster only.`
          }
          slotProps={{ htmlInput: { 'data-testid': 'om-schedule-policy' } }}
        >
          <MenuItem value={NO_BACKUP_POLICY}>No scheduled backups</MenuItem>
          {names.map((item) => (
            <MenuItem key={item.policy_id} value={item.policy_id}>
              {item.name}
              {item.enabled ? '' : ' (off)'}
            </MenuItem>
          ))}
          {value !== NO_BACKUP_POLICY &&
            !names.some((item) => item.policy_id === value) && (
              <MenuItem value={value}>Unknown policy</MenuItem>
            )}
        </TextField>
      )}
      {policies.data?.length === 0 && (
        <Typography variant="body2" color="text.secondary">
          There are no backup policies yet. Create one on the Backup policies
          page.
        </Typography>
      )}
      {settings.data && (
        <FormControlLabel
          control={
            <Switch
              checked={paused?.value === true}
              disabled={update.isPending || !paused}
              onChange={(event) =>
                save(BACKUP_SCHEDULES_PAUSED_KEY, event.target.checked)
              }
            />
          }
          label="Pause scheduled backups of this cluster"
        />
      )}
      {update.isError && (
        <OmError
          placement="item"
          title="Could not change the schedule"
          messages={writeErrorText(update.error)}
        />
      )}
    </Stack>
  );
};

/** What became of the cluster's due times, the latest first. */
const ScheduleHistory = ({
  clusterId,
  onShowOperation,
}: {
  clusterId: string;
  /** None for a reader who cannot act. */
  onShowOperation?: (operationId: string) => void;
}) => {
  const [page, setPage] = useState<MRT_PaginationState>({
    pageIndex: 0,
    pageSize: PAGE_SIZES[0],
  });
  const list = useScheduledBackups(clusterId, page);
  const columns = useMemo<MRT_ColumnDef<OmScheduledBackup>[]>(
    () => [
      {
        accessorKey: 'due_at',
        header: `Due (${localTimeZone()})`,
        size: 170,
        Cell: ({ row: { original } }) => formatAbsoluteTime(original.due_at),
      },
      { accessorKey: 'rule_name', header: 'Rule', size: 100 },
      {
        accessorKey: 'state',
        header: 'Result',
        size: 140,
        Cell: ({ row: { original } }) => {
          const { label, color } = scheduledBackupChip(original);
          return (
            <Chip size="small" variant="outlined" color={color} label={label} />
          );
        },
      },
      {
        accessorKey: 'detail',
        header: 'Reason',
        size: 180,
        Cell: ({ row: { original } }) =>
          scheduledBackupReason(original, !!onShowOperation) || '-',
      },
      ...(onShowOperation
        ? [
            {
              accessorKey: 'operation_id',
              header: 'Operation',
              size: 100,
              Cell: ({
                row: { original },
              }: {
                row: { original: OmScheduledBackup };
              }) =>
                original.operation_id ? (
                  <Button
                    size="small"
                    onClick={() => onShowOperation(original.operation_id)}
                  >
                    Show
                  </Button>
                ) : (
                  '-'
                ),
            },
          ]
        : []),
    ],
    [onShowOperation]
  );
  if (list.isPending) {
    return <CircularProgress size={20} aria-label="Reading the history" />;
  }
  return (
    <>
      {list.isError && (
        <OmError
          placement="load"
          title="Could not read the history"
          messages={list.error.message}
        />
      )}
      {list.data && (
        <Table<OmScheduledBackup>
          tableName="om-scheduled-backups"
          columns={columns}
          data={list.data.scheduled_backups ?? []}
          getRowId={(run) => run.run_id}
          rowCount={list.data.total_items}
          noDataMessage="No backup was due yet"
          manualPagination
          enablePagination
          // The API orders the list itself, so sorting would reorder one page only.
          enableSorting={false}
          enableTopToolbar={false}
          enableGlobalFilter={false}
          enableColumnFilters={false}
          enableColumnActions={false}
          enableHiding={false}
          muiPaginationProps={{ rowsPerPageOptions: PAGE_SIZES }}
          state={{ pagination: page, showProgressBars: list.isPlaceholderData }}
          onPaginationChange={setPage}
        />
      )}
    </>
  );
};

/** A managed cluster's scheduled backups: the policy, what it does there and what became of each due time, for every role. */
export const BackupScheduleDialog = ({
  clusterId,
  clusterName,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  onClose: () => void;
}) => {
  const { canMutate } = useAuth();
  const schedule = useBackupSchedule(clusterId);
  const policies = useBackupPolicies();
  const [operationId, setOperationId] = useState<string | null>(null);

  if (operationId && canMutate) {
    return (
      <RunBackupDialog
        clusterId={clusterId}
        clusterName={clusterName}
        operationId={operationId}
        onClose={() => setOperationId(null)}
      />
    );
  }

  const data = schedule.data;
  const details = policies.data?.find(
    (policy) => policy.policy_id === data?.policy_id
  )?.rules;
  return (
    <Dialog open onClose={onClose} maxWidth="md" fullWidth>
      <DialogTitle>Backup schedule of {clusterName ?? 'cluster'}</DialogTitle>
      <DialogContent dividers>
        <Stack sx={{ gap: 2 }}>
          {schedule.isPending && (
            <Stack alignItems="center" sx={{ py: 3 }}>
              <CircularProgress aria-label="Reading the backup schedule" />
            </Stack>
          )}
          {schedule.isError && (
            <OmError
              placement="load"
              title="Could not read the backup schedule"
              messages={schedule.error.message}
            />
          )}
          {schedule.isError && !data && canMutate && (
            // Another choice repairs a policy or a pause that cannot be read.
            <ScheduleSettings clusterId={clusterId} />
          )}
          {data && (
            <>
              {data.state !== 'BACKUP_SCHEDULE_STATE_HELD' && (
                <Typography variant="body2" data-testid="om-schedule-state">
                  {scheduleStateText(
                    data.state,
                    data.rules?.filter(
                      (rule) => rule.enabled && rule.schedule_error
                    ).length
                  )}
                </Typography>
              )}
              <BackupScheduleHold
                clusterId={clusterId}
                since={data.state === NO_POLICY ? null : data.held_since}
                canMutate={canMutate}
              />
              <UnconfirmedBackups
                clusterId={clusterId}
                schedule={data}
                canMutate={canMutate}
              />
              {!!data.undeletable_backups && (
                <Alert severity="warning" data-testid="om-schedule-undeletable">
                  {undeletableText(data.undeletable_backups)}
                </Alert>
              )}
              {!!data.unjudged_backups && (
                <Alert severity="info" data-testid="om-schedule-unjudged">
                  {unjudgedText(data.unjudged_backups)}
                </Alert>
              )}
              {data.cleanup_stopped_since && (
                <Alert
                  severity="warning"
                  data-testid="om-schedule-cleanup-stopped"
                >
                  PMM has not been able to delete old backups since{' '}
                  {exactTime(data.cleanup_stopped_since)}, so the storage can
                  fill up. The reason: {data.cleanup_stopped_detail}
                </Alert>
              )}
              {canMutate ? (
                <ScheduleSettings clusterId={clusterId} />
              ) : (
                data.policy_name && (
                  <Typography variant="body2">
                    Backup policy: {data.policy_name}
                  </Typography>
                )
              )}
              {(data.rules ?? []).map((rule) => (
                <ScheduledRuleView
                  key={rule.rule_id}
                  rule={rule}
                  canMutate={canMutate}
                  details={details?.find(
                    (item) => item.rule_id === rule.rule_id
                  )}
                />
              ))}
              <Typography variant="subtitle2">History</Typography>
              <ScheduleHistory
                clusterId={clusterId}
                onShowOperation={canMutate ? setOperationId : undefined}
              />
            </>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  );
};

/** What needs attention about a managed cluster's scheduled backups, each opening its schedule, for every role. */
export const ScheduleChips = ({
  clusterId,
  clusterName,
  schedule,
}: {
  clusterId: string;
  clusterName: string | null;
  schedule: OmBackupScheduleSummary | null | undefined;
}) => {
  const { canMutate } = useAuth();
  const dialog = useRowDialog();
  const chips = scheduleChips(schedule, canMutate);
  if (chips.length === 0) {
    return null;
  }
  return (
    <Stack
      direction="row"
      sx={{ gap: 0.75, flexWrap: 'wrap' }}
      data-testid="om-schedule-chips"
    >
      {chips.map(({ label, color, title }) => (
        <Tooltip key={label} title={title}>
          <Chip
            size="small"
            variant="outlined"
            color={color}
            label={label}
            onClick={() =>
              dialog.open(
                <BackupScheduleDialog
                  clusterId={clusterId}
                  clusterName={clusterName}
                  onClose={dialog.close}
                />
              )
            }
          />
        </Tooltip>
      ))}
    </Stack>
  );
};

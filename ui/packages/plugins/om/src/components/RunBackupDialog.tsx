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
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  LinearProgress,
  MenuItem,
  Stack,
  TextField,
  Typography,
} from '@mui/material';
import {
  BackupOperationActions,
  BackupOperationView,
  useBackupOperation,
} from './BackupOperation';
import { OmError } from './OmError';
import { BACKUPS_POLL_MS, useRunBackup } from '../backupHooks';
import { deletedWhenText } from '../backupPolicies';
import { useBackupPolicies, useBackupSchedule } from '../backupPolicyHooks';
import { cleanupPauseText } from '../backupSchedule';
import {
  BACKUP_RUN,
  backupAgents,
  backupRefusal,
  openPbmOperation,
  storageText,
} from '../backups';
import { useOmOperations } from '../operationHooks';
import { pbmByClusterId, useClusterPbmSummaries } from '../pbmHooks';
import { useOmAdminSettings, writeErrorText } from '../settingsHooks';
import type {
  OmBackupPolicyRule,
  OmBackupSchedule,
  OmPbmSummary,
} from '../types';

const readyAgents = (summary: OmPbmSummary | undefined): string => {
  const agents = backupAgents(summary);
  return agents.length > 0
    ? `${agents.filter((agent) => agent.ok).length} of ${agents.length} ready at PMM's last read`
    : 'not read yet';
};

/** Whether a cluster can be backed up, judged only on what is read once the dialog is open. */
const useBackupReadiness = (clusterId: string) => {
  const summaries = useClusterPbmSummaries();
  const settings = useOmAdminSettings(
    { cluster_id: clusterId },
    { enabled: true, pollMs: BACKUPS_POLL_MS }
  );
  const operations = useOmOperations();
  const reads = [summaries, settings, operations];
  const summary = pbmByClusterId(summaries.data).get(clusterId);
  const open = openPbmOperation(operations.data, clusterId);
  return {
    read: reads.every((read) => read.isFetchedAfterMount),
    // The server judges again, so what cannot be read here holds nothing back.
    errors: reads.flatMap((read) => (read.isError ? [read.error.message] : [])),
    refusal: backupRefusal({
      summary,
      settings: settings.data,
      operations: operations.data,
      clusterId,
    }),
    openBackup: open?.kind === BACKUP_RUN ? open.id : null,
    storage: storageText(settings.data) || summary?.storage_type || 'not known',
    agents: readyAgents(summary),
  };
};

/** What a backup will do, once the cluster is known to be ready for one. */
const RunBackupConfirm = ({
  name,
  readiness,
  schedule,
  details,
  ruleId,
  onRule,
  onShowOpen,
}: {
  name: string;
  readiness: ReturnType<typeof useBackupReadiness>;
  /** The cluster's backup policy; empty without one. */
  schedule: Partial<OmBackupSchedule>;
  /** The chosen rule as its policy has it; unset for none. */
  details: OmBackupPolicyRule | undefined;
  /** The rule that keeps the backup, or empty for none. */
  ruleId: string;
  onRule: (ruleId: string) => void;
  onShowOpen: (operationId: string) => void;
}) => {
  const { openBackup } = readiness;
  const nothingGoes = cleanupPauseText(schedule, ruleId);
  if (!readiness.read) {
    return (
      <Stack sx={{ gap: 1 }}>
        <Typography variant="body2">
          Checking whether {name} can be backed up…
        </Typography>
        <LinearProgress aria-label="Checking whether a backup can start" />
      </Stack>
    );
  }
  if (readiness.refusal) {
    return (
      <Alert
        severity="warning"
        data-testid="om-backup-refusal"
        action={
          openBackup ? (
            <Button
              color="inherit"
              size="small"
              onClick={() => onShowOpen(openBackup)}
            >
              Show backup
            </Button>
          ) : undefined
        }
      >
        {readiness.refusal}
      </Alert>
    );
  }
  return (
    <Stack sx={{ gap: 1.5 }}>
      <Typography variant="body2">
        Back up <strong>{name}</strong> now? PBM takes a logical backup; the
        cluster keeps serving.
      </Typography>
      <Stack sx={{ gap: 0.5 }} data-testid="om-backup-facts">
        <Typography variant="body2">Storage: {readiness.storage}</Typography>
        <Typography variant="body2">
          Backup agents: {readiness.agents}
        </Typography>
        {!schedule.policy_id && (
          <Typography variant="body2">Kept: until you delete it</Typography>
        )}
      </Stack>
      {schedule.policy_id && (
        <TextField
          select
          size="small"
          label="Keep the backup by"
          value={ruleId}
          onChange={(event) => onRule(event.target.value)}
          helperText={
            ruleId
              ? [
                  details
                    ? deletedWhenText(details)
                    : 'PMM deletes it when the rule does not keep it any more.',
                  nothingGoes,
                ]
                  .filter(Boolean)
                  .join(' ')
              : 'PMM keeps it until you delete it.'
          }
          slotProps={{ htmlInput: { 'data-testid': 'om-backup-rule' } }}
        >
          {(schedule.rules ?? []).map((rule) => (
            <MenuItem key={rule.rule_id} value={rule.rule_id}>
              Rule {rule.name}
              {rule.enabled ? '' : ' (off)'}
            </MenuItem>
          ))}
          <MenuItem value="">No rule</MenuItem>
        </TextField>
      )}
      <Typography variant="body2" color="text.secondary">
        PMM first checks every member and reads PBM again, and starts nothing if
        they are not ready. Once the backup runs, it cannot be stopped from PMM
        yet.
      </Typography>
      {readiness.errors.length > 0 && (
        <OmError
          placement="item"
          severity="warning"
          title="Could not read everything; PMM checks it when the backup starts"
          messages={readiness.errors}
        />
      )}
    </Stack>
  );
};

/** The dialog that takes a backup of a managed cluster once confirmed, or shows the one given, and follows it to its end. */
export const RunBackupDialog = ({
  clusterId,
  clusterName,
  operationId: openId = null,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  /** The backup operation to show; none asks before starting one. */
  operationId?: string | null;
  onClose: () => void;
}) => {
  const [operationId, setOperationId] = useState<string | null>(openId);
  const followed = useBackupOperation(operationId);
  const readiness = useBackupReadiness(clusterId);
  const trigger = useRunBackup();
  const schedule = useBackupSchedule(clusterId);
  const policies = useBackupPolicies();
  const [chosen, setChosen] = useState<string | null>(null);
  const rules = schedule.data?.rules ?? [];
  // A rule that is gone by now would be refused.
  const ruleId =
    chosen === '' || rules.some((rule) => rule.rule_id === chosen)
      ? (chosen ?? '')
      : (rules[0]?.rule_id ?? '');
  const details = policies.data
    ?.flatMap((policy) => policy.rules ?? [])
    .find((rule) => rule.rule_id === ruleId);
  const name = clusterName ?? 'this cluster';

  const onStart = () =>
    trigger.mutate(
      { clusterId, ruleId },
      {
        onSuccess: (response) => setOperationId(response.operation_id),
      }
    );

  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>Back up {clusterName ?? 'cluster'}</DialogTitle>
      <DialogContent dividers>
        {operationId ? (
          <BackupOperationView
            followed={followed}
            clusterId={clusterId}
            runningNote="A running backup cannot be stopped from PMM yet; PBM finishes it. You can close this dialog, and PMM goes on watching."
            succeededText={`The backup of ${name} is done. The list of backups shows its size and any warnings.`}
            cancelledText="The backup was cancelled before it started."
            abandonedText="The operation is abandoned. If PBM still runs the backup, it goes on without PMM watching it, and another one can start once it ends."
          />
        ) : (
          <Stack sx={{ gap: 1.5 }}>
            <RunBackupConfirm
              name={name}
              readiness={{
                ...readiness,
                read: readiness.read && !schedule.isPending,
                errors: [
                  ...readiness.errors,
                  ...(schedule.error ? [schedule.error.message] : []),
                ],
              }}
              schedule={schedule.data ?? {}}
              details={details}
              ruleId={ruleId}
              onRule={setChosen}
              onShowOpen={setOperationId}
            />
            {trigger.isError && (
              <OmError
                placement="item"
                title="Could not start the backup"
                messages={writeErrorText(
                  trigger.error,
                  'PMM did not answer, so it is not known whether the backup started.'
                )}
              />
            )}
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Close</Button>
        {operationId ? (
          <BackupOperationActions
            followed={followed}
            cancelLabel="Cancel backup"
            onClose={onClose}
          />
        ) : (
          <Button
            variant="contained"
            disabled={
              !readiness.read ||
              schedule.isPending ||
              readiness.refusal !== '' ||
              trigger.isPending
            }
            onClick={onStart}
            startIcon={
              trigger.isPending ? (
                <CircularProgress size={16} color="inherit" />
              ) : undefined
            }
          >
            {trigger.isPending ? 'Starting…' : 'Back up now'}
          </Button>
        )}
      </DialogActions>
    </Dialog>
  );
};

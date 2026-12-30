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

import { LinearProgress, Stack, Typography } from '@mui/material';
import { PBM_STEP_LABEL } from '../constants';
import { isOperationProgressing } from '../operationHooks';
import { pbmByClusterId, useClusterPbmSummaries } from '../pbmHooks';
import type { OmOperation, OmOperationStep, OmPbmMemberHost } from '../types';
import {
  OperationStepMatrix,
  stepMatrixProgress,
  type StepMatrixColumn,
  type StepMatrixRow,
} from './OperationStepMatrix';

/** Each backup-agent kind's steps in the order pmm-managed runs them. */
export const PBM_STEP_ROWS: Record<string, StepMatrixRow[]> = {
  'pbm.install': [
    { step: 'create_pbm_user', perMember: false },
    { step: 'pbm_install', perMember: true },
    { step: 'pbm_verify', perMember: false },
    { step: 'refresh_backup_state', perMember: false },
  ],
  'pbm.uninstall': [
    { step: 'pbm_records_check', perMember: false },
    { step: 'pbm_uninstall', perMember: true },
    { step: 'pbm_records_clean', perMember: false },
    { step: 'drop_pbm_user', perMember: false },
    { step: 'refresh_backup_state', perMember: false },
  ],
  'pbm.configure': [
    { step: 'pbm_verify', perMember: false },
    { step: 'pbm_fs_check', perMember: false },
    { step: 'pbm_config_apply', perMember: false },
    { step: 'refresh_backup_state', perMember: false },
  ],
  'backup.run': [
    { step: 'backup_preflight', perMember: false },
    { step: 'backup_start', perMember: false },
    { step: 'backup_observe', perMember: false },
    { step: 'backup_manifest', perMember: false },
    { step: 'refresh_backup_state', perMember: false },
  ],
  'backup.delete': [
    { step: 'backup_delete_check', perMember: false },
    { step: 'backup_delete', perMember: false },
    { step: 'backup_delete_verify', perMember: false },
    { step: 'refresh_backup_state', perMember: false },
  ],
  'restore.check': [
    { step: 'restore_inventory', perMember: false },
    { step: 'restore_write_block', perMember: false },
    { step: 'restore_preflight', perMember: false },
    { step: 'restore_compare', perMember: false },
  ],
  'restore.run': [
    { step: 'restore_inventory', perMember: false },
    { step: 'restore_preflight', perMember: false },
    { step: 'restore_ready', perMember: false },
    { step: 'restore_guard_on', perMember: false },
    { step: 'restore_start', perMember: false },
    { step: 'restore_observe', perMember: false },
    { step: 'restore_users', perMember: false },
    { step: 'restore_verify', perMember: false },
    { step: 'restore_guard_off', perMember: false },
    { step: 'refresh_backup_state', perMember: false },
  ],
  'cluster.allow_writes': [{ step: 'allow_writes', perMember: false }],
};

/** Steps only some plans run, a filesystem configure's shared-directory check: the operation says which once it runs one. */
const PBM_PLAN_STEPS = ['pbm_fs_check'];

/** A backup-agent operation's rows, each step only some plans run once the operation has one. */
export function pbmStepRows(
  kind: string,
  steps: OmOperationStep[]
): StepMatrixRow[] {
  return (PBM_STEP_ROWS[kind] ?? []).filter(
    (row) =>
      !PBM_PLAN_STEPS.includes(row.step) ||
      steps.some((step) => step.step === row.step)
  );
}

/** Step statuses after which a step no longer runs. */
const SETTLED_STEP = ['succeeded', 'failed'];

/** The steps to show: while the operation runs, a failure in a row after the one running is from before a resume, which runs that step again. */
function pbmShownSteps(
  rows: StepMatrixRow[],
  steps: OmOperationStep[],
  active: boolean
): OmOperationStep[] {
  const current = rows.findIndex((row) =>
    steps.some(
      (step) => step.step === row.step && !SETTLED_STEP.includes(step.status)
    )
  );
  if (!active || current < 0) {
    return steps;
  }
  const later = rows.slice(current + 1).map((row) => row.step);
  return steps.filter(
    (step) => step.status !== 'failed' || !later.includes(step.step)
  );
}

/**
 * The members a backup-agent operation steps on: every data-bearing member until a step after the
 * member steps starts, which proves every member step it planned was dispatched, then those it stepped on.
 */
export function pbmStepColumns(
  members: OmPbmMemberHost[],
  rows: StepMatrixRow[],
  steps: OmOperationStep[]
): StepMatrixColumn[] {
  const memberRow = rows.findIndex((row) => row.perMember);
  const pastMembers = steps.some(
    (step) => rows.findIndex((row) => row.step === step.step) > memberRow
  );
  const stepped = new Set(
    steps
      .filter((step) => step.target_kind === 'member')
      .map((step) => step.target_id)
  );
  return members
    .filter((member) => !pastMembers || stepped.has(member.member_id))
    .map((member) => ({ memberId: member.member_id, host: member.host }));
}

/** A backup-agent operation's steps on the cluster's members, with how many are done. */
export const PbmProgress = ({
  clusterId,
  operation,
  steps: allSteps,
}: {
  clusterId: string;
  operation: OmOperation;
  steps: OmOperationStep[];
}) => {
  const summaries = useClusterPbmSummaries();
  // One that succeeded under an earlier version may have had fewer steps.
  const rows = pbmStepRows(operation.kind, allSteps).filter(
    ({ step }) =>
      operation.status !== 'succeeded' ||
      allSteps.some((ran) => ran.step === step)
  );
  const active = isOperationProgressing(operation);
  const steps = pbmShownSteps(rows, allSteps, active);
  const members = pbmByClusterId(summaries.data).get(clusterId)?.members ?? [];
  const perMember = rows.some((row) => row.perMember);
  const columns = perMember ? pbmStepColumns(members, rows, steps) : [];

  if (rows.length === 0 || (perMember && columns.length === 0)) {
    return active ? <LinearProgress /> : null;
  }
  const { done, total } = stepMatrixProgress(columns, rows, steps);
  return (
    <Stack spacing={1}>
      <Typography variant="body2" color="text.secondary">
        {done} of {total} steps done.
      </Typography>
      <OperationStepMatrix
        columns={columns}
        rows={rows}
        steps={steps}
        labels={PBM_STEP_LABEL}
        active={active}
      />
    </Stack>
  );
};

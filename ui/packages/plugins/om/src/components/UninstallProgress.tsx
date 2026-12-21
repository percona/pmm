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

import { useMemo } from 'react';
import { Stack, Typography } from '@mui/material';
import { OPERATION_STATUS_LABEL, UNINSTALL_STEP_LABEL } from '../constants';
import {
  isOperationProgressing,
  useOmOperation,
  useUninstallReport,
} from '../operationHooks';
import type { OmOperation, OmOperationStep } from '../types';
import { OmError } from './OmError';
import {
  OperationStepMatrix,
  stepMatrixProgress,
  type StepMatrixRow,
} from './OperationStepMatrix';

/** Every uninstall step a member runs, in order, so the matrix shows the whole teardown from the start. */
const UNINSTALL_ROWS: StepMatrixRow[] = Object.keys(UNINSTALL_STEP_LABEL).map(
  (step) => ({ step, perMember: true })
);

/** Whether a step is on a member host, the only kind an uninstall plans. */
const isMemberStep = (step: OmOperationStep) => step.target_kind === 'member';

/** The sentence above the matrix: where the teardown is, or how it ended. */
function summaryLine(
  operation: OmOperation,
  done: number,
  total: number
): string {
  switch (operation.status) {
    case 'succeeded':
      return 'The cluster was removed.';
    case 'queued':
    case 'running':
    case 'cancelling':
      return total > 0
        ? `${done} of ${total} steps done.`
        : `${OPERATION_STATUS_LABEL[operation.status]}.`;
    default:
      return `The uninstall is ${OPERATION_STATUS_LABEL[operation.status].toLowerCase()}.`;
  }
}

/**
 * An uninstall's progress, as the Automations page's expanded row shows it.
 *
 * The teardown's own steps per member host: hosts are columns and steps are rows, so a
 * reader compares hosts at a glance and looks for the one cell that is not green. The
 * operation is read through the same query the readiness dialog used, so it keeps moving
 * while the operation does and stops once it settles.
 */
export const UninstallProgress = ({
  operation,
}: {
  operation: OmOperation;
}) => {
  const { data: detail } = useOmOperation(operation.id);
  const { data: report } = useUninstallReport(
    operation.id,
    true,
    operation.version
  );
  // The list row is as fresh as the list's poll; the detail query polls faster.
  const live = detail?.operation ?? operation;
  const steps = useMemo(
    () => (detail?.steps ?? []).filter(isMemberStep),
    [detail?.steps]
  );
  const columns = useMemo(
    () =>
      (report?.members ?? []).map((member) => ({
        memberId: member.member_id,
        host: member.host,
      })),
    [report?.members]
  );

  const { done, total } = stepMatrixProgress(columns, UNINSTALL_ROWS, steps);
  const failed = live.status === 'failed' || live.status === 'abandoned';
  const active = isOperationProgressing(live);

  return (
    <Stack spacing={1.5} sx={{ py: 1 }}>
      <Typography variant="body2">{summaryLine(live, done, total)}</Typography>
      {failed && (
        <OmError
          placement="item"
          title="The uninstall did not finish"
          messages={live.error_code ?? 'No reason was recorded.'}
        />
      )}
      <OperationStepMatrix
        columns={columns}
        rows={UNINSTALL_ROWS}
        steps={steps}
        labels={UNINSTALL_STEP_LABEL}
        active={active}
      />
    </Stack>
  );
};

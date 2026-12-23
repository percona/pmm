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

import {
  Box,
  CircularProgress,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
} from '@mui/material';
import { alpha } from '@mui/material/styles';
import CancelIcon from '@mui/icons-material/Cancel';
import CheckCircleIcon from '@mui/icons-material/CheckCircle';
import RadioButtonUncheckedIcon from '@mui/icons-material/RadioButtonUnchecked';
import type { OmOperationStep } from '../types';

/** An operation step's own status words, as a hover label. */
const STEP_STATUS_LABEL: Record<string, string> = {
  planned: 'Pending',
  dispatching: 'Starting',
  running: 'Running',
  succeeded: 'Succeeded',
  failed: 'Failed',
  unknown: 'Outcome unknown',
};

/** One row of the matrix: a step the operation runs on each member, or once for all of them. */
export interface StepMatrixRow {
  step: string;
  perMember: boolean;
}

/** One column of the matrix: a member, headed by its host. */
export interface StepMatrixColumn {
  memberId: string;
  host: string;
}

/** The latest attempt of a step, on the member when one is given, else on whatever single target the step has. */
export function latestStep(
  steps: OmOperationStep[],
  name: string,
  memberId: string | null
): OmOperationStep | undefined {
  let latest: OmOperationStep | undefined;
  for (const step of steps) {
    if (step.step !== name) {
      continue;
    }
    if (
      memberId !== null &&
      (step.target_kind !== 'member' || step.target_id !== memberId)
    ) {
      continue;
    }
    if (!latest || step.attempt > latest.attempt) {
      latest = step;
    }
  }
  return latest;
}

/** How many of the matrix's steps succeeded, of how many: a per-member step counts once per column. */
export function stepMatrixProgress(
  columns: StepMatrixColumn[],
  rows: StepMatrixRow[],
  steps: OmOperationStep[]
): { done: number; total: number } {
  let done = 0;
  let total = 0;
  for (const row of rows) {
    const targets = row.perMember
      ? columns.map((column) => column.memberId)
      : [null];
    for (const target of targets) {
      total += 1;
      if (latestStep(steps, row.step, target)?.status === 'succeeded') {
        done += 1;
      }
    }
  }
  return { done, total };
}

/** One step's icon: grey until it starts, a spinner while it runs or is re-probed, green or red once it settles. */
const StepStatusIcon = ({
  step,
  label,
  active,
}: {
  step: OmOperationStep;
  label: string;
  active: boolean;
}) => {
  const running =
    step.status === 'running' ||
    step.status === 'dispatching' ||
    (active && step.status === 'unknown');
  const text = `${label}: ${
    running
      ? STEP_STATUS_LABEL.running
      : (STEP_STATUS_LABEL[step.status] ?? step.status)
  }${step.attempt > 1 ? ` (attempt ${step.attempt})` : ''}`;
  return (
    <Tooltip title={text}>
      <Box
        aria-label={text}
        sx={{ display: 'inline-flex', verticalAlign: 'middle' }}
      >
        {step.status === 'succeeded' ? (
          <CheckCircleIcon fontSize="small" color="success" />
        ) : step.status === 'failed' ? (
          <CancelIcon fontSize="small" color="error" />
        ) : running ? (
          <CircularProgress size={16} />
        ) : (
          <RadioButtonUncheckedIcon
            fontSize="small"
            sx={{ color: 'text.disabled' }}
          />
        )}
      </Box>
    </Tooltip>
  );
};

/** A step not yet dispatched: the grey circle of a planned step, with a Pending hover label. */
const PendingStepIcon = ({ label }: { label: string }) => {
  const text = `${label}: ${STEP_STATUS_LABEL.planned}`;
  return (
    <Tooltip title={text}>
      <Box
        aria-label={text}
        sx={{ display: 'inline-flex', verticalAlign: 'middle' }}
      >
        <RadioButtonUncheckedIcon
          fontSize="small"
          sx={{ color: 'text.disabled' }}
        />
      </Box>
    </Tooltip>
  );
};

/** One cell: tinted as well as iconed when it failed, so a reader finds it first. */
const StepCell = ({
  step,
  label,
  active,
}: {
  step: OmOperationStep | undefined;
  label: string;
  active: boolean;
}) => (
  <TableCell
    align="center"
    sx={
      step?.status === 'failed'
        ? { bgcolor: (theme) => alpha(theme.palette.error.main, 0.12) }
        : undefined
    }
  >
    {step ? (
      <StepStatusIcon step={step} label={label} active={active} />
    ) : (
      <PendingStepIcon label={label} />
    )}
  </TableCell>
);

/** The one column of a matrix whose every step runs once for all members. */
const SHARED_COLUMNS: StepMatrixColumn[] = [{ memberId: '', host: 'Status' }];

/** An operation's steps with members' hosts as columns, a step run once for all of them shaded under every column; with no per-member step, one Status column. */
export const OperationStepMatrix = ({
  columns,
  rows,
  steps,
  labels,
  active,
}: {
  columns: StepMatrixColumn[];
  rows: StepMatrixRow[];
  steps: OmOperationStep[];
  labels: Record<string, string>;
  /** The operation still progresses, so an unknown step is one in flight. */
  active: boolean;
}) => {
  const perMember = rows.some((row) => row.perMember);
  if (perMember && columns.length === 0) {
    return null;
  }
  const shown = perMember ? columns : SHARED_COLUMNS;
  return (
    <TableContainer>
      <Table size="small">
        <TableHead>
          <TableRow>
            <TableCell>Step</TableCell>
            {shown.map((column) => (
              <TableCell key={column.memberId} align="center">
                {column.host}
              </TableCell>
            ))}
          </TableRow>
        </TableHead>
        <TableBody>
          {rows.map((row) => {
            const label = labels[row.step] ?? row.step;
            const shared = row.perMember
              ? undefined
              : latestStep(steps, row.step, null);
            return (
              <TableRow
                key={row.step}
                sx={
                  row.perMember || !perMember
                    ? undefined
                    : { bgcolor: 'action.hover' }
                }
              >
                <TableCell>{label}</TableCell>
                {shown.map((column) => (
                  <StepCell
                    key={column.memberId}
                    step={
                      row.perMember
                        ? latestStep(steps, row.step, column.memberId)
                        : shared
                    }
                    label={label}
                    active={active}
                  />
                ))}
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </TableContainer>
  );
};

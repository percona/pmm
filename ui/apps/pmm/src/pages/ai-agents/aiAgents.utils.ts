import { isAxiosError } from 'axios';
import { format } from 'date-fns';
import { TIME_FORMAT } from 'lib/constants';
import type { ApprovalStatus } from 'types/aiGovernance.types';
import { Messages } from './AiAgentsPage.messages';

export type StatusColor = 'success' | 'warning' | 'error' | 'default';

export const RCA_MAX_MINUTES = 24 * 60;

// nginx answers 502 or 504 while the governance container is absent or down.
const UNREACHABLE_STATUSES = [502, 503, 504];

/** FastAPI explains its errors in `detail`; nginx's role denial uses `message`. */
export const governanceErrorMessage = (error: unknown): string => {
  if (isAxiosError(error)) {
    const { response } = error;

    if (!response || UNREACHABLE_STATUSES.includes(response.status)) {
      return Messages.errors.unreachable;
    }

    const data: unknown = response.data;

    if (data && typeof data === 'object') {
      const { detail, message, error: text } = data as Record<string, unknown>;

      for (const candidate of [detail, message, text]) {
        if (typeof candidate === 'string' && candidate) {
          return candidate;
        }
      }
    }
  }

  return Messages.errors.generic;
};

/** Governance timestamps are Unix seconds. */
export const formatTime = (seconds: number | null | undefined): string =>
  seconds ? format(new Date(seconds * 1000), TIME_FORMAT) : '';

/** An approval request as the agent made it: `create_index(table=orders, column=customer_id)`. */
export const formatToolCall = (
  tool: string,
  args: Record<string, unknown>
): string =>
  `${tool}(${Object.entries(args)
    .map(
      ([key, value]) =>
        `${key}=${typeof value === 'string' ? value : JSON.stringify(value)}`
    )
    .join(', ')})`;

export const formatUsd = (value: number | null, digits: number): string =>
  value == null ? 'n/a' : value.toFixed(digits);

export const scoreColor = (score: number): StatusColor => {
  if (score >= 80) {
    return 'success';
  }
  if (score >= 50) {
    return 'warning';
  }
  return 'error';
};

export const recallColor = (recall: number): StatusColor =>
  recall >= 0.9 ? 'success' : 'error';

export const APPROVAL_STATUS_COLORS: Record<ApprovalStatus, StatusColor> = {
  pending: 'warning',
  approved: 'success',
  executed: 'success',
  rejected: 'error',
  failed: 'error',
};

export const isValidRcaWindow = (minutes: number): boolean =>
  Number.isInteger(minutes) && minutes >= 1 && minutes <= RCA_MAX_MINUTES;

import { isAxiosError } from 'axios';
import { format } from 'date-fns';
import { PMM_ASSISTANT_PATH, TIME_FORMAT } from 'lib/constants';
import type { ApprovalStatus, Incident } from 'types/aiGovernance.types';
import { Messages } from './AiAgentsPage.messages';

export type StatusColor = 'success' | 'warning' | 'error' | 'default';

// nginx answers 502 or 504 with an HTML page while pmm-managed is down; pmm-managed's own 502 carries a detail.
const UNREACHABLE_STATUSES = [502, 503, 504];

/** pmm-managed explains its errors in `detail`; nginx's role denial uses `message`. */
export const governanceErrorMessage = (error: unknown): string => {
  if (isAxiosError(error)) {
    const { response } = error;
    const data: unknown = response?.data;

    if (data && typeof data === 'object') {
      const { detail, message, error: text } = data as Record<string, unknown>;

      for (const candidate of [detail, message, text]) {
        if (typeof candidate === 'string' && candidate) {
          return candidate;
        }
      }
    }

    if (!response || UNREACHABLE_STATUSES.includes(response.status)) {
      return Messages.errors.unreachable;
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

const MAX_EVIDENCE = 8;
const MAX_TIMELINE = 15;

/** The PMM Assistant with the incident's analysis as context, so it starts from the evidence instead of from scratch. */
export const assistantRcaUrl = (incident: Incident): string => {
  const rc = incident.rootCause;
  const time = (ts: number) => new Date(ts * 1000).toISOString();
  const ask = [
    `PMM's root cause analysis of AI agents found this incident. Check the cause against PMM's data (agent and gateway traces, QAN, the SQL evals, vector recall), say whether you agree, and give the next steps.`,
    '',
    `Incident: ${incident.title} (${incident.status}, started ${time(incident.started)}${incident.resolved ? `, resolved ${time(incident.resolved)}` : ''})`,
    `What users see: ${incident.symptom}`,
    `Likely root cause (${rc.confidence} confidence): ${rc.layer} / ${rc.entity}: ${rc.summary}`,
    ...(rc.change ? [`Preceded by: ${rc.change}`] : []),
    `Suggested fix: ${rc.fix}`,
    `Agents affected: ${incident.affectedAgents.join(', ') || '-'}`,
    '',
    'Evidence:',
    ...incident.evidence.slice(0, MAX_EVIDENCE).map((e) => `- ${e}`),
    '',
    'Timeline (UTC):',
    ...incident.timeline
      .slice(0, MAX_TIMELINE)
      .map((e) => `- ${time(e.ts)} ${e.type}: ${e.text}`),
  ].join('\n');
  return `${PMM_ASSISTANT_PATH}?${new URLSearchParams({ ask })}`;
};

import { isAxiosError } from 'axios';
import { format } from 'date-fns';
import { PMM_ASSISTANT_PATH, TIME_FORMAT } from 'lib/constants';
import type {
  Approval,
  ApprovalStatus,
  Incident,
} from 'types/aiGovernance.types';
import { Messages } from './AiAgentsPage.messages';
import { stripSqlTags } from './shared/format';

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

export interface ApprovalSummary {
  kind: 'write' | 'ddl' | 'other';
  database: string;
  /** Why it waits for a person, in plain words. */
  reason: string;
  sql: string;
  /** The planner's estimate of the rows it would change, when the reason gives one. */
  rows: number | null;
}

const WRITE_VERBS = ['INSERT', 'UPDATE', 'DELETE', 'MERGE', 'COPY'];
const DDL_VERBS = ['CREATE', 'ALTER', 'DROP', 'TRUNCATE', 'GRANT', 'REVOKE'];
// pmm-managed's blast-radius hold: "UPDATE would touch about 19427 rows (more than 1000)".
const ROWS_REASON = /^(\w+) would touch about (\d+) rows \(more than (\d+)\)/i;

const str = (v: unknown) => (typeof v === 'string' ? v : '');

export const describeApproval = (a: Approval): ApprovalSummary => {
  const args = a.args;
  const database = str(args.database);

  if (a.tool === 'create_index') {
    const table = str(args.table);
    const column = str(args.column);
    return {
      kind: 'ddl',
      database,
      reason: Messages.approvals.reasons.index(table, column),
      sql: table && column ? `CREATE INDEX ON ${table} (${column})` : '',
      rows: null,
    };
  }

  const sql = stripSqlTags(str(args.sql));
  const verb = sql.split(/\s+/)[0]?.toUpperCase() ?? '';
  const kind = WRITE_VERBS.includes(verb)
    ? 'write'
    : DDL_VERBS.includes(verb)
      ? 'ddl'
      : 'other';
  const raw = str(args.reason);
  const rows = ROWS_REASON.exec(raw);

  return {
    kind,
    database,
    reason: rows
      ? Messages.approvals.reasons.rows(
          rows[1].toLowerCase(),
          Number(rows[2]),
          Number(rows[3])
        )
      : raw || Messages.approvals.reasons.generic,
    sql,
    rows: rows ? Number(rows[2]) : null,
  };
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

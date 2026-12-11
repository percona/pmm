import { formatUsd, stripSqlTags } from '../shared/format';
import { Messages } from './audit.messages';

/** The action as a person says it; an unknown code stays as it is. */
export const actionLabel = (action: string): string =>
  Messages.actions[action] ?? action;

export const resultLabel = (result: string): string =>
  Messages.results[result] ?? result.replace(/_/g, ' ');

export const parseDetail = (detail: string): Record<string, unknown> | null => {
  if (!detail.startsWith('{')) {
    return null;
  }
  try {
    const parsed: unknown = JSON.parse(detail);
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : null;
  } catch {
    return null;
  }
};

const SQL_PREVIEW = 90;
// Bookkeeping fields that say nothing to a reader of the log.
const QUIET = new Set(['trace_id', 'duration_ms', 'args', 'sql']);

const short = (v: unknown): string => {
  if (typeof v === 'string') {
    return v;
  }
  if (typeof v === 'number' || typeof v === 'boolean') {
    return String(v);
  }
  if (Array.isArray(v)) {
    return v.length ? v.map(short).join(', ') : 'none';
  }
  return '';
};

const label = (key: string) => key.replace(/_/g, ' ');

/** One readable line from the JSON detail: who it was for, the SQL, then what changed. */
export const summarizeDetail = (detail: string): string => {
  const o = parseDetail(detail);
  if (!o) {
    return detail;
  }

  const args =
    o.args && typeof o.args === 'object' && !Array.isArray(o.args)
      ? (o.args as Record<string, unknown>)
      : {};
  const sql = short(args.sql ?? o.sql);
  const parts: string[] = [];

  if (typeof o.acting_for === 'string' && o.acting_for) {
    parts.push(Messages.detail.forUser(o.acting_for));
  }
  if (sql) {
    const body = stripSqlTags(sql).replace(/\s+/g, ' ');
    parts.push(
      body.length > SQL_PREVIEW ? `${body.slice(0, SQL_PREVIEW)}…` : body
    );
  } else {
    const named = Object.entries(args)
      .filter(([k, v]) => k !== 'service_id' && short(v))
      .map(([k, v]) => `${label(k)} ${short(v)}`);
    parts.push(...named);
  }
  if (typeof o.rows === 'number') {
    parts.push(Messages.detail.rows(o.rows));
  }
  if (typeof o.approval_id === 'number') {
    parts.push(Messages.detail.approval(o.approval_id));
  }
  if (typeof o.max_budget === 'number') {
    parts.push(Messages.detail.budget(formatUsd(o.max_budget)));
  }
  for (const key of ['error', 'message']) {
    if (typeof o[key] === 'string' && o[key]) {
      parts.push(o[key] as string);
    }
  }

  if (!parts.length) {
    const changed = Object.entries(o)
      .filter(([k, v]) => !QUIET.has(k) && short(v) !== '')
      .slice(0, 4)
      .map(([k, v]) => `${label(k)}: ${short(v)}`);
    parts.push(...changed);
  }

  return parts.join(' · ') || detail;
};

export const prettyDetail = (detail: string): string => {
  const o = parseDetail(detail);
  return o ? JSON.stringify(o, null, 2) : detail;
};

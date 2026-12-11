import { format, formatDistanceToNowStrict } from 'date-fns';

export const formatUsd = (usd: number | null | undefined): string => {
  if (usd == null) {
    return '—';
  }
  if (usd !== 0 && Math.abs(usd) < 0.01) {
    return '<$0.01';
  }
  return `$${usd.toLocaleString('en-US', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })}`;
};

/** Short form for axes and KPIs: $1.2k. */
export const formatUsdShort = (usd: number): string => {
  if (usd === 0) {
    return '$0';
  }
  if (Math.abs(usd) >= 1000) {
    return `$${(usd / 1000).toFixed(usd >= 10_000 ? 0 : 1)}k`;
  }
  if (Math.abs(usd) >= 10) {
    return `$${Math.round(usd)}`;
  }
  return formatUsd(usd);
};

export const formatCount = (n: number | null | undefined): string =>
  n == null ? '—' : n.toLocaleString('en-US');

export const formatCompact = (n: number): string =>
  n.toLocaleString('en-US', { notation: 'compact', maximumFractionDigits: 1 });

/** A 0 to 1 rate as a percentage. */
export const formatPercent = (rate: number | null | undefined): string => {
  if (rate == null || !Number.isFinite(rate)) {
    return '—';
  }
  const pct = rate * 100;
  if (pct === 0) {
    return '0%';
  }
  return pct < 1 ? '<1%' : `${pct < 10 ? pct.toFixed(1) : Math.round(pct)}%`;
};

/** SQL without the leading tag comment agents put on it, which says who ran it rather than what it does. */
export const stripSqlTags = (sql: string) =>
  sql.replace(/^\s*(\/\*[\s\S]*?\*\/\s*)+/, '').trim() || sql;

export const formatDateTime = (ms: number | null | undefined): string =>
  ms ? format(new Date(ms), 'MMM d, HH:mm') : '—';

export const formatAgo = (ms: number | null | undefined): string =>
  ms ? formatDistanceToNowStrict(new Date(ms), { addSuffix: true }) : '—';

/** For narrow cells: 45 min ago, 3 h ago, 2 d ago. */
export const formatAgoShort = (ms: number | null | undefined): string => {
  if (!ms) {
    return '—';
  }
  const minutes = Math.max(0, (Date.now() - ms) / 60_000);
  if (minutes < 1) {
    return 'just now';
  }
  if (minutes < 60) {
    return `${Math.floor(minutes)} min ago`;
  }
  if (minutes < 48 * 60) {
    return `${Math.floor(minutes / 60)} h ago`;
  }
  return `${Math.floor(minutes / 1440)} d ago`;
};

export const formatMinutes = (minutes: number): string => {
  if (minutes < 60) {
    return `${Math.round(minutes)} min`;
  }
  const h = minutes / 60;
  return `${h < 10 ? h.toFixed(1) : Math.round(h)} h`;
};

export const formatMs = (ms: number | null | undefined): string => {
  if (ms == null) {
    return '—';
  }
  if (ms < 1000) {
    return `${Math.round(ms)} ms`;
  }
  const s = ms / 1000;
  return s < 60 ? `${s.toFixed(1)} s` : `${Math.round(s / 60)} min`;
};

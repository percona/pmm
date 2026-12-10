import { Problem, TimeWindow, View } from 'types/home.types';

export const RANGE_PRESETS = ['15m', '1h', '6h', '24h'];

const MIN_RANGE_MS = 5 * 60 * 1000;
const MAX_RANGE_MS = 24 * 60 * 60 * 1000;
const UNIT_MS: Record<string, number> = { m: 60000, h: 3600000 };

// Accepts what view.ParseRange in managed/services/home/view accepts: whole minutes or hours from 5m to 24h.
export function parseRange(expr: string): number | undefined {
  const match = /^(\d+)([mh])$/.exec(expr);
  if (!match) {
    return undefined;
  }
  const ms = Number(match[1]) * UNIT_MS[match[2]];
  return ms < MIN_RANGE_MS || ms > MAX_RANGE_MS ? undefined : ms;
}

// The window of a valid range, such as one of RANGE_PRESETS, ending at now.
export function resolveWindow(expr: string, now: Date): TimeWindow {
  const ms = parseRange(expr);
  if (ms === undefined) {
    throw new Error(`Invalid range '${expr}'`);
  }
  return { from: new Date(now.getTime() - ms), to: now };
}

// A view's own range, or undefined when it has none or the range is invalid.
export function ownRange(view: View): string | undefined {
  return view.range && parseRange(view.range) !== undefined
    ? view.range
    : undefined;
}

// The window a view is drawn over: its own range ending with the page's window, or the page's window.
export function viewWindow(view: View, page: TimeWindow): TimeWindow {
  const range = ownRange(view);
  return range ? resolveWindow(range, page.to) : page;
}

// Whether a view can be pinned, shared or followed up: the server refuses one without a title or blocks.
export function isCompleteView(view: View | null): view is View {
  return !!view && view.title.trim() !== '' && view.blocks.length > 0;
}

// How long ago since was, as '12 min', '3 h' or '3 d'; empty when since is not a date.
export function formatAgo(since: string, now: Date): string {
  const date = new Date(since);
  if (Number.isNaN(date.getTime())) {
    return '';
  }
  const minutes = Math.floor((now.getTime() - date.getTime()) / 60000);
  if (minutes < 1) {
    return 'just now';
  }
  if (minutes < 60) {
    return `${minutes} min`;
  }
  if (minutes < 24 * 60) {
    return `${Math.floor(minutes / 60)} h`;
  }
  return `${Math.floor(minutes / (24 * 60))} d`;
}

export function formatWrittenAt(writtenAt?: string): string {
  if (!writtenAt) {
    return '';
  }
  const date = new Date(writtenAt);
  if (Number.isNaN(date.getTime())) {
    return '';
  }
  return `written at ${date.toLocaleTimeString([], {
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })}`;
}

export function stepFor(w: TimeWindow): number {
  const seconds = (w.to.getTime() - w.from.getTime()) / 1000;
  return Math.max(15, Math.ceil(seconds / 200));
}

const trim = (n: number, digits: number) => String(Number(n.toFixed(digits)));

export function formatValue(value: number, unit?: string): string {
  switch (unit) {
    case 'percentunit':
      return `${trim(value * 100, 1)}%`;
    case 'percent':
      return `${trim(value, 1)}%`;
    case 'bytes': {
      const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
      let v = value;
      let i = 0;
      while (Math.abs(v) >= 1024 && i < units.length - 1) {
        v /= 1024;
        i++;
      }
      return `${trim(v, 1)} ${units[i]}`;
    }
    case 's':
      if (Math.abs(value) < 1) {
        return `${trim(value * 1000, 1)} ms`;
      }
      return `${trim(value, 2)} s`;
    case 'ms':
      return `${trim(value, 1)} ms`;
    default:
      break;
  }
  const abs = Math.abs(value);
  if (abs >= 1e9) {
    return `${trim(value / 1e9, 2)}B`;
  }
  if (abs >= 1e6) {
    return `${trim(value / 1e6, 2)}M`;
  }
  if (abs >= 1e3) {
    return `${trim(value / 1e3, 2)}k`;
  }
  return trim(value, 2);
}

const QAN_PATH = '/graph/d/pmm-qan/pmm-query-analytics';

function qanUrl(params: [string, string][]): string {
  params.sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0));
  return `${QAN_PATH}?${new URLSearchParams(params).toString()}`;
}

// Mirrors qanQueryURL in managed/services/mcp/links.go: parameters sorted by name.
export function qanQueryUrl(
  serviceName: string,
  queryid: string,
  w: TimeWindow,
  detailsTab?: 'explain'
): string {
  const params: [string, string][] = [
    ['from', String(w.from.getTime())],
    ['to', String(w.to.getTime())],
    ['var-service_name', serviceName],
    ['filter_by', queryid],
    ['query_selected', 'true'],
  ];
  if (detailsTab) {
    params.push(['details_tab', detailsTab]);
  }
  return qanUrl(params);
}

// QAN for a whole service over the window, with no query selected.
export function qanServiceUrl(serviceName: string, w: TimeWindow): string {
  return qanUrl([
    ['from', String(w.from.getTime())],
    ['to', String(w.to.getTime())],
    ['var-service_name', serviceName],
  ]);
}

// The first paragraph of a markdown text, and what follows it.
export function splitLead(markdown: string): { lead: string; rest: string } {
  const [lead, ...rest] = markdown.split(/\n\s*\n/);
  return { lead, rest: rest.join('\n\n') };
}

// Problems per group, grouped as the problem list colours them: critical and error, warning, everything else.
export function severityCounts(problems: Problem[]): {
  critical: number;
  warnings: number;
  notices: number;
} {
  const counts = { critical: 0, warnings: 0, notices: 0 };
  for (const { severity } of problems) {
    if (severity === 'critical' || severity === 'error') {
      counts.critical++;
    } else if (severity === 'warning') {
      counts.warnings++;
    } else {
      counts.notices++;
    }
  }
  return counts;
}

// The first sentence of a markdown text as plain text, cut to max characters with an ellipsis.
export function firstSentence(markdown: string, max = 160): string {
  const plain = markdown
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/^\s*(?:[-*+]|#{1,6}|\d+\.)\s+/gm, '')
    .replace(/[*`]/g, '')
    .replace(/(?<![A-Za-z0-9])_+(?=\S)|(?<=\S)_+(?![A-Za-z0-9])/g, '')
    .replace(/\s+/g, ' ')
    .trim();
  const sentence = /^.*?[.!?](?=\s|$)/.exec(plain)?.[0] ?? plain;
  return sentence.length > max ? `${sentence.slice(0, max - 1)}…` : sentence;
}

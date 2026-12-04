import { TimeWindow } from 'types/home.types';

export const RANGE_PRESETS = ['15m', '1h', '6h', '24h'];

const MIN_RANGE_MS = 5 * 60 * 1000;
const MAX_RANGE_MS = 24 * 60 * 60 * 1000;
const UNIT_MS: Record<string, number> = { m: 60000, h: 3600000 };

export function parseRange(expr: string): number {
  const match = /^(\d+)([mh])$/.exec(expr.trim());
  if (!match) {
    throw new Error(`Invalid range '${expr}'`);
  }
  const ms = Number(match[1]) * UNIT_MS[match[2]];
  if (ms < MIN_RANGE_MS || ms > MAX_RANGE_MS) {
    throw new Error(`Range '${expr}' must be between 5m and 24h`);
  }
  return ms;
}

export function resolveWindow(expr: string, now: Date): TimeWindow {
  return { from: new Date(now.getTime() - parseRange(expr)), to: now };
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
  params.sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0));
  const query = new URLSearchParams(params).toString();
  return `${QAN_PATH}?${query}`;
}

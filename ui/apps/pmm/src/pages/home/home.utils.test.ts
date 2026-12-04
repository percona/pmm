import { describe, expect, it } from 'vitest';
import {
  formatValue,
  parseRange,
  qanQueryUrl,
  resolveWindow,
  stepFor,
} from './home.utils';

describe('parseRange', () => {
  it('returns milliseconds', () => {
    expect(parseRange('15m')).toBe(900000);
    expect(parseRange('24h')).toBe(86400000);
  });

  it('throws outside 5m-24h', () => {
    expect(() => parseRange('4m')).toThrow();
    expect(() => parseRange('25h')).toThrow();
    expect(() => parseRange('abc')).toThrow();
  });
});

describe('resolveWindow', () => {
  it('ends now and starts a range earlier', () => {
    const now = new Date('2026-01-01T12:00:00Z');
    const w = resolveWindow('1h', now);
    expect(w.to).toEqual(now);
    expect(w.from).toEqual(new Date('2026-01-01T11:00:00Z'));
  });
});

describe('stepFor', () => {
  it('is max(15, ceil(seconds / 200))', () => {
    const to = new Date('2026-01-01T12:00:00Z');
    expect(stepFor({ from: new Date(to.getTime() - 3600000), to })).toBe(18);
    expect(stepFor({ from: new Date(to.getTime() - 900000), to })).toBe(15);
  });
});

describe('formatValue', () => {
  it('formats percentunit and bytes', () => {
    expect(formatValue(0.953, 'percentunit')).toBe('95.3%');
    expect(formatValue(1536, 'bytes')).toBe('1.5 KiB');
  });

  it('formats seconds, percent and plain numbers', () => {
    expect(formatValue(0.25, 's')).toBe('250 ms');
    expect(formatValue(12.34, 'percent')).toBe('12.3%');
    expect(formatValue(1234567)).toBe('1.23M');
    expect(formatValue(3)).toBe('3');
  });
});

describe('qanQueryUrl', () => {
  it('matches the shape of qanQueryURL in links.go', () => {
    const w = {
      from: new Date(1700000000000),
      to: new Date(1700003600000),
    };
    expect(qanQueryUrl('shop-mysql', 'QID-AAA', w)).toBe(
      '/graph/d/pmm-qan/pmm-query-analytics?filter_by=QID-AAA&from=1700000000000&query_selected=true&to=1700003600000&var-service_name=shop-mysql'
    );
    expect(qanQueryUrl('shop-mysql', 'QID-AAA', w, 'explain')).toBe(
      '/graph/d/pmm-qan/pmm-query-analytics?details_tab=explain&filter_by=QID-AAA&from=1700000000000&query_selected=true&to=1700003600000&var-service_name=shop-mysql'
    );
  });
});

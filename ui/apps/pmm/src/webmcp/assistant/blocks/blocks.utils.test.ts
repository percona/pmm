import { describe, expect, it } from 'vitest';
import { formatPeriod, formatValue, qanPath } from './blocks.utils';

describe('formatValue', () => {
  it.each([
    [0, 's', '0 s'],
    [2.274, 's', '2.27 s'],
    [0.0312, 's', '31.2 ms'],
    [0.0000001, 's', '0.1 µs'],
    [5400, 's', '1.5 h'],
    [250, 'ms', '250 ms'],
    [22.456, 'percent', '22.46%'],
    [0.25, 'percentunit', '25%'],
    [1536, 'bytes', '1.5 KiB'],
    [0, 'bytes', '0 B'],
    [1234567, 'short', '1.23M'],
    [-1500, 'short', '-1.5k'],
    [0.004567, 'short', '0.00457'],
    [205.4, 'ops', '205.4 ops/s'],
    [3, undefined, '3'],
  ] as const)('shows %d %s as %s', (value, unit, text) => {
    expect(formatValue(value, unit)).toBe(text);
  });
});

describe('formatPeriod', () => {
  const now = new Date('2026-12-30T14:20:00Z');
  const period = (from: string, to: string, fetchedAt = to) =>
    formatPeriod({ from, to, fetchedAt }, 'UTC', now);

  it('counts back from an answer given today', () => {
    expect(period('2026-12-30T08:05:00Z', '2026-12-30T14:05:00Z')).toBe(
      'Last 6 hours, until 14:05'
    );
    expect(period('2026-12-30T12:35:00Z', '2026-12-30T14:05:00Z')).toBe(
      'Last 1 hour 30 minutes, until 14:05'
    );
  });

  it('adds the date to an answer of another day', () => {
    expect(period('2026-12-22T14:05:00Z', '2026-12-29T14:05:00Z')).toBe(
      'Last 7 days, until Dec 29, 14:05'
    );
  });

  it('shows both ends of a period that ended before the answer', () => {
    expect(
      period(
        '2026-12-29T10:00:00Z',
        '2026-12-30T11:00:00Z',
        '2026-12-30T14:05:00Z'
      )
    ).toBe('Dec 29, 10:00 to 11:00');
  });

  it('shows one time for the data of one moment', () => {
    expect(period('2026-12-30T14:05:00Z', '2026-12-30T14:05:00Z')).toBe(
      'At 14:05'
    );
  });

  it("uses the user's time zone", () => {
    expect(
      formatPeriod(
        {
          from: '2026-12-30T13:05:00Z',
          to: '2026-12-30T14:05:00Z',
          fetchedAt: '2026-12-30T14:05:00Z',
        },
        'Asia/Kolkata',
        now
      )
    ).toBe('Last 1 hour, until 19:35');
  });
});

describe('qanPath', () => {
  it('links to a query over the period of the block', () => {
    expect(
      qanPath(
        {
          serviceName: 'db1',
          from: '2026-12-30T06:00:00.000Z',
          to: '2026-12-30T12:00:00.000Z',
        },
        '-39'
      )
    ).toBe(
      '/graph/d/pmm-qan/pmm-query-analytics?from=1798610400000&to=1798632000000&var-service_name=db1&filter_by=-39&query_selected=true'
    );
  });
});

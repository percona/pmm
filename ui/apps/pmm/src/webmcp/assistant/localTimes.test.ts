import { describe, expect, it } from 'vitest';
import { toLocalTime, withLocalTimes } from './localTimes';

describe('toLocalTime', () => {
  it.each([
    ['America/Montevideo', '2026-12-30T22:31:00-03:00'],
    ['Asia/Kolkata', '2026-12-31T07:01:00+05:30'],
    ['utc', '2026-12-31T01:31:00+00:00'],
  ])('writes the clock and the offset of %s', (timezone, local) => {
    expect(toLocalTime(new Date('2026-12-31T01:31:00Z'), timezone)).toBe(local);
  });
});

describe('withLocalTimes', () => {
  const toLocal = (result: string) =>
    withLocalTimes(result, 'America/New_York');

  it('converts the values and the texts of a JSON result', () => {
    const result = JSON.stringify({
      text: 'MySQL down | since 2026-12-31T01:31:00Z\n2026-12-31T01:32:00Z – 2026-12-31T01:33:00Z | last_seen=2026-12-31T01:34:00Z',
      structured: { starts_at: '2026-12-31T01:31:00Z', value: 12 },
    });

    expect(JSON.parse(toLocal(result))).toEqual({
      text: 'MySQL down | since 2026-12-30T20:31:00-05:00\n2026-12-30T20:32:00-05:00 – 2026-12-30T20:33:00-05:00 | last_seen=2026-12-30T20:34:00-05:00',
      structured: { starts_at: '2026-12-30T20:31:00-05:00', value: 12 },
    });
  });

  it('uses the offset that each time had, on both sides of a clock change', () => {
    expect(toLocal('2026-11-01T05:59:00Z to 2026-11-01T06:01:00Z')).toBe(
      '2026-11-01T01:59:00-04:00 to 2026-11-01T01:01:00-05:00'
    );
  });

  it('reads times with fractions of a second', () => {
    expect(toLocal('at 2026-12-31T01:31:00.250Z')).toBe(
      'at 2026-12-30T20:31:00-05:00'
    );
  });

  it.each([
    [
      'a literal of a query',
      JSON.stringify({ fingerprint: "a > '2026-12-31T01:31:00Z'" }),
    ],
    [
      'a date of a MongoDB query',
      JSON.stringify({ example: '{"$date":"2026-12-31T01:31:00Z"}' }),
    ],
    ['a link', 'https://pmm.test/graph/d/x?from=2026-12-31T01:31:00Z&to=now'],
    ['a time with an offset', 'since 2026-12-31T01:31:00+01:00'],
    ['what is not a time', 'since 2026-13-41T01:31:00Z'],
  ])('leaves %s as it is', (_name, result) => {
    expect(toLocal(result)).toBe(result);
  });
});

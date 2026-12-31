import type { TokenUsage } from 'types/assistant.types';
import { expect, it } from 'vitest';
import { lastDays, toDailyTokens } from './AssistantUsagePage.utils';

const usage = (inputTokens: number, outputTokens: number): TokenUsage => ({
  requests: 1,
  requestsWithoutCost: 0,
  inputTokens,
  cachedTokens: 0,
  outputTokens,
});

it.each([
  ['2026-12-30T00:00:00Z', 7, { from: '2026-12-24', to: '2026-12-30' }],
  ['2026-12-30T21:30:00-03:00', 7, { from: '2026-12-25', to: '2026-12-31' }],
  ['2027-01-02T23:59:59Z', 30, { from: '2026-12-04', to: '2027-01-02' }],
])('counts UTC days back from %s', (now, days, period) => {
  expect(lastDays(days, new Date(now))).toEqual(period);
});

it('has a 0 for each day without requests', () => {
  expect(
    toDailyTokens(
      [
        { day: '2026-12-28', usage: usage(100, 5) },
        { day: '2026-12-30', usage: usage(7, 0) },
      ],
      { from: '2026-12-27', to: '2026-12-30' }
    )
  ).toEqual([
    { timestamp: Date.UTC(2026, 11, 27), value: 0 },
    { timestamp: Date.UTC(2026, 11, 28), value: 105 },
    { timestamp: Date.UTC(2026, 11, 29), value: 0 },
    { timestamp: Date.UTC(2026, 11, 30), value: 7 },
  ]);
});

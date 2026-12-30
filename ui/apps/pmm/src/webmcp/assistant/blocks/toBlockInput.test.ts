import { describe, expect, it } from 'vitest';
import type { BlockSnapshot } from './blocks.types';
import { parseBlock } from './parseBlock';
import { parseSnapshot } from './parseSnapshot';
import {
  bars,
  problems,
  query,
  stat,
  timeseries,
  topQueries,
} from './testSnapshots';
import { hasFixedPeriod, toBlockInput } from './toBlockInput';

const withThreshold: BlockSnapshot = {
  ...timeseries,
  queries: [{ expr: 'rate(x[5m])', legend: '{{service_name}}' }],
  threshold: { expr: 'max_connections', label: 'Limit' },
};

const toJson = (snapshot: BlockSnapshot) =>
  JSON.stringify(toBlockInput(snapshot));

describe('toBlockInput', () => {
  it.each([withThreshold, stat, bars, topQueries, query])(
    'gives an input that draws the same $type block for the last time of that length',
    (snapshot) => {
      const now = new Date('2027-01-05T10:00:00Z');

      const { block, period } = parseBlock(JSON.parse(toJson(snapshot)), now);

      const {
        from: _,
        to: __,
        fetchedAt: ___,
        data: ____,
        ...given
      } = snapshot;
      expect(block).toEqual(given);
      expect(period).toEqual({
        from: new Date('2027-01-05T04:00:00Z'),
        to: now,
      });
      expect(hasFixedPeriod(toBlockInput(snapshot))).toBe(false);
    }
  );

  it('has only strings in its lists, which models copy without loss', () => {
    expect(toBlockInput(withThreshold)).toMatchObject({
      queries: ['rate(x[5m])'],
      legends: ['{{service_name}}'],
    });
  });

  it('has no data', () => {
    expect(toBlockInput(topQueries)).not.toHaveProperty('data');
    expect(toJson(topQueries)).not.toContain('SELECT');
  });

  it('keeps the two ends of a period that was over when the block was drawn', () => {
    const past = { ...stat, fetchedAt: '2026-12-30T14:06:00.000Z' };

    const input = toBlockInput(past);

    expect(input).toMatchObject({ period_from: stat.from, period_to: stat.to });
    expect(hasFixedPeriod(input)).toBe(true);
  });

  it.each([withThreshold, stat, bars, topQueries, query, problems])(
    'gives the same text for a $type block of a saved chat',
    (snapshot) => {
      const saved = parseSnapshot(JSON.parse(JSON.stringify(snapshot)));

      expect(saved && toJson(saved)).toBe(toJson(snapshot));
    }
  );
});

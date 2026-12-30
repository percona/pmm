import { describe, expect, it } from 'vitest';
import { z } from 'zod';
import { BLOCK_INPUT_SCHEMA, blockSchema, parseBlock } from './parseBlock';

const NOW = new Date('2026-12-30T12:00:00.500Z');
const stat = { type: 'stat', title: 'Uptime', query: 'up' };

const parse = (input: object) => parseBlock(input, NOW);

describe('parseBlock', () => {
  it.each([
    [
      {
        type: 'timeseries',
        title: ' Queries ',
        queries: ['a', 'b'],
        legends: ['{{x}}', ''],
        unit: 'ops',
        threshold: { value: 0, label: 'limit' },
      },
      {
        type: 'timeseries',
        title: 'Queries',
        queries: [{ expr: 'a', legend: '{{x}}' }, { expr: 'b' }],
        unit: 'ops',
        threshold: { value: 0, label: 'limit' },
      },
    ],
    [
      { type: 'timeseries', title: 'T', queries: ['a'] },
      { type: 'timeseries', title: 'T', queries: [{ expr: 'a' }] },
    ],
    // Some models send the queries like the blocks have them.
    [
      {
        type: 'timeseries',
        title: 'T',
        queries: [{ expr: 'a', legend: 'A' }, { expr: 'b' }],
      },
      {
        type: 'timeseries',
        title: 'T',
        queries: [{ expr: 'a', legend: 'A' }, { expr: 'b' }],
      },
    ],
    [stat, stat],
    [
      { type: 'bars', title: 'T', query: 'q', label_name: 'command' },
      {
        type: 'bars',
        title: 'T',
        query: 'q',
        labelName: 'command',
        limit: 10,
      },
    ],
    [
      { type: 'top_queries', title: 'T', service_name: 'db', limit: 3 },
      {
        type: 'top_queries',
        title: 'T',
        serviceName: 'db',
        orderBy: 'load',
        limit: 3,
      },
    ],
    [
      { type: 'top_queries', title: 'T', service_name: 'db' },
      {
        type: 'top_queries',
        title: 'T',
        serviceName: 'db',
        orderBy: 'load',
        limit: 5,
      },
    ],
    [
      { type: 'query', title: 'T', service_name: 'db', queryid: '-39' },
      { type: 'query', title: 'T', serviceName: 'db', queryid: '-39' },
    ],
    [
      { type: 'problems', title: 'T' },
      { type: 'problems', title: 'T', serviceName: undefined, limit: 5 },
    ],
  ])('reads %j', (input, block) => {
    expect(parse(input).block).toEqual(block);
  });

  it('ignores the parameters that the model sent empty', () => {
    expect(
      parse({ ...stat, unit: null, service_name: '', limit: null }).block
    ).toEqual(stat);
  });

  it.each([
    [
      { type: 'pie', title: 'T' },
      'type: must be one of timeseries, stat, bars, top_queries, query, problems',
    ],
    [{ ...stat, limit: 3 }, 'Unrecognized key: "limit"'],
    [
      { ...stat, title: 'a'.repeat(81) },
      'title: Too big: expected string to have <=80 characters',
    ],
    [
      { ...stat, query: 'a'.repeat(2001) },
      'query: Too big: expected string to have <=2000 characters',
    ],
    [
      { ...stat, unit: 'kg' },
      'unit: Invalid option: expected one of "s"|"ms"|"percent"|"percentunit"|"bytes"|"short"|"ops"',
    ],
    [
      { type: 'timeseries', title: 'T', queries: [] },
      'queries: Too small: expected array to have >=1 items',
    ],
    [
      {
        type: 'timeseries',
        title: 'T',
        queries: Array.from({ length: 5 }, () => ({ expr: 'up' })),
      },
      'queries: Too big: expected array to have <=4 items',
    ],
    [
      {
        type: 'timeseries',
        title: 'T',
        queries: [{ expr: 'up' }],
        threshold: { label: 'x' },
      },
      'threshold: needs either value or expr',
    ],
    [
      {
        type: 'timeseries',
        title: 'T',
        queries: [{ expr: 'up' }],
        threshold: { label: 'x', value: 1, expr: 'y' },
      },
      'threshold: needs either value or expr',
    ],
    [
      {
        type: 'bars',
        title: 'T',
        query: 'q',
        label_name: 'a-b',
        limit: 11,
      },
      'label_name: Invalid string: must match pattern /^[a-zA-Z_][a-zA-Z0-9_]*$/; limit: Too big: expected number to be <=10',
    ],
    [
      { type: 'query', title: 'T', service_name: 'db', queryid: "' OR 1" },
      'queryid: Invalid string: must match pattern /^[0-9A-Za-z_-]{1,64}$/',
    ],
    [
      { type: 'query', title: 'T', queryid: '1' },
      'service_name is missing, add it. Types top_queries and query: service name from pmm_inventory. Type problems, optional: keep the problems of this service.',
    ],
    [
      { type: 'timeseries', title: 'T', queries: [{}] },
      'queries.0.expr: Invalid input: expected string, received undefined',
    ],
    [
      { type: 'timeseries', title: 'T', legends: ['a'] },
      'queries is missing, add it. Type timeseries: 1 to 4 MetricsQL expressions on one axis, so in the same unit. Send the whole block, like this one: {"type":"timeseries","title":"Threads running","queries":["mysql_global_status_threads_running"],"legends":["{{service_name}}"]}',
    ],
  ])('refuses %j', (input, message) => {
    expect(() => parse(input)).toThrow(new Error(message));
  });

  it("says what is wrong without zod's global messages, as in a production build", () => {
    const { localeError } = z.config();
    z.config({ localeError: undefined });
    try {
      expect(() => parse({ ...stat, unit: 'kg' })).toThrow('expected one of');
    } finally {
      z.config({ localeError });
    }
  });

  it('gives examples that are right', () => {
    for (const type of ['timeseries', 'stat', 'bars']) {
      let error = '';
      try {
        parse({ type, title: 'T' });
      } catch (err) {
        error = String(err);
      }
      const example = JSON.parse(error.slice(error.indexOf('{"type"')));
      expect(parse(example).block.type).toBe(type);
    }
  });

  it('describes every parameter it reads', () => {
    const read = blockSchema.options.flatMap((option) =>
      Object.keys('in' in option ? option.in.shape : option.shape)
    );

    expect(Object.keys(BLOCK_INPUT_SCHEMA.properties).sort()).toEqual(
      [...new Set(read), 'legends', 'period_from', 'period_to'].sort()
    );
  });
});

describe('parseBlock period', () => {
  const period = (from?: string, to?: string) => {
    const { period } = parse({ ...stat, period_from: from, period_to: to });
    return [period.from.toISOString(), period.to.toISOString()];
  };

  it.each([
    [
      undefined,
      undefined,
      '2026-12-30T11:00:00.000Z',
      '2026-12-30T12:00:00.000Z',
    ],
    [
      'now-6h',
      undefined,
      '2026-12-30T06:00:00.000Z',
      '2026-12-30T12:00:00.000Z',
    ],
    [
      'NOW - 90m',
      'now',
      '2026-12-30T10:30:00.000Z',
      '2026-12-30T12:00:00.000Z',
    ],
    [
      undefined,
      'now-1d',
      '2026-12-29T11:00:00.000Z',
      '2026-12-29T12:00:00.000Z',
    ],
    [
      '2026-12-30T08:00:00+02:00',
      '2026-12-30T07:00:00Z',
      '2026-12-30T06:00:00.000Z',
      '2026-12-30T07:00:00.000Z',
    ],
    // The end is never in the future.
    [
      '2026-12-30T11:00:00Z',
      '2027-01-30T12:00:00Z',
      '2026-12-30T11:00:00.000Z',
      '2026-12-30T12:00:00.000Z',
    ],
    [
      'now-7d',
      undefined,
      '2026-12-23T12:00:00.000Z',
      '2026-12-30T12:00:00.000Z',
    ],
  ])('resolves %s to %s', (from, to, start, end) => {
    expect(period(from, to)).toEqual([start, end]);
  });

  it.each([
    [
      'yesterday',
      undefined,
      "period_from: invalid time 'yesterday': use RFC3339 (2026-09-14T10:00:00Z) or a relative expression such as now-1h",
    ],
    [
      undefined,
      '2026-12-30',
      "period_to: invalid time '2026-12-30': use RFC3339 (2026-09-14T10:00:00Z) or a relative expression such as now-1h",
    ],
    ['now-1h', 'now-2h', 'period_from must be before period_to and before now'],
    ['now-8d', undefined, 'the period can be at most 7 days'],
  ])('refuses %s to %s', (from, to, message) => {
    expect(() => period(from, to)).toThrow(new Error(message));
  });
});

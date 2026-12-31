import { api, grafanaApi } from 'api/api';
import { callMcpTool } from 'api/mcp';
import { AxiosError, type AxiosResponse } from 'axios';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { BlockSnapshot } from './blocks.types';
import { createShowBlockTool } from './showBlockTool';

vi.mock('api/api', () => ({
  api: { post: vi.fn() },
  grafanaApi: { get: vi.fn() },
}));

vi.mock('api/mcp');

const NOW = new Date('2026-12-30T12:00:00Z');
const END = NOW.getTime() / 1000;
const HOUR = 3600;

type Labels = Record<string, string>;
interface Answers {
  // Answers by the start of the wrapped expression, such as "topk_last(7".
  range?: Record<string, { labels: Labels; values: [number, string][] }[]>;
  instant?: Record<string, { labels: Labels; value: string }[]>;
}

const getMock = vi.mocked(grafanaApi.get);
const postMock = vi.mocked(api.post);

const series = (labels: Labels, ...values: number[]) => ({
  labels,
  values: values.map((value, i): [number, string] => [
    END - (values.length - 1 - i) * 15,
    String(value),
  ]),
});

const answerMetrics = ({ range = {}, instant = {} }: Answers) =>
  getMock.mockImplementation(async (url, config) => {
    if (url === '/frontend/settings') {
      return { data: { datasources: { Metrics: { uid: 'uid1' } } } };
    }
    const { query }: { query: string } = Object(config?.params);
    const find = <T>(answers: Record<string, T[]>) =>
      Object.entries(answers).find(([part]) => query.includes(part))?.[1] ?? [];
    const result = url.endsWith('query_range')
      ? find(range).map(({ labels, values }) => ({ metric: labels, values }))
      : find(instant).map(({ labels, value }) => ({
          metric: labels,
          value: [END, value],
        }));
    return { data: { data: { result } } };
  });

const metricsRequests = () =>
  getMock.mock.calls
    .filter(([url]) => url !== '/frontend/settings')
    .map(([url, config]) => ({ url, params: config?.params }));

const run = async (input: object, tool = createShowBlockTool()) => {
  const { output, forModel } = await tool.execute(
    { title: 'Title', ...input },
    { signal: new AbortController().signal }
  );
  return { output: output as BlockSnapshot, forModel };
};

const PERIOD = {
  from: '2026-12-30T11:00:00.000Z',
  to: '2026-12-30T12:00:00.000Z',
  fetchedAt: '2026-12-30T12:00:00.000Z',
};
const DREW = (type: string) =>
  `Drew the ${type} block, ${PERIOD.from} to ${PERIOD.to}.`;
const SEEN =
  'The user sees this block: write the one or two numbers that answer the question, not the rest of its data.';

beforeEach(() => {
  vi.useFakeTimers({ now: NOW, toFake: ['Date'] });
  getMock.mockReset();
  postMock.mockReset();
});

afterEach(() => vi.useRealTimers());

describe('timeseries', () => {
  const input = {
    type: 'timeseries',
    queries: [{ expr: 'rate(q[5m]) # note', legend: '{{service}}' }],
    unit: 'ops',
  };

  it('keeps the data, its period and a summary for the model', async () => {
    answerMetrics({
      range: {
        'rate(q': [
          series({ service: 'db1' }, 5, 1, 3),
          series({ service: 'db2' }, 20, 40, 10),
        ],
      },
    });

    const { output, forModel } = await run(input);

    expect(output).toEqual({
      ...input,
      title: 'Title',
      ...PERIOD,
      data: {
        series: [
          {
            name: 'db1',
            points: [
              [END - 30, 5],
              [END - 15, 1],
              [END, 3],
            ],
          },
          {
            name: 'db2',
            points: [
              [END - 30, 20],
              [END - 15, 40],
              [END, 10],
            ],
          },
        ],
        leftOut: 0,
        step: 15,
        threshold: undefined,
      },
    });
    expect(forModel).toBe(
      [
        DREW('timeseries'),
        '- db1: min 1 ops/s, avg 3 ops/s, max 5 ops/s, last 3 ops/s',
        '- db2: min 10 ops/s, avg 23.33 ops/s, max 40 ops/s, last 10 ops/s',
        SEEN,
      ].join('\n')
    );
    expect(metricsRequests()).toEqual([
      {
        url: 'datasources/proxy/uid/uid1/api/v1/query_range',
        params: {
          query: 'topk_last(7, (\nrate(q[5m]) # note\n))',
          start: END - HOUR,
          end: END,
          step: 15,
        },
      },
    ]);
  });

  it('asks for about 300 points of a longer period', async () => {
    answerMetrics({ range: { q: [series({}, 1)] } });

    const { output } = await run({ ...input, period_from: 'now-7d' });

    expect(metricsRequests()[0].params).toMatchObject({
      start: END - 7 * 24 * HOUR,
      step: 2016,
    });
    expect(output.data).toMatchObject({ step: 2016 });
  });

  it('drops samples outside the period and values that are not numbers', async () => {
    answerMetrics({
      range: {
        q: [
          {
            labels: { service: 'db1' },
            values: [
              [END - HOUR - 5, '1'],
              [END - 30, 'NaN'],
              [END - 15, '+Inf'],
              [END, '2'],
            ],
          },
          { labels: { service: 'db2' }, values: [[END, 'NaN']] },
        ],
      },
    });

    const { output } = await run(input);

    expect(output.data).toMatchObject({
      series: [{ name: 'db1', points: [[END, 2]] }],
    });
  });

  it('counts the series that one query has beyond the 7 shown', async () => {
    answerMetrics({
      range: {
        q: Array.from({ length: 7 }, (_, i) => series({ service: `${i}` }, i)),
      },
      instant: { 'count((': [{ labels: {}, value: '26' }] },
    });

    const { output, forModel } = await run(input);

    expect(output.data).toMatchObject({ leftOut: 19 });
    expect(forModel).toContain(
      '19 more series matched and are not shown: only the highest are.'
    );
    expect(metricsRequests()[1]).toEqual({
      url: 'datasources/proxy/uid/uid1/api/v1/query',
      params: { query: 'count((\nrate(q[5m]) # note\n))', time: END },
    });
  });

  it('orders the series by name, however the server orders them', async () => {
    answerMetrics({
      range: {
        q: ['db10', 'db2', 'db1'].map((service) => series({ service }, 1)),
      },
    });

    const { output } = await run({ ...input, queries: ['q'] });

    const data = (output as BlockSnapshot<'timeseries'>).data;
    expect(data.series.map(({ name }) => name)).toEqual(['db1', 'db2', 'db10']);
  });

  it('keeps the 7 series with the highest latest value of several queries', async () => {
    answerMetrics({
      range: {
        first: Array.from({ length: 6 }, (_, i) =>
          series({ service: `a${i}` }, 1000, i)
        ),
        second: Array.from({ length: 6 }, (_, i) =>
          series({ service: `b${i}` }, 0, 100 + i)
        ),
      },
    });

    const { output } = await run({
      ...input,
      queries: [
        { expr: 'first', legend: '{{service}}' },
        { expr: 'second', legend: '{{service}}' },
      ],
    });

    const data = (output as BlockSnapshot<'timeseries'>).data;
    expect(data.series.map(({ name }) => name)).toEqual([
      'a5',
      'b0',
      'b1',
      'b2',
      'b3',
      'b4',
      'b5',
    ]);
    expect(data.leftOut).toBe(5);
  });

  it.each([
    ['a legend with labels', '{{op}}', ['read', 'write']],
    ['a legend whose labels are the same', '{{node}}', ['n1 read', 'n1 write']],
    ['no legend', undefined, ['read', 'write']],
    ['a legend without labels', 'IO', ['IO read', 'IO write']],
  ])('names series by %s', async (_name, legend, names) => {
    answerMetrics({
      range: {
        q: [
          series({ job: 'x', agent_id: '1', node: 'n1', op: 'read' }, 1),
          series({ job: 'y', agent_id: '2', node: 'n1', op: 'write' }, 1),
        ],
      },
    });

    const { output } = await run({
      ...input,
      queries: [{ expr: 'q', legend }],
    });

    const data = (output as BlockSnapshot<'timeseries'>).data;
    expect(data.series.map(({ name }) => name)).toEqual(names);
  });

  it('names series by their IDs when no other label tells them apart', async () => {
    answerMetrics({
      range: {
        q: [
          series({ agent_id: 'a1', node: 'n1' }, 1),
          series({ agent_id: 'a2', node: 'n1' }, 1),
          series({ agent_id: 'a3', node: 'n2' }, 1),
        ],
      },
    });

    const { output } = await run({ ...input, queries: [{ expr: 'q' }] });

    expect(output.data).toMatchObject({
      series: [{ name: 'n1 a1' }, { name: 'n1 a2' }, { name: 'n2 a3' }],
    });
  });

  it('names a lone series without labels by the title', async () => {
    answerMetrics({ range: { q: [series({}, 1)] } });

    const { output } = await run({ ...input, queries: [{ expr: 'q' }] });

    expect(output.data).toMatchObject({ series: [{ name: 'Title' }] });
  });

  it('reads the threshold from its query', async () => {
    answerMetrics({
      range: { q: [series({}, 1)] },
      instant: { max_connections: [{ labels: {}, value: '151' }] },
    });

    const { output, forModel } = await run({
      ...input,
      threshold: { expr: 'max_connections', label: 'Limit' },
    });

    expect(output.data).toMatchObject({
      threshold: { value: 151, label: 'Limit' },
    });
    expect(forModel).toContain('Line Limit: 151 ops/s');
  });

  it('fails when one of its queries has no data', async () => {
    answerMetrics({ range: { good: [series({}, 1)] } });

    await expect(
      run({ ...input, queries: [{ expr: 'good' }, { expr: 'missing' }] })
    ).rejects.toThrow(new Error('query 2 returned no data in this period'));
  });

  it("fails with VictoriaMetrics' reason", async () => {
    answerMetrics({});
    getMock.mockResolvedValueOnce({
      data: { datasources: { Metrics: { uid: 'uid1' } } },
    });
    getMock.mockRejectedValueOnce(
      new AxiosError('Request failed', 'ERR_BAD_REQUEST', undefined, null, {
        data: {
          status: 'error',
          error:
            'error when executing query="topk_last(7, (\\nx((\\n))" on the time range (start=1, end=2, step=15000): unexpected token ""',
        },
      } as AxiosResponse)
    );

    await expect(run(input)).rejects.toThrow(
      new Error('the query failed: unexpected token ""')
    );
  });
});

describe('stat', () => {
  const input = { type: 'stat', query: 'up', unit: 'percent' };

  it('keeps the value at the end of the period and its trend', async () => {
    answerMetrics({
      range: { up: [series({}, 40, 50)] },
      instant: { up: [{ labels: {}, value: '51.5' }] },
    });

    const { output, forModel } = await run(input);

    expect(output.data).toEqual({
      value: 51.5,
      points: [
        [END - 15, 40],
        [END, 50],
      ],
      step: 15,
    });
    expect(forModel).toBe(
      [DREW('stat'), 'Value at the end: 51.5%', SEEN].join('\n')
    );
  });

  it.each([
    [[], 'the query returned no data at the end of the period'],
    [
      [
        { labels: { a: '1' }, value: '1' },
        { labels: { a: '2' }, value: '2' },
      ],
      'the query must return one series and returned several; aggregate it, for example with sum()',
    ],
  ])('fails on %j', async (up, message) => {
    answerMetrics({ instant: { up } });

    await expect(run(input)).rejects.toThrow(new Error(message));
  });
});

describe('bars', () => {
  const input = {
    type: 'bars',
    query: 'cmds',
    label_name: 'command',
    limit: 2,
  };
  const bar = (command: string, value: string) => ({
    labels: { command, value },
    value,
  });

  it('keeps the highest bars and counts the others', async () => {
    answerMetrics({
      instant: {
        'count((': [{ labels: {}, value: '7' }],
        cmds: [bar('insert', '10'), bar('select', '145')],
      },
    });

    const { output, forModel } = await run(input);

    expect(output.data).toEqual({
      bars: [
        { label: 'select', value: 145 },
        { label: 'insert', value: 10 },
      ],
      leftOut: 5,
    });
    expect(forModel).toBe(
      [
        DREW('bars'),
        '- select: 145',
        '- insert: 10',
        '5 more bars matched and are not shown: only the highest are.',
        SEEN,
      ].join('\n')
    );
    expect(metricsRequests()[0].params).toEqual({
      query: 'topk(2, (\ncmds\n))',
      time: END,
    });
  });

  it.each([
    [[], 'the query returned no data at the end of the period'],
    [[{ labels: {}, value: '1' }], 'some series have no label command'],
    [
      [bar('select', '1'), bar('select', '2')],
      'several series share a value of command; aggregate them, for example with sum by (command)',
    ],
    [[bar('select', '-1')], "bars can't show negative values; use timeseries"],
  ])('fails on %j', async (cmds, message) => {
    answerMetrics({ instant: { cmds } });

    await expect(run({ ...input, limit: 10 })).rejects.toThrow(
      new Error(message)
    );
  });
});

describe('top_queries', () => {
  const input = {
    type: 'top_queries',
    service_name: 'db1',
    order_by: 'latency',
    limit: 1,
  };

  it('keeps the queries, and tells the model their IDs without their text', async () => {
    postMock.mockResolvedValue({
      data: {
        totalRows: 131,
        rows: [
          { dimension: '', fingerprint: 'TOTAL' },
          {
            dimension: '-39',
            fingerprint: "SELECT 'secret'",
            metrics: {
              load: { stats: { sumPerSec: 0.5 } },
              numQueries: { stats: { sum: 1200 } },
              queryTime: { stats: { avg: 2.274 } },
            },
          },
        ],
      },
    });

    const { output, forModel } = await run(input);

    expect(output.data).toEqual({
      total: 131,
      queries: [
        {
          queryid: '-39',
          fingerprint: "SELECT 'secret'",
          load: 0.5,
          count: 1200,
          latency: 2.274,
        },
      ],
    });
    expect(forModel).toBe(
      [
        DREW('top_queries'),
        '- -39: load 0.5, avg 2.27 s, 1.2k calls',
        SEEN,
      ].join('\n')
    );
    expect(postMock).toHaveBeenCalledExactlyOnceWith(
      '/qan/metrics:getReport',
      {
        periodStartFrom: PERIOD.from,
        periodStartTo: PERIOD.to,
        groupBy: 'queryid',
        labels: [{ key: 'service_name', value: ['db1'] }],
        columns: ['load', 'num_queries', 'query_time'],
        orderBy: '-query_time',
        mainMetric: 'load',
        limit: 1,
      },
      { signal: expect.any(AbortSignal), disableNotifications: true }
    );
  });

  it('fails when only the total row comes back', async () => {
    postMock.mockResolvedValue({
      data: { rows: [{ dimension: '', metrics: {} }] },
    });

    await expect(run(input)).rejects.toThrow(
      new Error(
        'Query Analytics has no queries for the service db1 in this period'
      )
    );
  });
});

describe('query', () => {
  const input = { type: 'query', service_name: 'db1', queryid: '-39' };

  it('keeps the numbers of the query', async () => {
    postMock.mockResolvedValue({
      data: {
        fingerprint: 'SELECT 1',
        metrics: {
          numQueries: { rate: 0.1, sum: 1200 },
          queryTime: { rate: 0.5, sum: 100, avg: 2.274 },
          rowsExamined: {},
          rowsSent: { avg: 3 },
        },
      },
    });

    const { output, forModel } = await run(input);

    expect(output.data).toEqual({
      fingerprint: 'SELECT 1',
      load: 0.5,
      count: 1200,
      latency: 2.274,
      rowsExamined: undefined,
      rowsSent: 3,
    });
    expect(forModel).toBe(
      [DREW('query'), 'Load 0.5, avg 2.27 s, 1.2k calls', SEEN].join('\n')
    );
    expect(postMock).toHaveBeenCalledExactlyOnceWith(
      '/qan:getMetrics',
      {
        periodStartFrom: PERIOD.from,
        periodStartTo: PERIOD.to,
        groupBy: 'queryid',
        labels: [{ key: 'service_name', value: ['db1'] }],
        filterBy: '-39',
      },
      { signal: expect.any(AbortSignal), disableNotifications: true }
    );
  });

  it('fails when Query Analytics answers with nothing', async () => {
    postMock.mockResolvedValue({ data: {} });

    await expect(run(input)).rejects.toThrow(
      new Error(
        'Query Analytics has no query -39 for the service db1 in this period'
      )
    );
  });
});

describe('problems', () => {
  const callMock = vi.mocked(callMcpTool);
  const answer = (structured: object) =>
    callMock.mockResolvedValue({ text: '', structured });

  it('keeps what is wrong now, whatever the period', async () => {
    answer({
      problems: [
        {
          severity: 'warning',
          source: 'health',
          what: 'x'.repeat(100),
          service_name: 'db1',
        },
        { severity: 'notice', source: 'alert', what: 'Test alert' },
      ],
      page: { total: 5 },
      skipped: [{ source: 'advisor', reason: 'it failed' }],
    });

    const { output, forModel } = await run({
      type: 'problems',
      service_name: 'db1',
      limit: 2,
      period_from: 'now-6h',
    });

    const now = PERIOD.to;
    expect(output).toMatchObject({
      type: 'problems',
      serviceName: 'db1',
      from: now,
      to: now,
      fetchedAt: now,
      data: { total: 5, problems: [{ serviceName: 'db1' }, {}] },
    });
    expect(forModel).toBe(
      [
        `Drew the problems block, ${now} to ${now}.`,
        `- warning | ${'x'.repeat(59)}… | db1`,
        '- notice | Test alert',
        '3 more problems matched and are not shown: only the highest are.',
        'Not checked: Advisors (it failed).',
        SEEN,
      ].join('\n')
    );
    expect(callMock).toHaveBeenCalledExactlyOnceWith(
      'pmm_problems',
      { service_name: 'db1', limit: 2 },
      expect.any(AbortSignal)
    );
  });

  it('draws that nothing needs attention', async () => {
    answer({ problems: [], page: { total: 0 } });

    const { forModel } = await run({ type: 'problems' });

    expect(forModel).toContain('\nNo problems found.\n');
  });
});

describe('an answer', () => {
  const input = { type: 'stat', query: 'up' };

  it('has at most 8 blocks, without counting the failed ones', async () => {
    answerMetrics({ instant: { up: [{ labels: {}, value: '1' }] } });
    const tool = createShowBlockTool();

    await expect(run({ type: 'pie' }, tool)).rejects.toThrow('must be one of');
    for (let i = 0; i < 8; i++) {
      await run(input, tool);
    }

    await expect(run(input, tool)).rejects.toThrow(
      new Error('this answer already has 8 blocks, the most it can have')
    );
    await expect(run(input)).resolves.toBeDefined();
  });

  it('looks up the data source once', async () => {
    answerMetrics({ instant: { up: [{ labels: {}, value: '1' }] } });
    const tool = createShowBlockTool();

    await run(input, tool);
    await run(input, tool);

    expect(
      getMock.mock.calls.filter(([url]) => url === '/frontend/settings')
    ).toHaveLength(1);
  });

  it('gives the model about 1 KB for the largest chart', async () => {
    answerMetrics({
      range: {
        up: Array.from({ length: 7 }, (_, i) =>
          series({ name: `${i}-${'x'.repeat(200)}` }, 1234.56, 99.99)
        ),
      },
      instant: { 'count((': [{ labels: {}, value: '26' }] },
    });

    const { forModel } = await run({
      type: 'timeseries',
      queries: [{ expr: 'up' }],
      unit: 'ops',
    });

    expect(forModel.length).toBeLessThan(1400);
  });
});

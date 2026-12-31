import type { ChatMessagePart } from '@mui/x-chat/headless';
import { describe, expect, it } from 'vitest';
import {
  groupSteps,
  groupText,
  servicesFromParts,
  sourcesFromParts,
  stepLabel,
} from './steps';
import type { ToolStep } from './steps.types';

const WINDOW = {
  period_from: '2026-12-29T10:00:00Z',
  period_to: '2026-12-29T11:00:00Z',
};
const FROM = Date.parse(WINDOW.period_from);
const TO = Date.parse(WINDOW.period_to);
const QAN = '/graph/d/pmm-qan/pmm-query-analytics';
const PMM = 'https://pmm.example.com';

let calls = 0;
const call = (
  toolName: string,
  input: object = {},
  outcome: object = { state: 'input-available' }
) =>
  ({
    type: 'tool',
    toolInvocation: { toolCallId: `c${calls++}`, toolName, input, ...outcome },
  }) as ChatMessagePart;

const done = (structured: object) => ({
  state: 'output-available',
  output: { text: 'text', structured },
});

const toolSteps = (...args: Parameters<typeof sourcesFromParts>) =>
  sourcesFromParts(...args) as ToolStep[];

const stepOf = (...args: Parameters<typeof call>) =>
  toolSteps([call(...args)])[0];

describe('labels', () => {
  it.each<[string, object, string]>([
    ['pmm_version', {}, 'Checked the PMM version'],
    ['pmm_inventory', {}, 'Listed the services'],
    ['pmm_catalog', {}, 'Looked up the metrics catalog'],
    ['pmm_list_metrics', {}, 'Looked up metric names'],
    ['pmm_query_metrics', { query: 'up' }, 'Read metrics'],
    [
      'pmm_service_health',
      { service_name: 'db1' },
      'Checked the health of db1',
    ],
    [
      'pmm_top_queries',
      { service_name: 'db1' },
      'Looked up the top queries of db1',
    ],
    [
      'pmm_top_queries',
      { service_name: 'db1', order_by: 'avg_query_time' },
      'Looked up the slowest queries of db1',
    ],
    [
      'pmm_top_queries',
      { order_by: 'count' },
      'Looked up the most frequent queries',
    ],
    [
      'pmm_query_detail',
      { service_name: 'db1' },
      'Read the details of a query on db1',
    ],
    ['pmm_get_explain', {}, 'Got the execution plan of a query'],
    [
      'pmm_get_schema',
      { service_name: 'db1' },
      'Read table definitions of db1',
    ],
    [
      'pmm_get_config',
      { service_name: 'db1' },
      'Read the configuration of db1',
    ],
    [
      'pmm_client_connections',
      { service_name: 'db1' },
      'Read the client connections of db1',
    ],
    ['pmm_alerts', {}, 'Checked the alerts'],
    ['pmm_ui_current_view', {}, 'Looked at the page you have open'],
    [
      'pmm_ui_navigate',
      { target: `${QAN}?from=now-1h` },
      'Opened Query Analytics',
    ],
    [
      'pmm_ui_navigate',
      { target: '/graph/d/mysql-instance-summary' },
      'Opened a dashboard',
    ],
    ['pmm_ui_navigate', { target: '/settings' }, 'Opened a page of PMM'],
    ['pmm_ui_create_page', { title: 'Overview' }, 'Made a page: Overview'],
    ['pmm_ui_edit_page', {}, 'Changed the open page'],
    ['pmm_ui_open_query', {}, 'Opened a query in Query Analytics'],
    ['pmm_ui_set_time_range', {}, 'Changed the time range'],
    ['pmm_problems', {}, 'Checked what needs attention'],
    [
      'pmm_problems',
      { service_name: 'db1' },
      'Checked what needs attention on db1',
    ],
    [
      'pmm_ui_guide',
      { topic: 'slow_query' },
      'Followed the guide: slow queries',
    ],
    ['pmm_ui_guide', { topic: 'other' }, 'Followed the guide: other'],
    [
      'pmm_ui_navigate',
      { target: '/graph/alerting/grafana/u1/view' },
      'Opened an alert rule',
    ],
    [
      'pmm_ui_show_block',
      { type: 'problems', title: 'Now' },
      'Showed what needs attention: Now',
    ],
    [
      'pmm_ui_show_block',
      { type: 'bars', title: 'Load' },
      'Drew a chart: Load',
    ],
    [
      'pmm_ui_show_block',
      { type: 'stat', title: 'Uptime' },
      'Showed a number: Uptime',
    ],
  ])('says what %s did with %o', (tool, input, label) => {
    const step = stepOf(tool, input, done({ page: { total: 1 } }));

    expect(stepLabel(step)).toBe(label);
  });

  it('says what a call is doing while it runs or when it failed', () => {
    const parts = [call('pmm_query_metrics')];

    expect(toolSteps(parts, { streaming: true }).map(stepLabel)).toEqual([
      'Reading metrics',
    ]);
    expect(toolSteps(parts).map(stepLabel)).toEqual(['Reading metrics']);
  });

  it.each([
    ['its title', new Map([['pmm_new_tool', 'What needs attention']])],
    ['its name without the prefix', new Map<string, string>()],
  ])('names an unknown tool by %s', (_name, titles) => {
    const [step] = toolSteps([call('pmm_new_tool')], { titles });

    expect(stepLabel(step)).toBe(titles.get('pmm_new_tool') ?? 'New tool');
  });

  it('names services and queries that a call gives by ID', () => {
    const [, , explain] = toolSteps([
      call(
        'pmm_inventory',
        {},
        done({ services: [{ service_id: 's1', service_name: 'db1' }] })
      ),
      call(
        'pmm_top_queries',
        { service_id: 's1' },
        done({
          rows: [{ fingerprint: 'SELECT 1', query_ref: { queryid: 'Q1' } }],
        })
      ),
      call('pmm_get_explain', { service_id: 's1', queryid: 'Q1' }),
    ]);

    expect(stepLabel(explain)).toBe(
      'Getting the execution plan of a query on db1'
    );
    expect(explain.code).toBe('SELECT 1');
  });
});

it('names the service and the query that a problem named', () => {
  const [, detail] = toolSteps([
    call(
      'pmm_problems',
      {},
      done({
        problems: [
          {
            service_id: 's1',
            service_name: 'db1',
            queryid: 'Q1',
            query: 'SELECT 1',
          },
        ],
      })
    ),
    call('pmm_query_detail', { service_id: 's1', queryid: 'Q1' }),
  ]);

  expect(stepLabel(detail)).toBe('Reading the details of a query on db1');
  expect(detail.code).toBe('SELECT 1');
});

describe('states', () => {
  it.each<[string, object, object]>([
    [
      'an error that a tool returned',
      {
        state: 'output-available',
        output: {
          error: 'invalid_input',
          message: 'error: invalid_input\nthe query does not parse',
        },
      },
      { state: 'failed', reason: 'the query does not parse' },
    ],
    [
      'an error that a tool threw',
      { state: 'output-error', errorText: 'Error: the query failed' },
      { state: 'failed', reason: 'the query failed' },
    ],
    [
      'no series',
      done({
        total_series: 0,
        hint: 'The query returned no series. Check names with pmm_inventory.',
      }),
      { state: 'empty', reason: 'The query returned no series.' },
    ],
    ['no rows', done({ page: { total: 0 } }), { state: 'empty' }],
    [
      'no data for any signal',
      done({ signals: [{ no_data: true }, { no_data: true }] }),
      { state: 'empty' },
    ],
    [
      'data for one signal',
      done({ signals: [{ no_data: true }, { last: 1 }] }),
      { state: 'done' },
    ],
    ['an answer that ended first', {}, { state: 'stopped' }],
  ])('reads %s', (_name, outcome, expected) => {
    expect(stepOf('pmm_query_metrics', {}, outcome)).toMatchObject(expected);
  });

  it('cuts a long reason', () => {
    const { reason } = stepOf(
      'pmm_version',
      {},
      { state: 'output-error', errorText: 'x'.repeat(5000) }
    );

    expect(reason).toHaveLength(300);
  });
});

describe('periods', () => {
  it.each<[string, object, object, object]>([
    [
      'the window of the result',
      { period_from: 'now-1h' },
      done({ window: WINDOW }),
      { from: WINDOW.period_from, to: WINDOW.period_to },
    ],
    [
      'the input of a call without a window',
      { period_from: 'now-6h' },
      {},
      { from: 'now-6h', to: 'now' },
    ],
    [
      'milliseconds',
      { from: String(FROM), to: String(TO) },
      {},
      { from: '2026-12-29T10:00:00.000Z', to: '2026-12-29T11:00:00.000Z' },
    ],
  ])('come from %s', (_name, input, outcome, period) => {
    expect(stepOf('pmm_query_metrics', input, outcome).period).toEqual(period);
  });
});

describe('pages', () => {
  const ref = { queryid: 'Q1', service_id: 's1', ...WINDOW };

  it.each([
    'pmm_top_queries',
    'pmm_query_detail',
    'pmm_get_explain',
    'pmm_get_config',
  ])('links %s to the Query Analytics address of its result', (tool) => {
    const step = stepOf(
      tool,
      {},
      done({ pmm_url: `${PMM}${QAN}?var-service_name=db1` })
    );

    expect(step.page).toEqual({
      label: 'Open in Query Analytics',
      path: `${QAN}?var-service_name=db1`,
    });
  });

  it('links problems to the page that lists them', () => {
    expect(
      stepOf('pmm_problems', {}, done({ page: { total: 1 } })).page
    ).toEqual({ label: 'Open the full list', path: '/home' });
  });

  it.each(['pmm_ui_create_page', 'pmm_ui_edit_page'])(
    'links %s to the page',
    (name) => {
      const output = { page_id: 'p1', title: 'Overview' };
      expect(
        stepOf(name, {}, { state: 'output-available', output }).page
      ).toEqual({ label: 'Open the page', path: '/assistant/pages/p1' });
      expect(
        stepOf(
          name,
          {},
          { state: 'output-available', output: { page_id: '../x', title: '' } }
        ).page
      ).toBeUndefined();
    }
  );

  it('links a search of investigations to their page', () => {
    const step = stepOf(
      'pmm_ui_find_investigations',
      { service_name: 'db1' },
      { state: 'output-available', output: { investigations: [{}] } }
    );

    expect(stepLabel(step)).toBe('Searched the saved investigations of db1');
    expect(step.page).toEqual({
      label: 'Open the investigations',
      path: '/assistant/investigations',
    });
  });

  it('links a schema to the query it is about', () => {
    const step = stepOf(
      'pmm_get_schema',
      { service_name: 'db1' },
      done({ query_ref: ref, tables: [{ name: 't1' }, { name: 't2' }] })
    );

    const { path } = step.page as { path: string };
    const url = new URL(path, PMM);
    expect(url.pathname).toBe(QAN);
    expect(Object.fromEntries(url.searchParams)).toMatchObject({
      filter_by: 'Q1',
      from: String(FROM),
      to: String(TO),
      'var-service_name': 'db1',
    });
    expect(step.code).toBe('t1, t2');
  });

  it.each<[string, object, object]>([
    [
      'a range',
      { total_series: 1, window: WINDOW },
      { from: '2026-12-29T10:00:00.000Z', instant: false },
    ],
    [
      'an instant',
      { total_series: 1, series: [{ last_at: WINDOW.period_to }] },
      { from: '2026-12-29T10:00:00.000Z', instant: true },
    ],
  ])('links metrics of %s to Explore', (_name, result, explore) => {
    const step = stepOf('pmm_query_metrics', { query: 'up' }, done(result));

    expect(step.page).toEqual({
      label: 'Open in Explore',
      explore: { exprs: ['up'], to: '2026-12-29T11:00:00.000Z', ...explore },
    });
  });

  it('links service health and connections to the dashboard, and alerts to their rules', () => {
    const dashboard = '/graph/d/mysql-instance-summary?var-service_name=db1';

    expect(
      stepOf('pmm_service_health', {}, done({ pmm_url: PMM + dashboard })).page
    ).toEqual({ label: 'Open the dashboard', path: dashboard });
    expect(
      stepOf('pmm_client_connections', {}, done({ pmm_url: PMM + dashboard }))
        .page
    ).toEqual({ label: 'Open the dashboard', path: dashboard });
    expect(stepOf('pmm_alerts', {}, done({ page: { total: 0 } })).page).toEqual(
      { label: 'Open the alert rules', path: '/graph/alerting/list' }
    );
  });

  it('links a block to the page of its card', () => {
    const output = {
      type: 'stat',
      query: 'up',
      from: WINDOW.period_from,
      to: WINDOW.period_to,
    };

    expect(
      stepOf(
        'pmm_ui_show_block',
        { type: 'stat', title: 'Up', query: 'up' },
        { state: 'output-available', output }
      ).page
    ).toMatchObject({
      label: 'Open in Explore',
      explore: {
        exprs: ['up'],
        from: WINDOW.period_from,
        to: WINDOW.period_to,
      },
    });
  });

  it.each([
    'https://evil.example/phish',
    'javascript:alert(1)',
    `${PMM}/graph/logout`,
    42,
  ])('refuses the link %s of a result', (pmm_url) => {
    for (const tool of ['pmm_top_queries', 'pmm_service_health']) {
      expect(stepOf(tool, {}, done({ pmm_url })).page).toBeUndefined();
    }
  });

  it('keeps only the path of a link to another host', () => {
    const pmm_url = `https://evil.example${QAN}?from=1`;

    expect(stepOf('pmm_top_queries', {}, done({ pmm_url })).page).toEqual({
      label: 'Open in Query Analytics',
      path: `${QAN}?from=1`,
    });
  });

  it('links no failed call and no tool without a page', () => {
    const failed = {
      state: 'output-available',
      output: { error: 'internal', message: 'x' },
    };

    expect(stepOf('pmm_alerts', {}, failed).page).toBeUndefined();
    expect(stepOf('pmm_inventory', {}, done({})).page).toBeUndefined();
  });
});

it('survives inputs and outputs of any shape', () => {
  const parts = [null, 'x', 7, [], { structured: null }, { rows: [null] }].map(
    (value) =>
      call('pmm_top_queries', value as object, {
        state: 'output-available',
        output: value,
      })
  );

  expect(sourcesFromParts(parts)).toHaveLength(6);
});

it('keeps the reasoning of the model in its place', () => {
  const parts = [
    { type: 'reasoning', text: 'First, the version.', state: 'done' },
    call('pmm_version'),
    { type: 'reasoning', text: ' ' },
    { type: 'text', text: 'Hello' },
    { type: 'reasoning', text: 'And now', state: 'streaming' },
  ] as ChatMessagePart[];

  expect(sourcesFromParts(parts, { streaming: true })).toMatchObject([
    { type: 'reasoning', text: 'First, the version.', state: 'done' },
    { type: 'tool' },
    { type: 'reasoning', text: 'And now', state: 'running' },
  ]);
});

it('joins calls in a row that say the same', () => {
  const failed = { state: 'output-error', errorText: 'x' };
  const groups = groupSteps(
    toolSteps([
      call('pmm_query_metrics', {}, failed),
      call('pmm_query_metrics', {}, done({})),
      call('pmm_alerts', {}, failed),
      call('pmm_query_metrics', {}, done({ total_series: 0 })),
    ])
  );

  expect(groups.map(groupText)).toEqual([
    'Read metrics ×2 · 1 retried',
    'Checking the alerts · Failed',
    'Read metrics · Nothing found',
  ]);
});

describe('servicesFromParts', () => {
  it('names the services of the calls that got an answer', () => {
    expect(
      servicesFromParts([
        call(
          'pmm_inventory',
          {},
          done({ services: [{ service_id: 's1', service_name: 'db1' }] })
        ),
        call(
          'pmm_top_queries',
          { service_id: 's1' },
          done({ rows: [{ queryid: 'Q1' }] })
        ),
        call('pmm_service_health', { service_name: 'db2' }, done({ up: 1 })),
        call(
          'pmm_service_health',
          { service_name: 'typo' },
          { state: 'output-error', errorText: 'not found' }
        ),
      ])
    ).toEqual(['db1', 'db2']);
  });
});

describe('values that a tool or a stored chat should not have', () => {
  // String() throws for it.
  const hostile = { toString: null };
  const names = [
    ...['service_name', 'service_id', 'queryid', 'query', 'queries', 'search'],
    ...['period_from', 'period_to', 'from', 'to', 'target', 'topic', 'type'],
    ...['title', 'order_by', 'tables', 'filter', 'pmm_url', 'window', 'series'],
    ...['services', 'rows', 'problems', 'hint', 'note', 'error', 'message'],
    ...['last_at', 'expr', 'name', 'fetchedAt', 'page', 'signals'],
  ];
  const all = (value: unknown) =>
    Object.fromEntries(names.map((name) => [name, value]));
  const tools = [
    ...['pmm_list_metrics', 'pmm_query_metrics', 'pmm_service_health'],
    ...['pmm_top_queries', 'pmm_query_detail', 'pmm_get_explain'],
    ...['pmm_get_schema', 'pmm_get_config', 'pmm_problems', 'pmm_ui_guide'],
    ...['pmm_ui_find_investigations', 'pmm_ui_navigate', 'pmm_ui_open_query'],
    ...['pmm_ui_show_block', 'pmm_client_connections', 'pmm_other'],
  ];

  it.each([
    ['objects', hostile],
    ['lists', [hostile]],
    ['lists of objects', [all(hostile)]],
    ['fields', all(hostile)],
    ['numbers', 1],
  ])('do not break the steps: %s', (_name, value) => {
    for (const tool of tools) {
      const input = all(value);
      // The page's own tool gives a checked block or nothing.
      const result = tool === 'pmm_ui_show_block' ? {} : all(value);

      const step = stepOf(tool, input, done(result));

      expect(stepLabel(step)).toEqual(expect.any(String));
      expect(step.code ?? '').toEqual(expect.any(String));
      stepOf(tool, input, { state: 'output-error', errorText: value });
    }
  });
});

describe('a long service name', () => {
  const name = `db-${'x'.repeat(100)}`;
  const query_ref = { queryid: 'Q1', service_id: 's1', ...WINDOW };
  const parts = [
    call(
      'pmm_inventory',
      {},
      done({ services: [{ service_id: 's1', service_name: name }] })
    ),
    call('pmm_query_detail', { service_id: 's1' }, done({ query_ref })),
  ];

  it('is cut only where it shows', () => {
    const [, detail] = toolSteps(parts);

    expect(stepLabel(detail)).toBe(
      `Read the details of a query on ${name.slice(0, 79)}…`
    );
    const { path } = detail.page as { path: string };
    expect(new URL(path, PMM).searchParams.get('var-service_name')).toBe(name);
    expect(servicesFromParts(parts)).toEqual([name]);
  });
});

import {
  frameRows,
  getRunSpans,
  isTraceId,
  listAgentRuns,
  listRunsSql,
  OTEL_DATASOURCE,
  runSpansSql,
  SAFE_RESOURCE_ATTRIBUTES,
  SAFE_SPAN_ATTRIBUTES,
  toRunSummary,
} from './agentRuns';

const { post } = vi.hoisted(() => ({ post: vi.fn() }));

vi.mock('./api', () => ({ grafanaApi: { post } }));

const TRACE = '3b63d7488cc6aadec50789d4beb686ef';

// Keys that hold what a person typed, what a model answered or what a tool returned.
const PROMPT_KEYS = [
  'user_prompt',
  'user_prompt_length',
  'prompt',
  'response',
  'gen_ai.prompt',
  'gen_ai.completion',
  'gen_ai.input.messages',
  'gen_ai.output.messages',
  'gen_ai.system_instructions',
  'agent.task',
  'agent.result',
  'mcp.result.text',
  'hidden_params',
  'exception',
];
const PROMPT_LIKE =
  /(^|[._])(user_prompt|prompt|completion|messages|response|result\.text|task)$/;

const quotedKeys = (sql: string) =>
  [...sql.matchAll(/\['([^']+)'\]/g)].map((m) => m[1]);

describe('agent run queries', () => {
  const queries = [listRunsSql(0, 1000), runSpansSql(TRACE)];

  it.each(queries)(
    'never select a prompt, a response or tool output',
    (sql) => {
      for (const key of PROMPT_KEYS) {
        expect(sql).not.toContain(`'${key}'`);
      }

      expect(sql).not.toMatch(/user_prompt/);
    }
  );

  it.each(queries)('never select a whole attribute map', (sql) => {
    expect(sql).not.toMatch(
      /(?<!\[)\b(SpanAttributes|ResourceAttributes)\b(?!\[)(?!\))/
    );
    expect(sql.match(/\bSpanAttributes\)/g)?.length ?? 0).toBeLessThanOrEqual(
      1
    );
  });

  it('reads attributes in the list query only by name', () => {
    expect(
      quotedKeys(listRunsSql(0, 1000)).every((k) => !PROMPT_LIKE.test(k))
    ).toBe(true);
  });

  it('keeps every attribute the run page may read off the prompt list', () => {
    for (const key of [...SAFE_SPAN_ATTRIBUTES, ...SAFE_RESOURCE_ATTRIBUTES]) {
      expect(PROMPT_KEYS).not.toContain(key);
      expect(key).not.toMatch(PROMPT_LIKE);
    }
  });

  it('filters span and resource attributes through the allow lists', () => {
    const sql = runSpansSql(TRACE);

    expect(sql).toContain(
      `mapFilter((k, v) -> k IN (${SAFE_SPAN_ATTRIBUTES.map((k) => `'${k}'`).join(', ')}), SpanAttributes)`
    );
    expect(sql).toContain(
      `mapFilter((k, v) -> k IN (${SAFE_RESOURCE_ATTRIBUTES.map((k) => `'${k}'`).join(', ')}), ResourceAttributes)`
    );
  });

  it('refuses anything but a trace ID', () => {
    expect(isTraceId(TRACE)).toBe(true);
    expect(isTraceId("x' OR 1=1 --")).toBe(false);
    expect(isTraceId(undefined)).toBe(false);
    expect(() => runSpansSql("' OR ''='")).toThrow();
  });

  it('bounds the list by time', () => {
    const sql = listRunsSql(1_796_000_000_000, 1_796_003_600_000);

    expect(sql).toContain('fromUnixTimestamp64Milli(toInt64(1796000000000))');
    expect(sql).toContain('fromUnixTimestamp64Milli(toInt64(1796003600000))');
  });
});

describe('agent run API', () => {
  beforeEach(() => vi.clearAllMocks());

  const frame = (fields: Record<string, unknown[]>) => ({
    data: {
      results: {
        A: {
          frames: [
            {
              schema: { fields: Object.keys(fields).map((name) => ({ name })) },
              data: { values: Object.values(fields) },
            },
          ],
        },
      },
    },
  });

  it('asks Grafana for a ClickHouse table and maps the spans', async () => {
    post.mockResolvedValue(
      frame({
        span_id: ['a'],
        parent_span_id: [''],
        name: ['claude_code.interaction'],
        service: ['claude-code-runners'],
        start_us: [1_796_927_547_163_000],
        duration_us: [23_170_715],
        status_code: ['Unset'],
        status_message: [''],
        attrs: [{ 'interaction.sequence': 1 }],
        resource: ['{"user.email":"dev@example.com"}'],
      })
    );

    const spans = await getRunSpans(TRACE);

    expect(post).toHaveBeenCalledWith('/ds/query', {
      queries: [
        expect.objectContaining({
          refId: 'A',
          datasource: OTEL_DATASOURCE,
          format: 1,
          rawSql: runSpansSql(TRACE),
        }),
      ],
    });
    expect(spans).toEqual([
      expect.objectContaining({
        spanId: 'a',
        parentSpanId: '',
        durationUs: 23_170_715,
        attrs: { 'interaction.sequence': '1' },
        resource: { 'user.email': 'dev@example.com' },
      }),
    ]);
  });

  it('surfaces a query error', async () => {
    post.mockResolvedValue({
      data: { results: { A: { error: 'table missing' } } },
    });

    await expect(listAgentRuns(0, 1)).rejects.toThrow('table missing');
  });

  it('reads an empty answer as no rows', () => {
    expect(frameRows(undefined)).toEqual([]);
  });

  it('prefers what the agent reports and falls back to the gateway', () => {
    const base = {
      trace_id: TRACE,
      start_ms: 1,
      duration_ms: 2,
      roots: 1,
      root_service: 'coding-agent',
      cc_spans: 0,
      tools: [],
      gateway_tools: ['app_db-run_sql', 'app_db-run_sql'],
      client_calls: 0,
      gateway_calls: 4,
      gateway_models: ['mac-agent'],
      gateway_in: 100,
      gateway_out: 20,
      cost: 0.5,
      priced: 4,
      errors: 0,
    };

    expect(toRunSummary(base)).toMatchObject({
      agent: 'coding-agent',
      kind: 'agent',
      tools: [{ name: 'app_db-run_sql', count: 2 }],
      toolCalls: 2,
      modelCalls: 4,
      models: ['mac-agent'],
      inputTokens: 100,
      outputTokens: 20,
      cost: 0.5,
      status: 'ok',
    });
    expect(
      toRunSummary({
        ...base,
        tools: ['Bash', 'Read', 'Bash'],
        client_calls: 3,
        client_in: 7,
        cc_spans: 9,
        priced: 0,
      })
    ).toMatchObject({
      kind: 'claude-code',
      tools: [
        { name: 'Bash', count: 2 },
        { name: 'Read', count: 1 },
      ],
      modelCalls: 3,
      inputTokens: 7,
      cost: null,
    });
  });

  it.each([
    [{ roots: 0 }, 'running'],
    [{ errors: 2 }, 'error'],
    [{ blocked: 1 }, 'blocked'],
    [{ escalated: 1 }, 'escalated'],
    [{ pending_approvals: 1 }, 'approval'],
    [{}, 'ok'],
  ])('derives the status from %o', (row, status) => {
    expect(toRunSummary({ trace_id: TRACE, roots: 1, ...row }).status).toBe(
      status
    );
  });
});

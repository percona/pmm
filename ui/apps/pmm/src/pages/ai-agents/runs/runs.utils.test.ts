import type { RunStep } from 'types/agentRuns.types';
import {
  CLAUDE_CODE_SPANS,
  CLAUDE_TRACE,
  span,
  SUPPORT_BOT_SPANS,
  SUPPORT_TRACE,
} from './runs.fixtures';
import {
  buildRun,
  flattenSteps,
  formatCost,
  formatDuration,
  formatTokens,
  parseMcpToolName,
  summarizeCommand,
  timeBreakdown,
  toolsUsed,
} from './runs.utils';

const labels = (steps: RunStep[]) => steps.map((s) => s.label);

describe('buildRun for a Claude Code run', () => {
  const run = buildRun(CLAUDE_TRACE, CLAUDE_CODE_SPANS)!;

  it('reads one step per model call and tool, in order, with readable labels', () => {
    expect(labels(run.steps)).toEqual([
      'Model call: claude-opus-5-5',
      'Waiting for permission',
      'Skill pmm-qa:repos',
      'Subagent Explore (3 steps)',
      'MCP github: get_file_contents',
      'Read foo.go',
      'Bash: git',
      'Model call: claude-opus-5-5',
    ]);
  });

  it('nests the subagent steps under the tool that started it', () => {
    const subagent = run.steps.find((s) => s.kind === 'subagent')!;

    expect(labels(subagent.children)).toEqual([
      'Model call: claude-opus-5-5',
      'Bash: find . -name chaos-vm.sh 2>&1 | head',
      'SubagentHandback',
    ]);
    expect(subagent.endUs).toBe(subagent.children[2].endUs);
    expect(subagent.outputTokens).toBe(141);
  });

  it('turns tool executions and permission waits into facts of the tool step', () => {
    const skill = run.steps.find((s) => s.kind === 'skill')!;
    const wait = run.steps.find((s) => s.kind === 'wait')!;

    expect(skill.waitedMs).toBe(2000);
    expect(skill.facts).toContainEqual({
      label: 'Permission',
      value: 'accept (user temporary)',
    });
    expect(wait.detail).toBe('accept · user temporary');
    expect(
      flattenSteps(run.steps).some(
        (s) => s.spanName === 'claude_code.tool.execution'
      )
    ).toBe(false);
  });

  it('keeps a short permission wait off the timeline', () => {
    const subagent = run.steps.find((s) => s.kind === 'subagent')!;

    expect(subagent.waitedMs).toBe(20);
    expect(run.steps.filter((s) => s.kind === 'wait')).toHaveLength(1);
  });

  it('marks a failed tool execution as the step error', () => {
    const read = run.steps.find((s) => s.label === 'Read foo.go')!;

    expect(read.error).toBe('File does not exist');
    expect(read.detail).toBe('/src/pkg');
    expect(read.facts).toContainEqual({
      label: 'File',
      value: '/src/pkg/foo.go',
      code: true,
    });
    expect(run.errors).toBe(1);
    expect(run.status).toBe('error');
  });

  it('labels MCP tools by server and shell commands by what they ran', () => {
    const steps = flattenSteps(run.steps);

    expect(steps.find((s) => s.kind === 'mcp')?.facts).toContainEqual({
      label: 'MCP server',
      value: 'github',
    });
    expect(steps.find((s) => s.label.startsWith('Bash: find'))?.detail).toBe(
      'file search'
    );
  });

  it('sums the run', () => {
    expect(run).toMatchObject({
      agent: 'claude-code-runners',
      kind: 'claude-code',
      person: 'dev@example.com',
      repo: 'percona/pmm-qa',
      team: 'pmm',
      modelCalls: 3,
      subagents: 1,
      inputTokens: 6,
      outputTokens: 1302,
      cacheReadTokens: 55214,
      cost: null,
      hasRoot: true,
      waitedMs: 2020,
    });
    expect(run.toolCalls).toBe(7);
    expect(run.endUs - run.startUs).toBe(23_000_000);
  });

  it('counts the tools used', () => {
    expect(toolsUsed(run.steps).slice(0, 2)).toEqual([
      { label: 'Bash', kind: 'bash', count: 2 },
      { label: 'MCP github: get_file_contents', kind: 'mcp', count: 1 },
    ]);
  });

  it('shows a run whose root span has not arrived as in progress', () => {
    const partial = buildRun(
      CLAUDE_TRACE,
      CLAUDE_CODE_SPANS.filter((s) => s.spanId !== 'root')
    )!;

    expect(partial.hasRoot).toBe(false);
    expect(partial.status).toBe('running');
    expect(partial.steps[0].label).toBe('Model call: claude-opus-5-5');
  });
});

describe('buildRun for a support bot run', () => {
  const run = buildRun(SUPPORT_TRACE, SUPPORT_BOT_SPANS)!;

  it('hides the gateway internals and ends with the escalation', () => {
    expect(labels(run.steps)).toEqual([
      'Embedding: local-embed',
      'search_help_center',
      'Model call: mac-agent',
      'Escalated to a person',
    ]);
    expect(run.status).toBe('escalated');
  });

  it('shows the SQL a tool ran', () => {
    const search = run.steps[1];

    expect(search.kind).toBe('sql');
    expect(search.detail).toBe(
      'SELECT id, title, body FROM docs ORDER BY embedding <=> %s LIMIT 5'
    );
    expect(search.facts).toContainEqual({
      label: 'SQL',
      value:
        'SELECT id, title, body\nFROM docs ORDER BY embedding <=> %s LIMIT 5',
      code: true,
    });
  });

  it('adds the gateway price and real model to the model call', () => {
    const chat = run.steps[2];

    expect(chat.cost).toBeCloseTo(0.002943);
    expect(chat.detail).toBe('answered');
    expect(chat.facts).toContainEqual({
      label: 'Provider model',
      value: 'openai/Qwen4-35B-A3B',
    });
    expect(chat.facts).toContainEqual({
      label: 'Gateway key',
      value: 'support-bot',
    });
    expect(run.cost).toBeCloseTo(0.0029466);
  });

  it('does not let the gateway background spans stretch the run', () => {
    expect(run.endUs - run.startUs).toBe(1_368_000);
  });

  it('keeps the run facts but never the task text', () => {
    expect(run.facts).toEqual([
      { label: 'Prompt version', value: 'v1' },
      { label: 'Retrieval hit rate', value: '50 %' },
      { label: 'Answer length', value: '466 characters' },
    ]);
  });
});

describe('buildRun for agents that only the gateway sees', () => {
  it('turns gateway model and MCP calls into steps', () => {
    const gw = { service: 'llm-gateway', statusCode: 'Ok' };
    const run = buildRun(SUPPORT_TRACE, [
      span(
        'root',
        '',
        'invoke_agent coding-agent',
        0,
        5000,
        { 'gen_ai.agent.name': 'coding-agent' },
        { service: 'coding-agent' }
      ),
      span('p1', 'root', 'Received Proxy Server Request', 10, 900, {}, gw),
      span(
        'c1',
        'p1',
        'litellm_request',
        20,
        880,
        {
          'gen_ai.request.model': 'Qwen',
          'litellm.model_group': 'mac-agent',
          'gen_ai.usage.input_tokens': '2749',
          'gen_ai.usage.output_tokens': '130',
          'gen_ai.cost.total_cost': '0.01',
        },
        gw
      ),
      span('p2', 'root', 'Received Proxy Server Request', 1000, 300, {}, gw),
      span(
        'c2',
        'p2',
        'litellm_request',
        1010,
        250,
        { 'gen_ai.request.model': 'MCP: app_db-run_sql' },
        gw
      ),
    ])!;

    expect(labels(run.steps)).toEqual([
      'Model call: mac-agent',
      'MCP app_db: run_sql',
    ]);
    expect(run.inputTokens).toBe(2749);
    expect(run.cost).toBeCloseTo(0.01);
  });

  it('merges the gateway copy of an MCP call into the agent step', () => {
    const gw = { service: 'llm-gateway', statusCode: 'Ok' };
    const dba = { service: 'dba-agent' };
    const run = buildRun(SUPPORT_TRACE, [
      span('root', '', 'invoke_agent dba-agent', 0, 5000, {}, dba),
      span(
        't1',
        'root',
        'execute_tool app_db-create_index',
        100,
        300,
        {
          'gen_ai.operation.name': 'execute_tool',
          'gen_ai.tool.name': 'app_db-create_index',
          'mcp.result': 'pending_approval',
          'mcp.tool.arguments': '{"table": "customers"}',
        },
        dba
      ),
      span('call', 't1', 'tools/call app_db-create_index', 150, 100, {}, gw),
      span('p', 'root', 'Received Proxy Server Request', 120, 250, {}, gw),
      span(
        'l',
        'p',
        'litellm_request',
        130,
        60,
        { 'gen_ai.request.model': 'MCP: app_db-create_index' },
        gw
      ),
    ])!;

    expect(labels(run.steps)).toEqual(['MCP app_db: create_index']);
    expect(run.steps[0].flag).toBe('Needs approval');
    expect(run.steps[0].facts).toContainEqual({
      label: 'Arguments',
      value: '{"table": "customers"}',
      code: true,
    });
    expect(run.status).toBe('approval');
  });
});

it('returns no run for no spans', () => {
  expect(buildRun(SUPPORT_TRACE, [])).toBeNull();
});

it('splits the run time by kind of work', () => {
  const split = timeBreakdown(buildRun(SUPPORT_TRACE, SUPPORT_BOT_SPANS)!);

  expect(split.model).toBeGreaterThan(0.9);
  expect(split.model + split.tools + split.wait + split.other).toBeCloseTo(1);
});

it.each([
  ['cd /repo && git status', 'git status'],
  ['F=/tmp/x.json; jq . $F', 'jq . $F'],
  ['git fetch && git log', 'git fetch …'],
  ['ls', 'ls'],
])('summarizes %s', (command, summary) => {
  expect(summarizeCommand(command)).toBe(summary);
});

it('parses MCP tool names', () => {
  expect(
    parseMcpToolName('mcp__Atlassian_MCP__searchJiraIssuesUsingJql')
  ).toEqual({
    server: 'Atlassian_MCP',
    tool: 'searchJiraIssuesUsingJql',
  });
  expect(parseMcpToolName('Bash')).toBeNull();
});

it('formats durations, tokens and cost for people', () => {
  expect([0.4, 850, 2340, 65_000, 3_900_000].map(formatDuration)).toEqual([
    '<1 ms',
    '850 ms',
    '2.3 s',
    '1 min 5 s',
    '1 h 5 min',
  ]);
  expect([999, 1676, 271_406, 2_570_220].map(formatTokens)).toEqual([
    '999',
    '1.7k',
    '271k',
    '2.6M',
  ]);
  expect([null, 0.0000036, 0.002943, 3.456].map(formatCost)).toEqual([
    '',
    '<$0.0001',
    '$0.0029',
    '$3.46',
  ]);
});

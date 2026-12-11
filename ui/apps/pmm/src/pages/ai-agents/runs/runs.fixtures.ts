import type { AgentRunSummary, RunSpan } from 'types/agentRuns.types';

const T0 = 1_796_927_547_163_000;

export const span = (
  spanId: string,
  parentSpanId: string,
  name: string,
  startMs: number,
  durationMs: number,
  attrs: Record<string, string> = {},
  extra: Partial<RunSpan> = {}
): RunSpan => ({
  spanId,
  parentSpanId,
  name,
  service: 'claude-code-runners',
  startUs: T0 + startMs * 1000,
  durationUs: durationMs * 1000,
  statusCode: 'Unset',
  statusMessage: '',
  attrs,
  resource: {},
  ...extra,
});

export const CLAUDE_TRACE = '3b63d7488cc6aadec50789d4beb686ef';
export const CLAUDE_CODE_SPANS: RunSpan[] = [
  span(
    'root',
    '',
    'claude_code.interaction',
    0,
    23_000,
    {},
    {
      resource: {
        'user.email': 'dev@example.com',
        repo: 'percona/pmm-qa',
        team: 'pmm',
      },
    }
  ),
  span('llm1', 'root', 'claude_code.llm_request', 800, 5_600, {
    model: 'claude-opus-5-5',
    input_tokens: '2',
    output_tokens: '607',
    cache_read_tokens: '55214',
    stop_reason: 'tool_use',
    query_source_safe: 'sdk',
  }),
  span('skill', 'root', 'claude_code.tool', 6_500, 2_100, {
    tool_name: 'Skill',
    skill_name: 'pmm-qa:repos',
  }),
  span(
    'skill-wait',
    'skill',
    'claude_code.tool.blocked_on_user',
    6_500,
    2_000,
    {
      decision: 'accept',
      source: 'user_temporary',
    }
  ),
  span('skill-exec', 'skill', 'claude_code.tool.execution', 8_500, 60, {
    success: 'true',
  }),
  span('agent', 'root', 'claude_code.tool', 9_000, 1_000, {
    tool_name: 'Agent',
    subagent_type: 'Explore',
  }),
  span('agent-wait', 'agent', 'claude_code.tool.blocked_on_user', 9_000, 20, {
    decision: 'accept',
    source: 'config',
  }),
  span('agent-exec', 'agent', 'claude_code.tool.execution', 9_020, 70, {
    success: 'true',
  }),
  span('sub-llm', 'agent-exec', 'claude_code.llm_request', 9_100, 2_600, {
    model: 'claude-opus-5-5',
    input_tokens: '2',
    output_tokens: '141',
    agent_id: 'aa5b',
    query_source_safe: 'agent.builtin.Explore',
  }),
  span('sub-bash', 'agent-exec', 'claude_code.tool', 11_800, 230, {
    tool_name: 'Bash',
    agent_id: 'aa5b',
    bash_argv0: 'find',
    bash_command_class: 'file_search',
    full_command: 'cd /opt/pmm-ai && find . -name chaos-vm.sh 2>&1 | head',
  }),
  span('sub-bash-exec', 'sub-bash', 'claude_code.tool.execution', 11_850, 120, {
    success: 'true',
  }),
  span('sub-done', 'agent-exec', 'claude_code.tool', 12_100, 140, {
    tool_name: 'SubagentHandback',
    agent_id: 'aa5b',
  }),
  span('mcp', 'root', 'claude_code.tool', 12_500, 1_900, {
    tool_name: 'mcp__github__get_file_contents',
    'anthropic.mcp.server.name': 'github',
  }),
  span('mcp-exec', 'mcp', 'claude_code.tool.execution', 12_510, 1_890, {
    success: 'true',
  }),
  span('read', 'root', 'claude_code.tool', 14_600, 80, {
    tool_name: 'Read',
    file_path: '/src/pkg/foo.go',
  }),
  span('read-exec', 'read', 'claude_code.tool.execution', 14_610, 70, {
    success: 'false',
    error: 'File does not exist',
  }),
  span('git', 'root', 'claude_code.tool', 15_000, 300, {
    tool_name: 'Bash',
    bash_argv0: 'git',
    bash_command_class: 'vcs',
  }),
  span('llm2', 'root', 'claude_code.llm_request', 16_000, 5_000, {
    model: 'claude-opus-5-5',
    input_tokens: '2',
    output_tokens: '554',
    stop_reason: 'end_turn',
    query_source_safe: 'sdk',
  }),
];

const gw = (
  spanId: string,
  parentSpanId: string,
  name: string,
  startMs: number,
  durationMs: number,
  attrs: Record<string, string> = {}
) =>
  span(spanId, parentSpanId, name, startMs, durationMs, attrs, {
    service: 'llm-gateway',
    statusCode: 'Ok',
  });
const bot = (
  spanId: string,
  parentSpanId: string,
  name: string,
  startMs: number,
  durationMs: number,
  attrs: Record<string, string> = {}
) =>
  span(spanId, parentSpanId, name, startMs, durationMs, attrs, {
    service: 'support-bot',
  });

export const SUPPORT_TRACE = 'eefb048ed635f7cf7a7b21552abb8698';
export const SUPPORT_BOT_SPANS: RunSpan[] = [
  bot('root', '', 'invoke_agent support-bot', 0, 1_368, {
    'gen_ai.operation.name': 'invoke_agent',
    'gen_ai.agent.name': 'support-bot',
    'agent.prompt_version': 'v1',
    'rag.retrieval_hit_rate': '0.5',
    'support.escalated': 'true',
    'support.answer_chars': '466',
  }),
  bot('embed', 'root', 'embeddings local-embed', 1, 290, {
    'gen_ai.operation.name': 'embeddings',
    'gen_ai.request.model': 'local-embed',
    'gen_ai.usage.input_tokens': '36',
  }),
  gw('embed-proxy', 'embed', 'Received Proxy Server Request', 7, 265, {
    'http.route': '/embeddings',
  }),
  gw('embed-auth', 'embed-proxy', 'auth', 7, 35),
  gw('embed-pg', 'embed-proxy', 'postgres', 10, 7, {
    'db.system.name': 'postgresql',
  }),
  gw('embed-call', 'embed-proxy', 'litellm_request', 69, 203, {
    'gen_ai.request.model': 'local-embed',
    'gen_ai.cost.total_cost': '0.0000036',
    'litellm.model_group': 'local-embed',
    'litellm.provider.model': 'openai/local-embed',
  }),
  bot('search', 'root', 'execute_tool search_help_center', 292, 5, {
    'gen_ai.operation.name': 'execute_tool',
    'gen_ai.tool.name': 'search_help_center',
    'db.query.text':
      'SELECT id, title, body\nFROM docs ORDER BY embedding <=> %s LIMIT 5',
    'db.response.returned_rows': '5',
    'db.system.name': 'postgresql',
  }),
  bot('chat', 'root', 'chat mac-agent', 297, 1_071, {
    'gen_ai.operation.name': 'chat',
    'gen_ai.request.model': 'mac-agent',
    'gen_ai.response.finish_reasons': '["stop"]',
    'gen_ai.usage.input_tokens': '431',
    'gen_ai.usage.output_tokens': '110',
  }),
  gw('chat-proxy', 'chat', 'Received Proxy Server Request', 305, 1_045, {
    'http.route': '/chat/completions',
  }),
  gw('chat-call', 'chat-proxy', 'litellm_request', 341, 1_010, {
    'gen_ai.request.model': 'Qwen4-35B-A3B',
    'gen_ai.cost.total_cost': '0.002943',
    'litellm.model_group': 'mac-agent',
    'litellm.provider.model': 'openai/Qwen4-35B-A3B',
    'metadata.user_api_key_alias': 'support-bot',
  }),
  // The gateway's own background spans outlive the run and must not stretch it.
  gw('late-auth', 'gone', 'auth', 2_000, 600_000),
];

export const runSummary = (
  overrides: Partial<AgentRunSummary> = {}
): AgentRunSummary => ({
  traceId: CLAUDE_TRACE,
  startMs: Date.now() - 5 * 60 * 1000,
  durationMs: 23_000,
  agent: 'claude-code-runners',
  kind: 'claude-code',
  person: 'dev@example.com',
  actingFor: '',
  repo: 'percona/pmm-qa',
  team: 'pmm',
  tools: [
    { name: 'Bash', count: 2 },
    { name: 'mcp__github__get_file_contents', count: 1 },
  ],
  toolCalls: 3,
  skills: ['pmm-qa:repos'],
  subagents: ['Explore'],
  modelCalls: 3,
  models: ['claude-opus-5-5'],
  inputTokens: 6,
  outputTokens: 1_302,
  cacheReadTokens: 55_214,
  cost: null,
  errors: 0,
  waitedMs: 2_000,
  pendingApprovals: 0,
  escalated: false,
  blocked: false,
  hasRoot: true,
  status: 'ok',
  ...overrides,
});

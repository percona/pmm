import type { AgentRunSummary, RunSpan } from 'types/agentRuns.types';
import { grafanaApi } from './api';

// The OTel traces ClickHouse datasource that PMM provisions in Grafana.
export const OTEL_DATASOURCE = {
  type: 'grafana-clickhouse-datasource',
  uid: 'PEA0216C5AD5B5D7C',
} as const;

/**
 * The only span attributes the run pages ever read. Prompts, model responses, agent tasks and results and
 * tool output can hold what a person typed or private data, so they are never selected.
 */
export const SAFE_SPAN_ATTRIBUTES = [
  // Claude Code
  'tool_name',
  'skill_name',
  'subagent_type',
  'file_path',
  'full_command',
  'bash_argv0',
  'bash_command_class',
  'anthropic.mcp.server.name',
  'agent_id',
  'model',
  'input_tokens',
  'output_tokens',
  'cache_read_tokens',
  'cache_creation_tokens',
  'ttft_ms',
  'success',
  'error',
  'error_class',
  'query_source_safe',
  'decision',
  'source',
  'stop_reason',
  'effort',
  'attempt',
  // OpenTelemetry GenAI and database conventions
  'enduser.id',
  'gen_ai.operation.name',
  'gen_ai.agent.name',
  'gen_ai.request.model',
  'gen_ai.response.model',
  'gen_ai.response.finish_reasons',
  'gen_ai.request.max_tokens',
  'gen_ai.request.temperature',
  'gen_ai.provider.name',
  'gen_ai.usage.input_tokens',
  'gen_ai.usage.output_tokens',
  'gen_ai.usage.total_tokens',
  'gen_ai.tool.name',
  'gen_ai.cost.total_cost',
  'db.query.text',
  'db.system.name',
  'db.namespace',
  'db.response.returned_rows',
  'error.type',
  'error.message',
  'http.route',
  'http.response.status_code',
  'server.address',
  // PoC agents and the LLM gateway
  'agent.prompt_version',
  'agent.blocked',
  'agent.turns',
  'agent.tool_calls',
  'sql.attempts',
  'rag.doc_ids',
  'rag.retrieval_hit_rate',
  'rag.retrieved_articles',
  'rag.expected_articles',
  'support.escalated',
  'support.answer_chars',
  'mcp.result',
  'mcp.tool.arguments',
  'mcp.method.name',
  'litellm.model_group',
  'litellm.provider.model',
  'litellm.cache_hit',
  'metadata.user_api_key_alias',
] as const;

export const SAFE_RESOURCE_ATTRIBUTES = [
  'user.email',
  'repo',
  'team',
  'service.version',
  'deployment.environment',
] as const;

const TRACE_ID = /^[0-9a-f]{16,32}$/i;

export const isTraceId = (id: string | undefined): id is string =>
  !!id && TRACE_ID.test(id);

const sqlList = (values: readonly string[]) =>
  values.map((v) => `'${v}'`).join(', ');

const ROOT = `(ParentSpanId = '' AND (SpanName = 'claude_code.interaction' OR startsWith(SpanName, 'invoke_agent')))`;
// The gateway's own background spans can run for minutes after a run, so they never set its start or length.
const OWN = `(ServiceName NOT LIKE 'llm-gateway%')`;
const CLIENT_LLM = `(SpanName = 'claude_code.llm_request' OR (ServiceName NOT LIKE 'llm-gateway%' AND SpanAttributes['gen_ai.operation.name'] IN ('chat', 'text_completion', 'generate_content', 'embeddings')))`;
const GATEWAY_CALL = `(SpanName = 'litellm_request' AND SpanAttributes['gen_ai.request.model'] != '')`;
const GATEWAY_MCP = `(${GATEWAY_CALL} AND startsWith(SpanAttributes['gen_ai.request.model'], 'MCP: '))`;
const GATEWAY_LLM = `(${GATEWAY_CALL} AND NOT startsWith(SpanAttributes['gen_ai.request.model'], 'MCP: '))`;
const CLIENT_TOOL = `(SpanName = 'claude_code.tool' OR (ServiceName NOT LIKE 'llm-gateway%' AND startsWith(SpanName, 'execute_tool')))`;
const tokens = (cc: string, genAi: string) =>
  `toUInt64OrZero(if(SpanName = 'claude_code.llm_request', SpanAttributes['${cc}'], SpanAttributes['${genAi}']))`;
const IS_ERROR = `(StatusCode IN ('Error', 'STATUS_CODE_ERROR') OR SpanAttributes['success'] = 'false')`;

// The gateway names an MCP tool <server>-<tool>; Claude Code's mcp__<server>__<tool> form lets one parser read both.
const asMcpName = (name: string) =>
  `if(position(${name}, '-') > 0, concat('mcp__', replaceOne(${name}, '-', '__')), ${name})`;

const msTime = (ms: number) =>
  `fromUnixTimestamp64Milli(toInt64(${Math.floor(ms)}))`;

const DAY_MS = 24 * 60 * 60 * 1000;

/** One row per run: a trace with an agent's root span, or Claude Code tool spans whose interaction has not ended yet. */
export const listRunsSql = (fromMs: number, toMs: number, limit = 500) => `
SELECT
  TraceId AS trace_id,
  toUnixTimestamp64Milli(minIf(Timestamp, ${OWN})) AS start_ms,
  intDiv(greatest(maxIf(Duration, ${ROOT}), maxIf(toUnixTimestamp64Nano(Timestamp) + Duration, ${OWN}) - minIf(toUnixTimestamp64Nano(Timestamp), ${OWN})), 1000000) AS duration_ms,
  toUnixTimestamp64Milli(maxIf(Timestamp, ${OWN})) AS last_ms,
  countIf(${ROOT}) AS roots,
  anyIf(SpanAttributes['gen_ai.agent.name'], ${ROOT} AND SpanAttributes['gen_ai.agent.name'] != '') AS agent_name,
  anyIf(ServiceName, ${ROOT}) AS root_service,
  anyIf(ServiceName, startsWith(SpanName, 'claude_code.')) AS cc_service,
  countIf(startsWith(SpanName, 'claude_code.')) AS cc_spans,
  anyIf(if(SpanAttributes['user.email'] != '', SpanAttributes['user.email'], ResourceAttributes['user.email']),
    SpanAttributes['user.email'] != '' OR ResourceAttributes['user.email'] != '') AS person,
  anyIf(ResourceAttributes['repo'], ResourceAttributes['repo'] != '') AS repo,
  anyIf(ResourceAttributes['team'], ResourceAttributes['team'] != '') AS team,
  anyIf(SpanAttributes['enduser.id'], SpanAttributes['enduser.id'] != '') AS acting_for,
  groupArrayIf(multiIf(SpanName = 'claude_code.tool', SpanAttributes['tool_name'], SpanAttributes['mcp.result'] != '', ${asMcpName("SpanAttributes['gen_ai.tool.name']")}, SpanAttributes['gen_ai.tool.name']), ${CLIENT_TOOL}) AS tools,
  groupArrayIf(${asMcpName("substring(SpanAttributes['gen_ai.request.model'], 6)")}, ${GATEWAY_MCP} AND SpanAttributes['gen_ai.request.model'] != 'MCP: list_tools') AS gateway_tools,
  groupUniqArrayIf(SpanAttributes['skill_name'], SpanAttributes['skill_name'] != '') AS skills,
  arrayConcat(
    groupArrayIf(SpanAttributes['subagent_type'], SpanName = 'claude_code.tool' AND SpanAttributes['subagent_type'] != ''),
    groupArrayIf(SpanAttributes['gen_ai.agent.name'], startsWith(SpanName, 'invoke_agent') AND ParentSpanId != '')
  ) AS subagents,
  countIf(${CLIENT_LLM}) AS client_calls,
  countIf(${GATEWAY_LLM}) AS gateway_calls,
  groupUniqArrayIf(if(SpanName = 'claude_code.llm_request', SpanAttributes['model'], SpanAttributes['gen_ai.request.model']), ${CLIENT_LLM}) AS client_models,
  groupUniqArrayIf(SpanAttributes['litellm.model_group'], ${GATEWAY_LLM} AND SpanAttributes['litellm.model_group'] != '') AS gateway_models,
  sumIf(${tokens('input_tokens', 'gen_ai.usage.input_tokens')}, ${CLIENT_LLM}) AS client_in,
  sumIf(${tokens('output_tokens', 'gen_ai.usage.output_tokens')}, ${CLIENT_LLM}) AS client_out,
  sumIf(toUInt64OrZero(SpanAttributes['gen_ai.usage.input_tokens']), ${GATEWAY_LLM}) AS gateway_in,
  sumIf(toUInt64OrZero(SpanAttributes['gen_ai.usage.output_tokens']), ${GATEWAY_LLM}) AS gateway_out,
  sumIf(toUInt64OrZero(SpanAttributes['cache_read_tokens']), SpanName = 'claude_code.llm_request') AS cache_read,
  sumIf(toFloat64OrZero(SpanAttributes['gen_ai.cost.total_cost']), SpanName = 'litellm_request') AS cost,
  countIf(SpanAttributes['gen_ai.cost.total_cost'] != '') AS priced,
  countIf(${IS_ERROR}) AS errors,
  intDiv(sumIf(Duration, SpanName = 'claude_code.tool.blocked_on_user'), 1000000) AS waited_ms,
  countIf(SpanAttributes['mcp.result'] = 'pending_approval') AS pending_approvals,
  countIf(${ROOT} AND SpanAttributes['support.escalated'] = 'true') AS escalated,
  countIf(${ROOT} AND SpanAttributes['agent.blocked'] = 'true') AS blocked
FROM otel.otel_traces
WHERE Timestamp >= ${msTime(fromMs - DAY_MS)} AND Timestamp <= ${msTime(toMs + DAY_MS)}
  AND TraceId IN (
    SELECT TraceId FROM otel.otel_traces
    WHERE Timestamp >= ${msTime(fromMs)} AND Timestamp <= ${msTime(toMs)}
      AND (SpanName IN ('claude_code.interaction', 'claude_code.tool') OR startsWith(SpanName, 'invoke_agent'))
  )
GROUP BY TraceId
ORDER BY start_ms DESC
LIMIT ${Math.floor(limit)}`;

/** Agents that send Claude Code metrics in the range but no trace at all, so they have no runs to list. */
export const untracedAgentsSql = (fromMs: number, toMs: number) => `
SELECT DISTINCT ServiceName AS service
FROM otel.otel_metrics_sum
WHERE TimeUnix >= ${msTime(fromMs)} AND TimeUnix <= ${msTime(toMs)}
  AND startsWith(MetricName, 'claude_code.')
  AND ServiceName NOT IN (
    SELECT DISTINCT ServiceName FROM otel.otel_traces
    WHERE Timestamp >= ${msTime(fromMs)} AND Timestamp <= ${msTime(toMs)}
  )
ORDER BY service
LIMIT 50`;

export const runSpansSql = (traceId: string) => {
  if (!isTraceId(traceId)) {
    throw new Error(`Not a trace ID: ${traceId}`);
  }

  return `
SELECT
  SpanId AS span_id,
  ParentSpanId AS parent_span_id,
  SpanName AS name,
  ServiceName AS service,
  toUnixTimestamp64Micro(Timestamp) AS start_us,
  intDiv(Duration, 1000) AS duration_us,
  StatusCode AS status_code,
  substringUTF8(StatusMessage, 1, 2000) AS status_message,
  mapApply((k, v) -> (k, substringUTF8(v, 1, 4000)), mapFilter((k, v) -> k IN (${sqlList(SAFE_SPAN_ATTRIBUTES)}), SpanAttributes)) AS attrs,
  mapFilter((k, v) -> k IN (${sqlList(SAFE_RESOURCE_ATTRIBUTES)}), ResourceAttributes) AS resource
FROM otel.otel_traces
WHERE TraceId = '${traceId.toLowerCase()}'
ORDER BY Timestamp
LIMIT 5000`;
};

interface Frame {
  schema?: { fields?: { name: string }[] };
  data?: { values?: unknown[][] };
}

interface DsQueryResponse {
  results?: Record<string, { error?: string; frames?: Frame[] }>;
}

type Row = Record<string, unknown>;

export const frameRows = (frame?: Frame): Row[] => {
  const names = frame?.schema?.fields?.map((f) => f.name) ?? [];
  const columns = frame?.data?.values ?? [];
  const length = columns[0]?.length ?? 0;

  return Array.from({ length }, (_, i) =>
    Object.fromEntries(names.map((name, c) => [name, columns[c]?.[i]]))
  );
};

const queryOtel = async (rawSql: string): Promise<Row[]> => {
  const { data } = await grafanaApi.post<DsQueryResponse>('/ds/query', {
    queries: [
      {
        refId: 'A',
        datasource: OTEL_DATASOURCE,
        rawSql,
        format: 1,
        editorType: 'sql',
        queryType: 'table',
      },
    ],
  });
  const result = data.results?.A;

  if (result?.error) {
    throw new Error(result.error);
  }

  return (result?.frames ?? []).flatMap(frameRows);
};

const str = (v: unknown): string =>
  v === null || v === undefined ? '' : String(v);
const num = (v: unknown): number => {
  const n = Number(v);
  return Number.isFinite(n) ? n : 0;
};
const strings = (v: unknown): string[] => {
  const parsed: unknown = typeof v === 'string' ? safeJson(v) : v;
  return Array.isArray(parsed) ? parsed.map(str).filter(Boolean) : [];
};
const stringMap = (v: unknown): Record<string, string> => {
  const parsed: unknown = typeof v === 'string' ? safeJson(v) : v;

  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return {};
  }

  return Object.fromEntries(
    Object.entries(parsed as Row).map(([k, value]) => [k, str(value)])
  );
};
const safeJson = (v: string): unknown => {
  try {
    return JSON.parse(v);
  } catch {
    return undefined;
  }
};

const countNames = (names: string[]) => {
  const counts = new Map<string, number>();

  names.forEach((n) => counts.set(n, (counts.get(n) ?? 0) + 1));

  return [...counts.entries()]
    .map(([name, count]) => ({ name, count }))
    .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
};

/** Agents report their work themselves when they can; the gateway's view of the run fills in when they do not. */
export const toRunSummary = (row: Row): AgentRunSummary => {
  const clientTools = strings(row.tools);
  const tools = clientTools.length ? clientTools : strings(row.gateway_tools);
  const clientCalls = num(row.client_calls);
  const useClient = clientCalls > 0;
  const hasRoot = num(row.roots) > 0;
  const ccSpans = num(row.cc_spans);
  const agent =
    str(row.agent_name) || str(row.root_service) || str(row.cc_service);
  const errors = num(row.errors);
  const escalated = num(row.escalated) > 0;
  const blocked = num(row.blocked) > 0;
  const pendingApprovals = num(row.pending_approvals);
  const status = !hasRoot
    ? 'running'
    : errors > 0
      ? 'error'
      : blocked
        ? 'blocked'
        : escalated
          ? 'escalated'
          : pendingApprovals > 0
            ? 'approval'
            : 'ok';

  return {
    traceId: str(row.trace_id),
    startMs: num(row.start_ms),
    durationMs: num(row.duration_ms),
    agent,
    kind: ccSpans > 0 ? 'claude-code' : 'agent',
    person: str(row.person),
    actingFor: str(row.acting_for),
    repo: str(row.repo),
    team: str(row.team),
    tools: countNames(tools),
    toolCalls: tools.length,
    skills: strings(row.skills),
    subagents: strings(row.subagents),
    modelCalls: useClient ? clientCalls : num(row.gateway_calls),
    models: useClient
      ? strings(row.client_models)
      : strings(row.gateway_models),
    inputTokens: useClient ? num(row.client_in) : num(row.gateway_in),
    outputTokens: useClient ? num(row.client_out) : num(row.gateway_out),
    cacheReadTokens: num(row.cache_read),
    cost: num(row.priced) > 0 ? num(row.cost) : null,
    errors,
    waitedMs: num(row.waited_ms),
    pendingApprovals,
    escalated,
    blocked,
    hasRoot,
    status,
  };
};

export const toRunSpan = (row: Row): RunSpan => ({
  spanId: str(row.span_id),
  parentSpanId: str(row.parent_span_id),
  name: str(row.name),
  service: str(row.service),
  startUs: num(row.start_us),
  durationUs: num(row.duration_us),
  statusCode: str(row.status_code),
  statusMessage: str(row.status_message),
  attrs: stringMap(row.attrs),
  resource: stringMap(row.resource),
});

export const listAgentRuns = async (
  fromMs: number,
  toMs: number,
  limit?: number
): Promise<AgentRunSummary[]> =>
  (await queryOtel(listRunsSql(fromMs, toMs, limit))).map(toRunSummary);

export const listUntracedAgents = async (
  fromMs: number,
  toMs: number
): Promise<string[]> =>
  (await queryOtel(untracedAgentsSql(fromMs, toMs)))
    .map((row) => str(row.service))
    .filter(Boolean);

export const getRunSpans = async (traceId: string): Promise<RunSpan[]> =>
  (await queryOtel(runSpansSql(traceId))).map(toRunSpan);

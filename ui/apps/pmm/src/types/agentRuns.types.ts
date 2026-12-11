export type RunStatus =
  | 'ok'
  | 'error'
  | 'escalated'
  | 'blocked'
  | 'approval'
  | 'running';

/** One agent run as the runs list shows it: everything aggregated from the spans of one trace. */
export interface AgentRunSummary {
  traceId: string;
  startMs: number;
  durationMs: number;
  agent: string;
  /** "Claude Code" for coding agents, otherwise the agent framework's own run. */
  kind: 'claude-code' | 'agent';
  person: string;
  /** The end user the agent worked for, from OTel enduser.id. */
  actingFor: string;
  repo: string;
  team: string;
  tools: { name: string; count: number }[];
  toolCalls: number;
  skills: string[];
  subagents: string[];
  modelCalls: number;
  models: string[];
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  /** USD, known only when the run went through the gateway. */
  cost: number | null;
  errors: number;
  waitedMs: number;
  pendingApprovals: number;
  escalated: boolean;
  blocked: boolean;
  hasRoot: boolean;
  status: RunStatus;
}

/** One span of a run, with only the attributes that are safe to show. */
export interface RunSpan {
  spanId: string;
  parentSpanId: string;
  name: string;
  service: string;
  startUs: number;
  durationUs: number;
  statusCode: string;
  statusMessage: string;
  attrs: Record<string, string>;
  resource: Record<string, string>;
}

export type StepKind =
  | 'llm'
  | 'embedding'
  | 'tool'
  | 'mcp'
  | 'skill'
  | 'subagent'
  | 'bash'
  | 'file'
  | 'sql'
  | 'wait'
  | 'outcome'
  | 'span';

export interface StepFact {
  label: string;
  value: string;
  /** Code-like values (SQL, commands, paths) render in monospace blocks. */
  code?: boolean;
}

export interface RunStep {
  id: string;
  kind: StepKind;
  label: string;
  detail: string;
  startUs: number;
  endUs: number;
  error: string | null;
  /** A non-error state worth a chip: "needs approval", "escalated". */
  flag: string | null;
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cost: number | null;
  waitedMs: number;
  facts: StepFact[];
  attrs: Record<string, string>;
  service: string;
  spanName: string;
  children: RunStep[];
}

export interface RunDetail {
  traceId: string;
  agent: string;
  kind: AgentRunSummary['kind'];
  person: string;
  actingFor: string;
  repo: string;
  team: string;
  startUs: number;
  endUs: number;
  status: RunStatus;
  hasRoot: boolean;
  modelCalls: number;
  toolCalls: number;
  subagents: number;
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cost: number | null;
  errors: number;
  waitedMs: number;
  facts: StepFact[];
  steps: RunStep[];
}

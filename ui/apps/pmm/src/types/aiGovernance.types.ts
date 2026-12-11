export const PROMPT_VERSIONS = ['v1', 'v2'] as const;

export type PromptVersion = (typeof PROMPT_VERSIONS)[number];

export interface GovernedAgent {
  name: string;
  blocked: boolean;
  maxBudget: number;
  /** USD spent through the LLM gateway; null when the gateway did not answer. */
  spend: number | null;
  promptVersion: string;
  permissions: string[];
  pendingApprovals: number;
  hasLlmKey: boolean;
  /** What the agent was added as, such as claude-code; null when it was not added through PMM's setup. */
  harness: string | null;
  /** The verified workload identity the agent last got gateway access with; null when it never used one. */
  identity: AgentIdentity | null;
}

export interface AgentIdentity {
  /** The agent platform that vouched for the agent. */
  iss: string;
  sub: string;
  lastSeen: number;
}

export type IdentityStatus = 'discovered' | 'adopted' | 'rejected';

/** An identity an agent platform vouched for in a Workload Authorization Grant. */
export interface WorkloadIdentity {
  id: number;
  iss: string;
  sub: string;
  nickname: string | null;
  agent: string | null;
  status: IdentityStatus;
  firstSeen: number;
  lastSeen: number;
  seen: number;
}

export interface AgentPlatform {
  issuer: string;
  name: string;
}

export interface IdentitiesState {
  identities: WorkloadIdentity[];
  platforms: AgentPlatform[];
}

export type ApprovalStatus =
  | 'pending'
  | 'approved'
  | 'rejected'
  | 'executed'
  | 'failed';

export interface Approval {
  id: number;
  agent: string;
  tool: string;
  args: Record<string, unknown>;
  status: ApprovalStatus;
  /** Unix time in seconds. */
  createdAt: number;
  decidedAt: number | null;
  result: string | null;
  /** The end user the agent worked for (OTel enduser.id); empty when it did not say. */
  actingFor: string;
}

export type ApprovalDecision = 'approve' | 'reject';

export interface AuditRow {
  /** Unix time in seconds. */
  ts: number;
  actor: string;
  agent: string;
  action: string;
  tool: string;
  result: string;
  detail: string;
}

export interface SqlScore {
  ts: number;
  agent: string;
  tool: string;
  promptVersion: string;
  queryid: string;
  /** 0 to 100. */
  score: number;
  reasons: string[];
  meanMs: number;
  calls: number;
  query: string;
}

export interface RecallSample {
  recallAt10: number;
  efSearch: number | null;
  indexPresent: boolean;
  questions: number;
  ts: number;
}

export interface EvalState {
  sql: SqlScore[];
  /** Null until the first recall sample. */
  recall: RecallSample | null;
  sqlEvalStatus: string;
  recallEvalStatus: string;
}

export type IncidentStatus = 'ongoing' | 'resolved';
export type RcaConfidence = 'high' | 'medium' | 'low';

export interface IncidentRootCause {
  /** agent, agent SQL, model, mcp, database or vector store */
  layer: string;
  entity: string;
  signal: string;
  summary: string;
  /** The change that came right before it, when one did. */
  change: string | null;
  confidence: RcaConfidence;
  fix: string;
}

export interface IncidentEvent {
  ts: number;
  type: 'change' | 'anomaly' | 'recovered';
  text: string;
  actor?: string;
}

export interface Incident {
  id: string;
  started: number;
  resolved: number | null;
  status: IncidentStatus;
  severity: 'critical' | 'warning';
  title: string;
  symptom: string;
  rootCause: IncidentRootCause;
  affectedAgents: string[];
  evidence: string[];
  timeline: IncidentEvent[];
}

export interface IncidentReport {
  incidents: Incident[];
  /** Data sources the analysis could not read. */
  notes: string[];
}

export interface AgentChangeResult {
  /** "ok", or the LLM gateway's error when it did not apply the change. */
  gateway: string;
}

export interface AgentRemoveResult extends AgentChangeResult {
  /** "ok", or why the agent's telemetry token may still work; absent from servers that do not delete it. */
  telemetryToken?: string;
}

export type AgentHarness = 'claude-code' | 'openai-sdk' | 'other';

/** An agent PMM sees in its telemetry (traces, OTLP metrics, QAN tags) but does not govern. */
export interface ObservedAgent {
  name: string;
  /** traces, metrics or qan */
  sources: string[];
  /** What the telemetry says it is: "Claude Code", "OpenTelemetry GenAI agent", ... */
  kinds: string[];
  events: number;
  firstSeen: number;
  lastSeen: number;
}

export interface NewAgent {
  name: string;
  harness: AgentHarness;
  description?: string;
  model?: string;
  team?: string;
  repo?: string;
  maxBudget?: number;
  databases?: string[];
}

/** What to set up on the agent's side; the two tokens are shown once. */
export interface AgentSetup {
  agent: string;
  harness: AgentHarness;
  env: Record<string, string>;
  /** Instructions an AI assistant can follow to wire the agent to PMM. */
  prompt: string;
  dashboard: string;
}

export interface HarnessOptions {
  harnesses: { id: AgentHarness; name: string }[];
  models: string[];
}

export type GatewayMode = 'builtin' | 'external';

/** The LLM gateway PMM governs; only one of the two gets agent keys. */
export interface GatewayState {
  mode: GatewayMode;
  externalUrl: string;
  externalPublicUrl: string;
  hasMasterKey: boolean;
  builtinUrl: string;
  /** Where agents send model and MCP calls, from outside PMM. */
  agentUrl: string;
  reachable: boolean;
  error?: string;
  models: string[];
  neededModels: string[];
  changedAt: number | null;
  /** Whether an admin turned the gateway built into PMM on; it runs only while PMM governs it. */
  builtinEnabled: boolean;
  /** The built-in gateway's process: running, starting, stopped, backoff, fatal or unknown. */
  builtinState: string;
}

export interface GatewayUpdate {
  mode: GatewayMode;
  url?: string;
  /** Empty keeps the saved key when the URL is unchanged. */
  masterKey?: string;
  publicUrl?: string;
}

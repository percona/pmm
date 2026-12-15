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
  /** Who approved or rejected it; empty while it waits. */
  decidedBy: string;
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

/** A person who works through a shared agent with a gateway key of their own. */
export interface AgentMember {
  email: string;
  blocked: boolean;
  hasKey: boolean;
  /** Epoch ms of their last telemetry, or null when PMM has none from the last `days`. */
  lastSeen: number | null;
  sessions: number;
  costUsd: number | null;
  changedBy: string;
  changedAt: number | null;
}

export interface AgentMembers {
  agentBlocked: boolean;
  days: number;
  people: AgentMember[];
  /** Set when part of the list could not be read. */
  note: string;
}

export interface AgentChangeResult {
  /** "ok", or the LLM gateway's error when it did not apply the change. */
  gateway: string;
  /** How a block reached the agent's keys made outside PMM: "ok: …", "n/a: …" or "gateway error: …". */
  keys?: string;
}

/** A gateway key that calls as an agent. PMM never has the secret of a key made outside PMM, and never shows one. */
export interface GatewayKey {
  id: string;
  /** The gateway's masked form of the secret, such as sk-...4fXQ. */
  name: string;
  alias: string;
  /** Who the key belongs to, or '' for a key of the agent itself. */
  person: string;
  team: string;
  issuedBy: 'pmm' | 'gateway';
  blocked: boolean;
  /** 'pmm' when an agent or person block in PMM blocked it, 'gateway' when someone blocked it on the gateway. */
  blockedBy: 'pmm' | 'gateway' | '';
  spendUsd: number;
  lastUsed: number | null;
}

export interface AgentRemoveResult extends AgentChangeResult {
  /** "ok", or why the agent's telemetry token may still work; absent from servers that do not delete it. */
  telemetryToken?: string;
}

export type AgentHarness = 'claude-code' | 'openai-sdk' | 'other';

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

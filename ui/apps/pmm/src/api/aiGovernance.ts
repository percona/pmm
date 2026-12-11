import type {
  AgentChangeResult,
  AgentRemoveResult,
  Approval,
  ApprovalDecision,
  ApprovalStatus,
  AuditRow,
  EvalState,
  GatewayMode,
  GatewayState,
  GatewayUpdate,
  GovernedAgent,
  PromptVersion,
  AgentSetup,
  HarnessOptions,
  IdentitiesState,
  Incident,
  NewAgent,
  ObservedAgent,
  IncidentReport,
  WorkloadIdentity,
  RecallSample,
  SqlScore,
} from 'types/aiGovernance.types';
import { aiGovernanceApi } from './api';

// Wire types: the governance service answers in snake_case.
interface RawAgent {
  name: string;
  blocked: boolean;
  max_budget: number;
  spend: number | null;
  prompt_version: string;
  permissions?: string[];
  pending_approvals?: number;
  has_llm_key?: boolean;
  harness?: string | null;
  identity?: { iss: string; sub: string; last_seen: number } | null;
}

interface RawIdentity {
  id: number;
  iss: string;
  sub: string;
  nickname?: string | null;
  agent?: string | null;
  status: WorkloadIdentity['status'];
  first_seen: number;
  last_seen: number;
  seen?: number;
}

interface RawApproval {
  id: number;
  agent: string;
  tool: string;
  args?: Record<string, unknown>;
  status: ApprovalStatus;
  created_at: number;
  decided_at?: number | null;
  result?: string | null;
  acting_for?: string | null;
}

interface RawAuditRow {
  ts: number;
  actor?: string | null;
  agent?: string | null;
  action?: string | null;
  tool?: string | null;
  result?: string | null;
  detail?: string | null;
}

interface RawSqlScore {
  ts: number;
  agent: string;
  tool?: string;
  prompt_version?: string;
  queryid: string;
  score: number;
  reasons?: string[];
  mean_ms: number;
  calls: number;
  query?: string;
}

interface RawEvalState {
  sql?: RawSqlScore[];
  // An empty object until the first sample.
  recall?: {
    recall_at_10?: number | null;
    ef_search?: number | null;
    index_present?: boolean;
    questions?: number;
    ts?: number;
  };
  status?: { sql_eval?: string; recall_eval?: string };
}

const toAgent = (a: RawAgent): GovernedAgent => ({
  name: a.name,
  blocked: !!a.blocked,
  maxBudget: a.max_budget,
  spend: a.spend ?? null,
  promptVersion: a.prompt_version,
  permissions: a.permissions ?? [],
  pendingApprovals: a.pending_approvals ?? 0,
  hasLlmKey: !!a.has_llm_key,
  harness: a.harness ?? null,
  identity: a.identity
    ? {
        iss: a.identity.iss,
        sub: a.identity.sub,
        lastSeen: a.identity.last_seen,
      }
    : null,
});

const toIdentity = (i: RawIdentity): WorkloadIdentity => ({
  id: i.id,
  iss: i.iss,
  sub: i.sub,
  nickname: i.nickname ?? null,
  agent: i.agent ?? null,
  status: i.status,
  firstSeen: i.first_seen,
  lastSeen: i.last_seen,
  seen: i.seen ?? 1,
});

export const listIdentities = async (): Promise<IdentitiesState> => {
  const res = await aiGovernanceApi.get<{
    identities?: RawIdentity[];
    platforms?: { issuer: string; name: string }[];
  }>('/identities');
  return {
    identities: (res.data.identities ?? []).map(toIdentity),
    platforms: (res.data.platforms ?? []).map(({ issuer, name }) => ({
      issuer,
      name,
    })),
  };
};

export const adoptIdentity = async (
  id: number,
  agent: string
): Promise<WorkloadIdentity> => {
  const res = await aiGovernanceApi.post<RawIdentity>(
    `/identities/${id}/adopt`,
    { agent }
  );
  return toIdentity(res.data);
};

export const rejectIdentity = async (id: number): Promise<WorkloadIdentity> => {
  const res = await aiGovernanceApi.post<RawIdentity>(
    `/identities/${id}/reject`
  );
  return toIdentity(res.data);
};

const toApproval = (a: RawApproval): Approval => ({
  id: a.id,
  agent: a.agent,
  tool: a.tool,
  args: a.args ?? {},
  status: a.status,
  createdAt: a.created_at,
  decidedAt: a.decided_at ?? null,
  result: a.result ?? null,
  actingFor: a.acting_for ?? '',
});

const toSqlScore = (s: RawSqlScore): SqlScore => ({
  ts: s.ts,
  agent: s.agent,
  tool: s.tool ?? '',
  promptVersion: s.prompt_version ?? '',
  queryid: s.queryid,
  score: s.score,
  reasons: s.reasons ?? [],
  meanMs: s.mean_ms,
  calls: s.calls,
  query: s.query ?? '',
});

const toRecall = (r: RawEvalState['recall']): RecallSample | null => {
  const recallAt10 = r?.recall_at_10;
  if (!r || recallAt10 == null) {
    return null;
  }
  return {
    recallAt10,
    efSearch: r.ef_search ?? null,
    indexPresent: !!r.index_present,
    questions: r.questions ?? 0,
    ts: r.ts ?? 0,
  };
};

export const listGovernedAgents = async (): Promise<GovernedAgent[]> => {
  const res = await aiGovernanceApi.get<RawAgent[]>('/agents');
  return res.data.map(toAgent);
};

const agentUrl = (name: string, action: string) =>
  `/agents/${encodeURIComponent(name)}/${action}`;

// The change is stored even when the LLM gateway refuses it; `gateway` says
// how the gateway answered.
const postAgentChange = async (
  name: string,
  action: string,
  body?: object
): Promise<AgentChangeResult> => {
  const res = await aiGovernanceApi.post<{ gateway?: string }>(
    agentUrl(name, action),
    body
  );
  return { gateway: res.data.gateway ?? 'ok' };
};

export const blockAgent = (name: string) => postAgentChange(name, 'block');

export const unblockAgent = (name: string) => postAgentChange(name, 'unblock');

export const setAgentBudget = (name: string, maxBudget: number) =>
  postAgentChange(name, 'budget', { max_budget: maxBudget });

export const setAgentPromptVersion = async (
  name: string,
  promptVersion: PromptVersion
): Promise<AgentChangeResult> => {
  await aiGovernanceApi.post(agentUrl(name, 'config'), {
    prompt_version: promptVersion,
  });
  return { gateway: 'ok' };
};

export const listApprovals = async (): Promise<Approval[]> => {
  const res = await aiGovernanceApi.get<RawApproval[]>('/approvals');
  return res.data.map(toApproval);
};

export const decideApproval = async (
  id: number,
  decision: ApprovalDecision
): Promise<Approval> => {
  const res = await aiGovernanceApi.post<RawApproval>(
    `/approvals/${id}/${decision}`
  );
  return toApproval(res.data);
};

export const listAuditRows = async (limit: number): Promise<AuditRow[]> => {
  const res = await aiGovernanceApi.get<RawAuditRow[]>('/audit', {
    params: { limit },
  });
  return res.data.map((r) => ({
    ts: r.ts,
    actor: r.actor ?? '',
    agent: r.agent ?? '',
    action: r.action ?? '',
    tool: r.tool ?? '',
    result: r.result ?? '',
    detail: r.detail ?? '',
  }));
};

export const getEvalState = async (): Promise<EvalState> => {
  const res = await aiGovernanceApi.get<RawEvalState>('/evals');
  return {
    sql: (res.data.sql ?? []).map(toSqlScore),
    recall: toRecall(res.data.recall),
    sqlEvalStatus: res.data.status?.sql_eval ?? '',
    recallEvalStatus: res.data.status?.recall_eval ?? '',
  };
};

interface RawIncident extends Omit<
  Incident,
  'rootCause' | 'affectedAgents' | 'evidence' | 'timeline'
> {
  root_cause: Incident['rootCause'];
  affected_agents?: string[];
  evidence?: { text: string }[];
  timeline?: {
    t: number;
    type: Incident['timeline'][number]['type'];
    text: string;
    actor?: string;
  }[];
}

const toIncident = ({
  root_cause,
  affected_agents,
  evidence,
  timeline,
  ...rest
}: RawIncident): Incident => ({
  ...rest,
  rootCause: root_cause,
  affectedAgents: affected_agents ?? [],
  evidence: (evidence ?? []).map((e) => e.text),
  timeline: (timeline ?? []).map(({ t, ...e }) => ({ ...e, ts: t })),
});

export const getIncidents = async (hours: number): Promise<IncidentReport> => {
  const res = await aiGovernanceApi.get<{
    incidents?: RawIncident[];
    notes?: string[];
  }>('/incidents', { params: { hours } });
  return {
    incidents: (res.data.incidents ?? []).map(toIncident),
    notes: res.data.notes ?? [],
  };
};

interface RawObservedAgent {
  name: string;
  sources?: string[];
  kinds?: string[];
  events?: number;
  first_seen: number;
  last_seen: number;
}

export const listObservedAgents = async (
  days = 7
): Promise<ObservedAgent[]> => {
  const res = await aiGovernanceApi.get<{ agents?: RawObservedAgent[] }>(
    '/observed',
    { params: { days } }
  );
  return (res.data.agents ?? []).map((a) => ({
    name: a.name,
    sources: a.sources ?? [],
    kinds: a.kinds ?? [],
    events: a.events ?? 0,
    firstSeen: a.first_seen,
    lastSeen: a.last_seen,
  }));
};

export const getHarnessOptions = async (): Promise<HarnessOptions> => {
  const res = await aiGovernanceApi.get<HarnessOptions>('/harnesses');
  return { harnesses: res.data.harnesses ?? [], models: res.data.models ?? [] };
};

export const addAgent = async (agent: NewAgent): Promise<AgentSetup> => {
  const res = await aiGovernanceApi.post<AgentSetup>('/agents', {
    name: agent.name,
    harness: agent.harness,
    description: agent.description,
    model: agent.model,
    team: agent.team,
    repo: agent.repo,
    max_budget: agent.maxBudget,
    databases: agent.databases,
  });
  return res.data;
};

export const removeAgent = async (name: string): Promise<AgentRemoveResult> => {
  const res = await aiGovernanceApi.delete<{
    gateway?: string;
    telemetry_token?: string;
  }>(`/agents/${encodeURIComponent(name)}`);
  return {
    gateway: res.data.gateway ?? 'ok',
    telemetryToken: res.data.telemetry_token,
  };
};

interface RawGatewayState {
  mode: GatewayMode;
  external_url?: string;
  external_public_url?: string;
  has_master_key?: boolean;
  builtin_url?: string;
  agent_urls?: { public?: string };
  status?: { reachable?: boolean; error?: string; models?: string[] };
  needed_models?: string[];
  changed_at?: number | null;
  builtin_enabled?: boolean;
  builtin_state?: string;
}

const toGatewayState = (g: RawGatewayState): GatewayState => ({
  mode: g.mode,
  externalUrl: g.external_url ?? '',
  externalPublicUrl: g.external_public_url ?? '',
  hasMasterKey: !!g.has_master_key,
  builtinUrl: g.builtin_url ?? '',
  agentUrl: g.agent_urls?.public ?? '',
  reachable: !!g.status?.reachable,
  error: g.status?.error,
  models: g.status?.models ?? [],
  neededModels: g.needed_models ?? [],
  changedAt: g.changed_at ?? null,
  builtinEnabled: !!g.builtin_enabled,
  builtinState: g.builtin_state ?? 'unknown',
});

export const getGateway = async (): Promise<GatewayState> => {
  const res = await aiGovernanceApi.get<RawGatewayState>('/gateway');
  return toGatewayState(res.data);
};

export const setGateway = async (
  update: GatewayUpdate
): Promise<GatewayState> => {
  const res = await aiGovernanceApi.put<RawGatewayState>('/gateway', {
    mode: update.mode,
    url: update.url,
    master_key: update.masterKey,
    public_url: update.publicUrl,
  });
  return toGatewayState(res.data);
};

export const setBuiltinGateway = async (
  enabled: boolean
): Promise<GatewayState> => {
  const res = await aiGovernanceApi.put<RawGatewayState>('/gateway', {
    builtin_enabled: enabled,
  });
  return toGatewayState(res.data);
};

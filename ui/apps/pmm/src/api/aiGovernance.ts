import type {
  AgentChangeResult,
  AgentMembers,
  AgentRemoveResult,
  Approval,
  GatewayKey,
  ApprovalDecision,
  ApprovalStatus,
  AuditRow,
  GovernedAgent,
  PromptVersion,
  AgentSetup,
  HarnessOptions,
  IdentitiesState,
  Incident,
  NewAgent,
  IncidentReport,
  WorkloadIdentity,
} from "types/aiGovernance.types";
import { aiGovernanceApi } from "./api";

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
  status: WorkloadIdentity["status"];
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
  decided_by?: string | null;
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
  }>("/identities");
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
  agent: string,
): Promise<WorkloadIdentity> => {
  const res = await aiGovernanceApi.post<RawIdentity>(
    `/identities/${id}/adopt`,
    { agent },
  );
  return toIdentity(res.data);
};

export const rejectIdentity = async (id: number): Promise<WorkloadIdentity> => {
  const res = await aiGovernanceApi.post<RawIdentity>(
    `/identities/${id}/reject`,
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
  actingFor: a.acting_for ?? "",
  decidedBy: a.decided_by ?? "",
});

export const listGovernedAgents = async (): Promise<GovernedAgent[]> => {
  const res = await aiGovernanceApi.get<RawAgent[]>("/agents");
  return res.data.map(toAgent);
};

const agentUrl = (name: string, action: string) =>
  `/agents/${encodeURIComponent(name)}/${action}`;

// The change is stored even when the LLM gateway refuses it; `gateway` says
// how the gateway answered.
const postAgentChange = async (
  name: string,
  action: string,
  body?: object,
): Promise<AgentChangeResult> => {
  const res = await aiGovernanceApi.post<{ gateway?: string; keys?: string }>(
    agentUrl(name, action),
    body,
  );
  return { gateway: res.data.gateway ?? "ok", keys: res.data.keys };
};

export const blockAgent = (name: string) => postAgentChange(name, "block");

export const unblockAgent = (name: string) => postAgentChange(name, "unblock");

interface RawMember {
  email: string;
  blocked?: boolean;
  has_key?: boolean;
  last_seen?: string | null;
  sessions?: number;
  cost_usd?: number | null;
  changed_by?: string;
  changed_at?: string | null;
}

const toMs = (t?: string | null): number | null => (t ? Date.parse(t) : null);

export const listAgentMembers = async (name: string): Promise<AgentMembers> => {
  const res = await aiGovernanceApi.get<{
    agent_blocked?: boolean;
    days?: number;
    people?: RawMember[];
    note?: string;
  }>(agentUrl(name, "members"));
  return {
    agentBlocked: !!res.data.agent_blocked,
    days: res.data.days ?? 30,
    note: res.data.note ?? "",
    people: (res.data.people ?? []).map((m) => ({
      email: m.email,
      blocked: !!m.blocked,
      hasKey: !!m.has_key,
      lastSeen: toMs(m.last_seen),
      sessions: m.sessions ?? 0,
      costUsd: m.cost_usd ?? null,
      changedBy: m.changed_by ?? "",
      changedAt: toMs(m.changed_at),
    })),
  };
};

interface RawKey {
  id: string;
  name?: string;
  alias?: string;
  person?: string;
  team?: string;
  issued_by?: string;
  blocked?: boolean;
  blocked_by?: string;
  spend?: number;
  last_active?: string;
}

const toTime = (s?: string | null): number | null => {
  const t = s ? Date.parse(s) : NaN;
  return Number.isNaN(t) ? null : t;
};

export const listAgentKeys = async (name: string): Promise<GatewayKey[]> => {
  const res = await aiGovernanceApi.get<{ keys?: RawKey[] }>(
    agentUrl(name, "keys"),
  );
  return (res.data.keys ?? []).map((k) => ({
    id: k.id,
    name: k.name ?? "",
    alias: k.alias ?? "",
    person: k.person ?? "",
    team: k.team ?? "",
    issuedBy: k.issued_by === "pmm" ? "pmm" : "gateway",
    blocked: !!k.blocked,
    blockedBy:
      k.blocked_by === "pmm" || k.blocked_by === "gateway" ? k.blocked_by : "",
    spendUsd: k.spend ?? 0,
    lastUsed: toTime(k.last_active),
  }));
};

export const setMemberBlocked = (
  name: string,
  email: string,
  blocked: boolean,
) =>
  postAgentChange(
    name,
    `members/${encodeURIComponent(email)}/${blocked ? "block" : "unblock"}`,
  );

export const setAgentBudget = (name: string, maxBudget: number) =>
  postAgentChange(name, "budget", { max_budget: maxBudget });

export const setAgentPromptVersion = async (
  name: string,
  promptVersion: PromptVersion,
): Promise<AgentChangeResult> => {
  await aiGovernanceApi.post(agentUrl(name, "config"), {
    prompt_version: promptVersion,
  });
  return { gateway: "ok" };
};

export const listApprovals = async (): Promise<Approval[]> => {
  const res = await aiGovernanceApi.get<RawApproval[]>("/approvals");
  return res.data.map(toApproval);
};

export const decideApproval = async (
  id: number,
  decision: ApprovalDecision,
): Promise<Approval> => {
  const res = await aiGovernanceApi.post<RawApproval>(
    `/approvals/${id}/${decision}`,
  );
  return toApproval(res.data);
};

export const listAuditRows = async (limit: number): Promise<AuditRow[]> => {
  const res = await aiGovernanceApi.get<RawAuditRow[]>("/audit", {
    params: { limit },
  });
  return res.data.map((r) => ({
    ts: r.ts,
    actor: r.actor ?? "",
    agent: r.agent ?? "",
    action: r.action ?? "",
    tool: r.tool ?? "",
    result: r.result ?? "",
    detail: r.detail ?? "",
  }));
};

interface RawIncident extends Omit<
  Incident,
  "rootCause" | "affectedAgents" | "evidence" | "timeline"
> {
  root_cause: Incident["rootCause"];
  affected_agents?: string[];
  evidence?: { text: string }[];
  timeline?: {
    t: number;
    type: Incident["timeline"][number]["type"];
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
  }>("/incidents", { params: { hours } });
  return {
    incidents: (res.data.incidents ?? []).map(toIncident),
    notes: res.data.notes ?? [],
  };
};

export const getHarnessOptions = async (): Promise<HarnessOptions> => {
  const res = await aiGovernanceApi.get<HarnessOptions>("/harnesses");
  return { harnesses: res.data.harnesses ?? [], models: res.data.models ?? [] };
};

export const addAgent = async (agent: NewAgent): Promise<AgentSetup> => {
  const res = await aiGovernanceApi.post<AgentSetup>("/agents", {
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
    gateway: res.data.gateway ?? "ok",
    telemetryToken: res.data.telemetry_token,
  };
};

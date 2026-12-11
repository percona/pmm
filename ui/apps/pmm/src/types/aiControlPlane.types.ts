/** Times are Unix milliseconds; the API sends RFC3339 and api/aiControlPlane.ts converts them. */

export type AgentKind = 'governed' | 'observed';

export type InventoryStatus = 'active' | 'blocked' | 'idle';

/** The two places where PMM can act on an agent. */
export interface AgentDoors {
  /** The agent calls models through the customer's LLM gateway that PMM manages. */
  gateway: boolean;
  /** The agent reaches databases through PMM's database tools or a role PMM reviews. */
  database: boolean;
}

export interface InventoryAgent {
  name: string;
  kind: AgentKind;
  status: InventoryStatus;
  owner: string;
  team: string;
  description: string;
  framework: string;
  models: string[];
  tools: string[];
  mcpServers: string[];
  doors: AgentDoors;
  runs: number;
  errors: number;
  /** 0 to 1. */
  errorRate: number;
  costUsd: number;
  /** Where its cost comes from: the gateway's spend, or what the agent reports itself; empty when unknown. */
  costSource: string;
  budgetUsd: number | null;
  spendUsd: number | null;
  /** The end users (OTel enduser.id) it worked for in the window. */
  actingFor: string[];
  actingForUsers: number;
  lastSeen: number | null;
  verified: boolean;
}

export interface AgentClaim {
  owner: string;
  team: string;
  description: string;
}

export interface OverviewPoint {
  t: number;
  costUsd: number;
  runs: number;
  errors: number;
}

export interface TopAgent {
  name: string;
  kind: AgentKind;
  runs: number;
  costUsd: number;
  errorRate: number;
}

export interface Overview {
  windowHours: number;
  agents: { governed: number; observed: number; blocked: number };
  runs: number;
  errors: number;
  costUsd: number;
  /** The two parts of costUsd; null from servers that do not split it. */
  costGatewayUsd: number | null;
  costReportedUsd: number | null;
  firingAlerts: number;
  pendingApprovals: number;
  dataActions: { reads: number; writes: number };
  series: OverviewPoint[];
  topAgents: TopAgent[];
}

export type DataActionKind = 'read' | 'write' | 'ddl';

export type DataActionDecision =
  | 'auto'
  | 'approved'
  | 'rejected'
  | 'pending'
  | 'blocked';

export interface DataAction {
  time: number;
  agent: string;
  actingFor: string;
  tool: string;
  database: string;
  kind: DataActionKind;
  statement: string;
  rows: number | null;
  durationMs: number | null;
  decision: DataActionDecision;
  decidedBy: string;
  approvalId: number | null;
  traceId: string;
  queryId: string;
  source: 'pmm-tools' | 'qan';
}

export interface DataActions {
  actions: DataAction[];
  totals: {
    reads: number;
    writes: number;
    ddl: number;
    pending: number;
    rejected: number;
  };
}

export type FindingSeverity = 'critical' | 'warning' | 'info';

export interface RoleFinding {
  severity: FindingSeverity;
  text: string;
  fixSql: string;
}

export interface DbRole {
  agent: string;
  role: string;
  database: string;
  serviceName: string;
  canLogin: boolean;
  superuser: boolean;
  bypassRls: boolean;
  grants: { object: string; privileges: string[] }[];
  used: { object: string; commands: string[] }[];
  findings: RoleFinding[];
  checkedAt: number | null;
  /** Why PMM could not inspect the role; empty when it could. */
  error: string;
}

export type AlertRule = 'budget' | 'error_rate' | 'new_agent' | 'blocked_call';

export interface AgentAlert {
  id: string;
  rule: AlertRule;
  severity: FindingSeverity;
  agent: string;
  title: string;
  detail: string;
  state: 'firing' | 'resolved';
  startedAt: number;
  resolvedAt: number | null;
  acknowledgedBy: string;
  acknowledgedAt: number | null;
}

export interface MaskingRule {
  name: string;
  pattern: string;
  replacement: string;
  enabled: boolean;
}

export type ExportFormat = 'json' | 'splunk_hec';

export interface ControlPlaneSettings {
  gateway: {
    kind: string;
    url: string;
    /** The URL agents outside PMM use, when it differs from url. */
    publicUrl: string;
    adminKeySet: boolean;
    /** Where the URL comes from: these settings, PMM Server's environment, or nowhere yet. */
    source: 'settings' | 'environment' | 'none';
    /** Where agents send model and MCP calls. */
    agentUrl: string;
    /** Models the agents PMM knows use. */
    neededModels: string[];
    changedAt: number | null;
    reachable: boolean;
    models: string[];
    error: string;
  };
  content: {
    storeContent: boolean;
    maskingRules: MaskingRule[];
  };
  alerts: {
    budgetPercent: number;
    errorRatePercent: number;
    minRuns: number;
    windowMinutes: number;
    newAgents: boolean;
    blockedCalls: boolean;
  };
  export: {
    webhookUrl: string;
    format: ExportFormat;
    tokenSet: boolean;
    events: { audit: boolean; alerts: boolean };
  };
}

/** A partial update; a secret is sent only when it is set, and never read back. */
export interface ControlPlaneSettingsUpdate {
  gateway?: { url?: string; adminKey?: string; publicUrl?: string };
  content?: Partial<ControlPlaneSettings['content']>;
  alerts?: Partial<ControlPlaneSettings['alerts']>;
  export?: Partial<Omit<ControlPlaneSettings['export'], 'tokenSet'>> & {
    token?: string;
  };
}

export interface ExportTestResult {
  ok: boolean;
  status: number | null;
  error: string;
}

export interface DbAccessState {
  /** Service ID ("*" for every service) to the user PMM runs approved statements as. */
  admin: Record<string, string>;
  agentRoles: string[];
}

export interface DbAccessUpdate {
  admin?: Record<string, { username: string; password: string }>;
  agentPasswords?: Record<string, string>;
}

export interface UsagePerson {
  user: string;
  team: string;
  sessions: number;
  costUsd: number;
  tokens: number;
  linesAdded: number;
  commits: number;
  activeMinutes: number;
}

export interface NamedCount {
  name: string;
  calls: number;
}

export interface CodingUsage {
  people: UsagePerson[];
  teams: { team: string; people: number; costUsd: number }[];
  repos: { repo: string; people: number; costUsd: number }[];
  series: { t: number; costUsd: number; sessions: number }[];
  models: { model: string; costUsd: number }[];
  tools: NamedCount[];
  skills: NamedCount[];
  mcp: NamedCount[];
}

export type AuditExportFormat = 'csv' | 'json';

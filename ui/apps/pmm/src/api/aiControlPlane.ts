import type {
  AgentAlert,
  AgentClaim,
  AuditExportFormat,
  CodingUsage,
  ControlPlaneSettings,
  ControlPlaneSettingsUpdate,
  DataActions,
  DbAccessState,
  DbAccessUpdate,
  DbRole,
  ExportTestResult,
  InventoryAgent,
  Overview,
} from 'types/aiControlPlane.types';
import { aiGovernanceApi } from './api';

// Wire types: every field the control plane API sends, in its own snake_case. A renamed field is fixed here only.

interface RawInventoryAgent {
  name: string;
  kind: InventoryAgent['kind'];
  status?: InventoryAgent['status'];
  owner?: string;
  team?: string;
  description?: string;
  framework?: string;
  models?: string[];
  tools?: string[];
  mcp_servers?: string[];
  doors?: { gateway?: boolean; database?: boolean };
  runs?: number;
  errors?: number;
  error_rate?: number;
  cost_usd?: number;
  cost_source?: string | null;
  budget_usd?: number | null;
  spend_usd?: number | null;
  acting_for_users?: string[] | number | null;
  last_seen?: string | null;
  verified?: boolean;
}

interface RawOverview {
  window_hours?: number;
  agents?: { governed?: number; observed?: number; blocked?: number };
  runs?: number;
  errors?: number;
  cost_usd?: number;
  cost_gateway_usd?: number | null;
  cost_reported_usd?: number | null;
  firing_alerts?: number;
  pending_approvals?: number;
  data_actions?: { reads?: number; writes?: number };
  series?: { t: string; cost_usd?: number; runs?: number; errors?: number }[];
  top_agents?: {
    name: string;
    kind: InventoryAgent['kind'];
    runs?: number;
    cost_usd?: number;
    error_rate?: number;
  }[];
}

interface RawDataAction {
  time: string;
  agent: string;
  acting_for?: string;
  tool?: string;
  database?: string;
  kind: DataActions['actions'][number]['kind'];
  statement?: string;
  rows?: number | null;
  duration_ms?: number | null;
  decision: DataActions['actions'][number]['decision'];
  decided_by?: string;
  approval_id?: number | null;
  trace_id?: string;
  queryid?: string;
  source?: DataActions['actions'][number]['source'];
}

interface RawDataActions {
  actions?: RawDataAction[];
  totals?: Partial<DataActions['totals']>;
}

interface RawDbRole {
  agent: string;
  role: string;
  database?: string;
  service_name?: string;
  can_login?: boolean;
  superuser?: boolean;
  bypass_rls?: boolean;
  grants?: { object: string; privileges?: string[] }[];
  used?: { object: string; commands?: string[] }[];
  findings?: {
    severity: DbRole['findings'][number]['severity'];
    text: string;
    fix_sql?: string;
  }[];
  checked_at?: string | null;
  error?: string | null;
}

interface RawAlert {
  id: string | number;
  rule: AgentAlert['rule'];
  severity: AgentAlert['severity'];
  agent?: string;
  title: string;
  detail?: string;
  state: AgentAlert['state'];
  started_at: string;
  resolved_at?: string | null;
  acknowledged_by?: string | null;
  acknowledged_at?: string | null;
}

interface RawSettings {
  gateway?: {
    kind?: string;
    url?: string;
    public_url?: string;
    admin_key_set?: boolean;
    source?: ControlPlaneSettings['gateway']['source'];
    agent_urls?: { internal?: string; public?: string };
    needed_models?: string[];
    changed_at?: string | null;
    status?: {
      reachable?: boolean;
      models?: string[] | null;
      error?: string | null;
    };
  };
  content?: {
    store_content?: boolean;
    masking_rules?: {
      name: string;
      pattern: string;
      replacement: string;
      enabled?: boolean;
    }[];
  };
  alerts?: {
    budget_percent?: number;
    error_rate_percent?: number;
    min_runs?: number;
    window_minutes?: number;
    new_agents?: boolean;
    blocked_calls?: boolean;
  };
  export?: {
    webhook_url?: string;
    format?: ControlPlaneSettings['export']['format'];
    token_set?: boolean;
    events?: { audit?: boolean; alerts?: boolean };
  };
}

interface RawUsage {
  people?: {
    user: string;
    team?: string;
    sessions?: number;
    cost_usd?: number;
    tokens?: number;
    lines_added?: number;
    commits?: number;
    active_minutes?: number;
  }[];
  teams?: { team: string; people?: number; cost_usd?: number }[];
  repos?: { repo: string; people?: number; cost_usd?: number }[];
  series?: { t: string; cost_usd?: number; sessions?: number }[];
  models?: { model: string; cost_usd?: number }[];
  tools?: { name: string; calls?: number }[];
  skills?: { name: string; calls?: number }[];
  mcp?: { name: string; calls?: number }[];
}

const ms = (time?: string | null): number | null => {
  const t = time ? Date.parse(time) : NaN;
  return Number.isFinite(t) ? t : null;
};

// The design leaves the scale open, so a value above 1 is read as a percentage.
const rate = (value: number | undefined, errors = 0, runs = 0): number => {
  if (value == null) {
    return runs ? errors / runs : 0;
  }
  return value > 1 ? value / 100 : value;
};

export const toInventoryAgent = (a: RawInventoryAgent): InventoryAgent => ({
  name: a.name,
  kind: a.kind,
  status: a.status ?? 'active',
  owner: a.owner ?? '',
  team: a.team ?? '',
  description: a.description ?? '',
  framework: a.framework ?? '',
  models: a.models ?? [],
  tools: a.tools ?? [],
  mcpServers: a.mcp_servers ?? [],
  doors: { gateway: !!a.doors?.gateway, database: !!a.doors?.database },
  runs: a.runs ?? 0,
  errors: a.errors ?? 0,
  errorRate: rate(a.error_rate, a.errors, a.runs),
  costUsd: a.cost_usd ?? 0,
  costSource: a.cost_source ?? '',
  budgetUsd: a.budget_usd ?? null,
  spendUsd: a.spend_usd ?? null,
  actingFor: Array.isArray(a.acting_for_users) ? a.acting_for_users : [],
  actingForUsers: Array.isArray(a.acting_for_users)
    ? a.acting_for_users.length
    : (a.acting_for_users ?? 0),
  lastSeen: ms(a.last_seen),
  verified: !!a.verified,
});

export const toOverview = (o: RawOverview, hours: number): Overview => ({
  windowHours: o.window_hours ?? hours,
  agents: {
    governed: o.agents?.governed ?? 0,
    observed: o.agents?.observed ?? 0,
    blocked: o.agents?.blocked ?? 0,
  },
  runs: o.runs ?? 0,
  errors: o.errors ?? 0,
  costUsd: o.cost_usd ?? 0,
  costGatewayUsd: o.cost_gateway_usd ?? null,
  costReportedUsd: o.cost_reported_usd ?? null,
  firingAlerts: o.firing_alerts ?? 0,
  pendingApprovals: o.pending_approvals ?? 0,
  dataActions: {
    reads: o.data_actions?.reads ?? 0,
    writes: o.data_actions?.writes ?? 0,
  },
  series: (o.series ?? []).flatMap((p) => {
    const t = ms(p.t);
    return t === null
      ? []
      : [
          {
            t,
            costUsd: p.cost_usd ?? 0,
            runs: p.runs ?? 0,
            errors: p.errors ?? 0,
          },
        ];
  }),
  topAgents: (o.top_agents ?? []).map((a) => ({
    name: a.name,
    kind: a.kind,
    runs: a.runs ?? 0,
    costUsd: a.cost_usd ?? 0,
    errorRate: rate(a.error_rate),
  })),
});

export const toDataActions = (d: RawDataActions): DataActions => ({
  actions: (d.actions ?? []).map((a) => ({
    time: ms(a.time) ?? 0,
    agent: a.agent,
    actingFor: a.acting_for ?? '',
    tool: a.tool ?? '',
    database: a.database ?? '',
    kind: a.kind,
    statement: a.statement ?? '',
    rows: a.rows ?? null,
    durationMs: a.duration_ms ?? null,
    decision: a.decision,
    decidedBy: a.decided_by ?? '',
    approvalId: a.approval_id ?? null,
    traceId: a.trace_id ?? '',
    queryId: a.queryid ?? '',
    source: a.source ?? 'pmm-tools',
  })),
  totals: {
    reads: d.totals?.reads ?? 0,
    writes: d.totals?.writes ?? 0,
    ddl: d.totals?.ddl ?? 0,
    pending: d.totals?.pending ?? 0,
    rejected: d.totals?.rejected ?? 0,
  },
});

export const toDbRole = (r: RawDbRole): DbRole => ({
  agent: r.agent,
  role: r.role,
  database: r.database ?? '',
  serviceName: r.service_name ?? '',
  canLogin: !!r.can_login,
  superuser: !!r.superuser,
  bypassRls: !!r.bypass_rls,
  grants: (r.grants ?? []).map((g) => ({
    object: g.object,
    privileges: g.privileges ?? [],
  })),
  used: (r.used ?? []).map((u) => ({
    object: u.object,
    commands: u.commands ?? [],
  })),
  findings: (r.findings ?? []).map((f) => ({
    severity: f.severity,
    text: f.text,
    fixSql: f.fix_sql ?? '',
  })),
  checkedAt: ms(r.checked_at),
  error: r.error ?? '',
});

export const toAlert = (a: RawAlert): AgentAlert => ({
  id: String(a.id),
  rule: a.rule,
  severity: a.severity,
  agent: a.agent ?? '',
  title: a.title,
  detail: a.detail ?? '',
  state: a.state,
  startedAt: ms(a.started_at) ?? 0,
  resolvedAt: ms(a.resolved_at),
  acknowledgedBy: a.acknowledged_by ?? '',
  acknowledgedAt: ms(a.acknowledged_at),
});

export const toSettings = (s: RawSettings): ControlPlaneSettings => ({
  gateway: {
    kind: s.gateway?.kind ?? 'litellm',
    url: s.gateway?.url ?? '',
    publicUrl: s.gateway?.public_url ?? '',
    adminKeySet: !!s.gateway?.admin_key_set,
    source: s.gateway?.source ?? (s.gateway?.url ? 'settings' : 'none'),
    agentUrl:
      s.gateway?.agent_urls?.public || s.gateway?.agent_urls?.internal || '',
    neededModels: s.gateway?.needed_models ?? [],
    changedAt: ms(s.gateway?.changed_at),
    reachable: !!s.gateway?.status?.reachable,
    models: s.gateway?.status?.models ?? [],
    error: s.gateway?.status?.error ?? '',
  },
  content: {
    storeContent: !!s.content?.store_content,
    maskingRules: (s.content?.masking_rules ?? []).map((r) => ({
      name: r.name,
      pattern: r.pattern,
      replacement: r.replacement,
      enabled: r.enabled ?? true,
    })),
  },
  alerts: {
    budgetPercent: s.alerts?.budget_percent ?? 80,
    errorRatePercent: s.alerts?.error_rate_percent ?? 20,
    minRuns: s.alerts?.min_runs ?? 5,
    windowMinutes: s.alerts?.window_minutes ?? 15,
    newAgents: s.alerts?.new_agents ?? true,
    blockedCalls: s.alerts?.blocked_calls ?? true,
  },
  export: {
    webhookUrl: s.export?.webhook_url ?? '',
    format: s.export?.format ?? 'json',
    tokenSet: !!s.export?.token_set,
    events: {
      audit: s.export?.events?.audit ?? true,
      alerts: s.export?.events?.alerts ?? true,
    },
  },
});

const defined = <T extends object>(o: T) =>
  Object.fromEntries(
    Object.entries(o).filter(([, v]) => v !== undefined)
  ) as Partial<T>;

export const toRawSettingsUpdate = (u: ControlPlaneSettingsUpdate) =>
  defined({
    gateway: u.gateway
      ? defined({
          url: u.gateway.url,
          admin_key: u.gateway.adminKey || undefined,
          public_url: u.gateway.publicUrl,
        })
      : undefined,
    content: u.content
      ? defined({
          store_content: u.content.storeContent,
          masking_rules: u.content.maskingRules,
        })
      : undefined,
    alerts: u.alerts
      ? defined({
          budget_percent: u.alerts.budgetPercent,
          error_rate_percent: u.alerts.errorRatePercent,
          min_runs: u.alerts.minRuns,
          window_minutes: u.alerts.windowMinutes,
          new_agents: u.alerts.newAgents,
          blocked_calls: u.alerts.blockedCalls,
        })
      : undefined,
    export: u.export
      ? defined({
          webhook_url: u.export.webhookUrl,
          format: u.export.format,
          token: u.export.token || undefined,
          events: u.export.events,
        })
      : undefined,
  });

export const toUsage = (u: RawUsage): CodingUsage => ({
  people: (u.people ?? []).map((p) => ({
    user: p.user,
    team: p.team ?? '',
    sessions: p.sessions ?? 0,
    costUsd: p.cost_usd ?? 0,
    tokens: p.tokens ?? 0,
    linesAdded: p.lines_added ?? 0,
    commits: p.commits ?? 0,
    activeMinutes: p.active_minutes ?? 0,
  })),
  teams: (u.teams ?? []).map((t) => ({
    team: t.team,
    people: t.people ?? 0,
    costUsd: t.cost_usd ?? 0,
  })),
  repos: (u.repos ?? []).map((r) => ({
    repo: r.repo,
    people: r.people ?? 0,
    costUsd: r.cost_usd ?? 0,
  })),
  series: (u.series ?? []).flatMap((p) => {
    const t = ms(p.t);
    return t === null
      ? []
      : [{ t, costUsd: p.cost_usd ?? 0, sessions: p.sessions ?? 0 }];
  }),
  models: (u.models ?? []).map((m) => ({
    model: m.model,
    costUsd: m.cost_usd ?? 0,
  })),
  tools: (u.tools ?? []).map((t) => ({ name: t.name, calls: t.calls ?? 0 })),
  skills: (u.skills ?? []).map((t) => ({ name: t.name, calls: t.calls ?? 0 })),
  mcp: (u.mcp ?? []).map((t) => ({ name: t.name, calls: t.calls ?? 0 })),
});

// Only the dev server can serve fixtures, so a production build never ships them.
const fixtureMode = (): string => {
  if (!import.meta.env.DEV) {
    return '';
  }
  const fromUrl = new URLSearchParams(window.location.search).get('fixtures');
  return fromUrl ?? import.meta.env.VITE_AI_FIXTURES ?? '';
};

const get = async <T>(path: string, params?: object): Promise<T> => {
  if (import.meta.env.DEV && fixtureMode()) {
    const { withFixture } = await import('./aiControlPlane.fixtures');
    return withFixture<T>(
      fixtureMode(),
      path,
      params,
      async () => (await aiGovernanceApi.get<T>(path, { params })).data
    );
  }
  return (await aiGovernanceApi.get<T>(path, { params })).data;
};

const post = async <T>(path: string, body?: object): Promise<T> => {
  if (import.meta.env.DEV && fixtureMode()) {
    const { withFixture } = await import('./aiControlPlane.fixtures');
    return withFixture<T>(
      fixtureMode(),
      `POST ${path}`,
      body,
      async () => (await aiGovernanceApi.post<T>(path, body)).data
    );
  }
  return (await aiGovernanceApi.post<T>(path, body)).data;
};

const put = async <T>(path: string, body: object): Promise<T> => {
  if (import.meta.env.DEV && fixtureMode()) {
    const { withFixture } = await import('./aiControlPlane.fixtures');
    return withFixture<T>(
      fixtureMode(),
      `PUT ${path}`,
      body,
      async () => (await aiGovernanceApi.put<T>(path, body)).data
    );
  }
  return (await aiGovernanceApi.put<T>(path, body)).data;
};

export const getOverview = async (hours: number): Promise<Overview> =>
  toOverview(await get<RawOverview>('overview', { hours }), hours);

export const listInventory = async (days = 7): Promise<InventoryAgent[]> =>
  (
    (await get<{ agents?: RawInventoryAgent[] }>('inventory', { days }))
      .agents ?? []
  ).map(toInventoryAgent);

export const claimAgent = async (name: string, claim: AgentClaim) => {
  await post(`inventory/${encodeURIComponent(name)}/claim`, claim);
};

export const listDataActions = async (
  hours: number,
  agent = '',
  kind = ''
): Promise<DataActions> =>
  toDataActions(
    await get<RawDataActions>(
      'data-actions',
      defined({ hours, agent: agent || undefined, kind: kind || undefined })
    )
  );

export const listDbRoles = async (): Promise<DbRole[]> =>
  ((await get<{ roles?: RawDbRole[] }>('db-roles')).roles ?? []).map(toDbRole);

export const applyDbRoleFix = async (
  agent: string,
  statements: string[]
): Promise<string[]> =>
  (
    await post<{ applied?: string[] }>(
      `db-roles/${encodeURIComponent(agent)}/apply`,
      { statements }
    )
  ).applied ?? [];

export const listAlerts = async (
  state: 'firing' | 'all'
): Promise<AgentAlert[]> =>
  ((await get<{ alerts?: RawAlert[] }>('alerts', { state })).alerts ?? []).map(
    toAlert
  );

export const ackAlert = async (id: string) => {
  await post(`alerts/${encodeURIComponent(id)}/ack`);
};

export const getSettings = async (): Promise<ControlPlaneSettings> =>
  toSettings(await get<RawSettings>('settings'));

export const updateSettings = async (
  update: ControlPlaneSettingsUpdate
): Promise<ControlPlaneSettings> =>
  toSettings(await put<RawSettings>('settings', toRawSettingsUpdate(update)));

export const testExport = async (): Promise<ExportTestResult> => {
  const r = await post<{ ok?: boolean; status?: number; error?: string }>(
    'settings/export/test'
  );
  return { ok: !!r.ok, status: r.status ?? null, error: r.error ?? '' };
};

export const getDbAccess = async (): Promise<DbAccessState> => {
  const r = await get<{
    admin?: Record<string, string>;
    agent_roles?: string[];
  }>('db-access');
  return { admin: r.admin ?? {}, agentRoles: r.agent_roles ?? [] };
};

export const setDbAccess = async (update: DbAccessUpdate) => {
  await put('db-access', {
    admin: update.admin,
    agent_passwords: update.agentPasswords,
  });
};

export const getUsage = async (days: number): Promise<CodingUsage> =>
  toUsage(await get<RawUsage>('usage', { days }));

export const setAgentPermissions = async (
  name: string,
  permissions: string[]
) => {
  await post(`agents/${encodeURIComponent(name)}/config`, { permissions });
};

/** The download URL, for a link the browser follows with the session cookie. */
export const auditExportUrl = (format: AuditExportFormat, hours: number) =>
  `${aiGovernanceApi.defaults.baseURL ?? ''}audit/export?${new URLSearchParams({
    format,
    hours: String(hours),
  })}`;

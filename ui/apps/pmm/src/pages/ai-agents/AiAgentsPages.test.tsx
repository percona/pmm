import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import {
  PMM_AI_AUDIT_PATH,
  PMM_AI_DATA_PATH,
  PMM_AI_OVERVIEW_PATH,
  PMM_AI_SETTINGS_PATH,
} from 'lib/constants';
import { Route, Routes, useLocation } from 'react-router-dom';
import type { AgentRunSummary } from 'types/agentRuns.types';
import type {
  AgentAlert,
  ControlPlaneSettings,
  DataActions,
  DbRole,
  InventoryAgent,
  Overview,
} from 'types/aiControlPlane.types';
import type {
  Approval,
  AuditRow,
  EvalState,
  GovernedAgent,
  IdentitiesState,
  Incident,
} from 'types/aiGovernance.types';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TEST_USER_ADMIN, TEST_USER_VIEWER } from 'utils/testStubs';
import { TestWrapper } from 'utils/testWrapper';
import { Messages as AiMessages } from './AiAgentsPage.messages';
import { AiAgentsRedirect, aiAgentsRedirectTarget } from './AiAgentsRedirect';
import { AgentPage } from './agents/AgentPage';
import { AgentsPage } from './agents/AgentsPage';
import { Messages as AgentMessages } from './agents/agent.messages';
import { AlertsPage } from './alerts/AlertsPage';
import { AuditPage } from './audit/AuditPage';
import { DataAccessPage } from './data/DataAccessPage';
import { OverviewPage } from './overview/OverviewPage';
import { AiSettingsPage } from './settings/AiSettingsPage';
import { Messages as SettingsMessages } from './settings/settings.messages';
import { Shared } from './shared/shared.messages';
import { CodingAgentsPage } from './usage/CodingAgentsPage';

const api = vi.hoisted(() => ({
  listGovernedAgents: vi.fn(),
  blockAgent: vi.fn(),
  unblockAgent: vi.fn(),
  setAgentBudget: vi.fn(),
  setAgentPromptVersion: vi.fn(),
  listApprovals: vi.fn(),
  decideApproval: vi.fn(),
  listAuditRows: vi.fn(),
  getEvalState: vi.fn(),
  getIncidents: vi.fn(),
  listIdentities: vi.fn(),
  listObservedAgents: vi.fn(),
  getHarnessOptions: vi.fn(),
  addAgent: vi.fn(),
  removeAgent: vi.fn(),
  adoptIdentity: vi.fn(),
  rejectIdentity: vi.fn(),
}));

const cp = vi.hoisted(() => ({
  getOverview: vi.fn(),
  listInventory: vi.fn(),
  claimAgent: vi.fn(),
  listDataActions: vi.fn(),
  listDbRoles: vi.fn(),
  applyDbRoleFix: vi.fn(),
  listAlerts: vi.fn(),
  ackAlert: vi.fn(),
  getSettings: vi.fn(),
  updateSettings: vi.fn(),
  testExport: vi.fn(),
  getDbAccess: vi.fn(),
  setDbAccess: vi.fn(),
  getUsage: vi.fn(),
  setAgentPermissions: vi.fn(),
  auditExportUrl: (format: string, hours: number) =>
    `/v1/ai-agents/audit/export?format=${format}&hours=${hours}`,
}));

const runs = vi.hoisted(() => ({
  listAgentRuns: vi.fn(),
  getRunSpans: vi.fn(),
  isTraceId: () => true,
}));

vi.mock('api/aiGovernance', () => api);
vi.mock('api/aiControlPlane', () => cp);
vi.mock('api/agentRuns', () => runs);

const { enqueueSnackbar } = vi.hoisted(() => ({ enqueueSnackbar: vi.fn() }));

vi.mock('notistack', () => ({ enqueueSnackbar }));

const AGENTS: GovernedAgent[] = [
  {
    name: 'sql-analyst',
    blocked: false,
    maxBudget: 1,
    spend: 0.0123,
    promptVersion: 'v1',
    permissions: ['top_queries', 'explain'],
    pendingApprovals: 1,
    hasLlmKey: true,
    harness: null,
    identity: {
      iss: 'https://agent-platform.example',
      sub: 'shop/agents/sql-analyst',
      lastSeen: 1_765_000_000,
    },
  },
  {
    name: 'rag-assistant',
    blocked: true,
    maxBudget: 0.5,
    spend: null,
    promptVersion: 'v2',
    permissions: [],
    pendingApprovals: 0,
    hasLlmKey: false,
    harness: null,
    identity: null,
  },
];

const IDENTITIES: IdentitiesState = {
  platforms: [
    { issuer: 'https://agent-platform.example', name: 'Demo agent platform' },
  ],
  identities: [
    {
      id: 4,
      iss: 'https://agent-platform.example',
      sub: 'shop/dev-tools/rag-assistant',
      nickname: 'rag-assistant',
      agent: null,
      status: 'discovered',
      firstSeen: 1_765_000_000,
      lastSeen: 1_765_000_100,
      seen: 3,
    },
  ],
};

const APPROVALS: Approval[] = [
  {
    id: 7,
    agent: 'dba-agent',
    tool: 'create_index',
    args: { table: 'orders', column: 'customer_id' },
    status: 'pending',
    createdAt: 1_765_000_000,
    decidedAt: null,
    result: null,
    actingFor: '',
    decidedBy: '',
  },
  {
    id: 6,
    agent: 'dba-agent',
    tool: 'create_index',
    args: { table: 'items', column: 'sku' },
    status: 'executed',
    createdAt: 1_764_990_000,
    decidedAt: 1_764_990_100,
    result: 'index items_sku_idx created',
    actingFor: '',
    decidedBy: '',
  },
];

const EVALS: EvalState = {
  sql: [
    {
      ts: 1_765_000_000,
      agent: 'sql-analyst',
      tool: 'search_orders',
      promptVersion: 'v2',
      queryid: '123456',
      score: 40,
      reasons: ['seq scan on orders (~500000 rows)'],
      meanMs: 812.5,
      calls: 12,
      query: 'SELECT * FROM orders WHERE note LIKE %s',
    },
  ],
  recall: {
    recallAt10: 0.72,
    efSearch: 10,
    indexPresent: true,
    questions: 20,
    ts: 1_765_000_000,
  },
  sqlEvalStatus: 'ok at 10:00:00: 1',
  recallEvalStatus: 'ok at 10:00:00: 0.72',
};

const AUDIT: AuditRow[] = [
  {
    ts: 1_765_000_000,
    actor: 'pmm-ui',
    agent: 'sql-analyst',
    action: 'block',
    tool: '',
    result: 'ok',
    detail: '{"gateway": "ok"}',
  },
];

const INCIDENTS: Incident[] = [
  {
    id: '1796800000-recall-docs',
    started: 1_796_800_000,
    resolved: null,
    status: 'ongoing',
    severity: 'critical',
    title: 'Hand-offs to a human of support-bot',
    symptom: 'hand-offs to a human of support-bot: 10% → 70%',
    rootCause: {
      layer: 'vector store',
      entity: 'docs (pgvector)',
      signal: 'vector search recall@10',
      summary: 'shop: setting hnsw.ef_search set, then recall fell',
      change: 'shop: setting hnsw.ef_search set (default → 1)',
      confidence: 'high',
      fix: 'Undo the setting change on shop: `ALTER SYSTEM RESET hnsw.ef_search;`',
    },
    affectedAgents: ['support-bot'],
    evidence: ['vector search recall@10 of docs (pgvector): 0.95 → 0.08'],
    timeline: [
      {
        ts: 1_796_799_900,
        type: 'change',
        text: 'shop: setting hnsw.ef_search set',
        actor: 'database',
      },
      {
        ts: 1_796_800_000,
        type: 'anomaly',
        text: 'recall@10 went from 0.95 to 0.08',
      },
    ],
  },
];

const NOW = Date.now();

const inventoryAgent = (
  a: Partial<InventoryAgent> & Pick<InventoryAgent, 'name' | 'kind'>
): InventoryAgent => ({
  status: 'active',
  owner: '',
  team: '',
  description: '',
  framework: '',
  models: [],
  tools: [],
  mcpServers: [],
  doors: { gateway: false, database: false },
  runs: 10,
  errors: 0,
  errorRate: 0,
  costUsd: 0,
  costSource: '',
  budgetUsd: null,
  spendUsd: null,
  actingFor: [],
  actingForUsers: 0,
  lastSeen: NOW - 60_000,
  verified: false,
  ...a,
});

const INVENTORY: InventoryAgent[] = [
  inventoryAgent({
    name: 'sql-analyst',
    kind: 'governed',
    owner: 'maria@example.com',
    team: 'Data',
    framework: 'OpenAI Agents SDK',
    models: ['gpt-4.1-mini'],
    tools: ['run_sql'],
    doors: { gateway: true, database: true },
    runs: 1284,
    errors: 31,
    errorRate: 0.024,
    costUsd: 18.42,
    budgetUsd: 25,
    spendUsd: 18.42,
    verified: true,
  }),
  inventoryAgent({
    name: 'rag-assistant',
    kind: 'governed',
    status: 'blocked',
    doors: { gateway: true, database: false },
  }),
  inventoryAgent({
    name: 'claude-code',
    kind: 'observed',
    framework: 'Claude Code',
    doors: { gateway: false, database: true },
  }),
  inventoryAgent({
    name: 'cursor',
    kind: 'observed',
    framework: 'Cursor',
    status: 'idle',
  }),
];

const OVERVIEW: Overview = {
  windowHours: 24,
  agents: { governed: 2, observed: 2, blocked: 1 },
  runs: 1520,
  errors: 61,
  costUsd: 31.5,
  costGatewayUsd: 20,
  costReportedUsd: 11.5,
  firingAlerts: 1,
  pendingApprovals: 1,
  dataActions: { reads: 1200, writes: 4 },
  series: [
    { t: NOW - 2 * 3_600_000, costUsd: 1.2, runs: 40, errors: 2 },
    { t: NOW - 3_600_000, costUsd: 2.4, runs: 60, errors: 1 },
  ],
  topAgents: [
    {
      name: 'sql-analyst',
      kind: 'governed',
      runs: 1284,
      costUsd: 18.42,
      errorRate: 0.024,
    },
  ],
};

const ALERTS: AgentAlert[] = [
  {
    id: '17',
    rule: 'error_rate',
    severity: 'critical',
    agent: 'sql-analyst',
    title: 'Error rate is 18%',
    detail: '74 of 412 runs failed',
    state: 'firing',
    startedAt: NOW - 600_000,
    resolvedAt: null,
    acknowledgedBy: '',
    acknowledgedAt: null,
  },
];

const DATA_ACTIONS: DataActions = {
  actions: [
    {
      time: NOW - 60_000,
      agent: 'sql-analyst',
      actingFor: 'jo@example.com',
      tool: 'run_sql',
      database: 'shop',
      kind: 'write',
      statement: 'UPDATE customers SET email = $1 WHERE id = $2',
      rows: null,
      durationMs: null,
      decision: 'rejected',
      decidedBy: 'admin',
      approvalId: 39,
      traceId: 'e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0',
      queryId: '5872318245511906000',
      source: 'pmm-tools',
    },
  ],
  totals: { reads: 0, writes: 1, ddl: 0, pending: 0, rejected: 1 },
};

const ROLES: DbRole[] = [
  {
    agent: 'sql-analyst',
    role: 'agent_sql_analyst',
    database: 'shop',
    serviceName: 'shop-postgres',
    canLogin: true,
    superuser: false,
    bypassRls: false,
    grants: [{ object: 'public.orders', privileges: ['SELECT', 'DELETE'] }],
    used: [{ object: 'public.orders', commands: ['SELECT'] }],
    findings: [
      {
        severity: 'warning',
        text: 'Can delete orders but has never used it.',
        fixSql: 'REVOKE DELETE ON public.orders FROM agent_sql_analyst;',
      },
    ],
    checkedAt: NOW - 60_000,
    error: '',
  },
];

const SETTINGS: ControlPlaneSettings = {
  gateway: {
    kind: 'litellm',
    url: 'http://litellm:4000',
    publicUrl: '',
    adminKeySet: true,
    source: 'settings',
    agentUrl: 'https://llm.example.com',
    neededModels: ['gpt-4.1-mini', 'qwen-3-32b'],
    changedAt: null,
    reachable: true,
    models: ['gpt-4.1-mini'],
    error: '',
  },
  content: { storeContent: false, maskingRules: [] },
  alerts: {
    budgetPercent: 80,
    errorRatePercent: 20,
    minRuns: 5,
    windowMinutes: 15,
    newAgents: true,
    blockedCalls: true,
  },
  export: {
    webhookUrl: 'https://siem.example/hook',
    format: 'json',
    tokenSet: false,
    events: { audit: true, alerts: true },
  },
};

const RUN: AgentRunSummary = {
  traceId: 'b3c1f0a8e2d94c7f9a1b2c3d4e5f6a7b',
  startMs: NOW - 120_000,
  durationMs: 4200,
  agent: 'sql-analyst',
  kind: 'agent',
  person: '',
  actingFor: 'maria@example.com',
  repo: '',
  team: '',
  tools: [],
  toolCalls: 0,
  skills: [],
  subagents: [],
  modelCalls: 3,
  models: [],
  inputTokens: 0,
  outputTokens: 0,
  cacheReadTokens: 0,
  cost: 0.01,
  errors: 0,
  waitedMs: 0,
  pendingApprovals: 0,
  escalated: false,
  blocked: false,
  hasRoot: true,
  status: 'ok',
};

const Where = () => {
  const location = useLocation();
  return (
    <div data-testid="location">{`${location.pathname}${location.search}`}</div>
  );
};

const renderAt = (path: string, user = TEST_USER_ADMIN) =>
  render(
    wrapWithQueryProvider(
      <TestWrapper
        routerProps={{ initialEntries: [path] }}
        userContext={{ isLoading: false, user }}
      >
        <Routes>
          <Route path="ai-agents/overview" element={<OverviewPage />} />
          <Route path="ai-agents/agents" element={<AgentsPage />} />
          <Route path="ai-agents/agents/:name" element={<AgentPage />} />
          <Route path="ai-agents/data/:tab?" element={<DataAccessPage />} />
          <Route path="ai-agents/alerts" element={<AlertsPage />} />
          <Route path="ai-agents/usage" element={<CodingAgentsPage />} />
          <Route path="ai-agents/audit" element={<AuditPage />} />
          <Route path="ai-agents/settings/:tab?" element={<AiSettingsPage />} />
          <Route path="ai-agents/:tab?" element={<AiAgentsRedirect />} />
        </Routes>
        <Where />
      </TestWrapper>
    )
  );

beforeEach(() => {
  vi.clearAllMocks();
  api.listGovernedAgents.mockResolvedValue(AGENTS);
  api.blockAgent.mockResolvedValue({ gateway: 'ok' });
  api.unblockAgent.mockResolvedValue({ gateway: 'ok' });
  api.setAgentBudget.mockResolvedValue({ gateway: 'ok' });
  api.removeAgent.mockResolvedValue({ gateway: 'ok', telemetryToken: 'ok' });
  api.listApprovals.mockResolvedValue(APPROVALS);
  api.decideApproval.mockResolvedValue({ ...APPROVALS[0], status: 'approved' });
  api.listAuditRows.mockResolvedValue(AUDIT);
  api.getEvalState.mockResolvedValue(EVALS);
  api.getIncidents.mockResolvedValue({ incidents: INCIDENTS, notes: [] });
  api.listIdentities.mockResolvedValue(IDENTITIES);
  api.adoptIdentity.mockResolvedValue({
    ...IDENTITIES.identities[0],
    status: 'adopted',
    agent: 'rag-assistant',
  });
  api.getHarnessOptions.mockResolvedValue({
    harnesses: [{ id: 'openai-sdk', name: 'OpenAI-compatible SDK' }],
    models: [],
  });
  cp.getOverview.mockResolvedValue(OVERVIEW);
  cp.listInventory.mockResolvedValue(INVENTORY);
  cp.claimAgent.mockResolvedValue(undefined);
  cp.listDataActions.mockResolvedValue(DATA_ACTIONS);
  cp.listDbRoles.mockResolvedValue(ROLES);
  cp.applyDbRoleFix.mockImplementation(
    async (_: string, statements: string[]) => statements
  );
  cp.listAlerts.mockResolvedValue(ALERTS);
  cp.ackAlert.mockResolvedValue(undefined);
  cp.getSettings.mockResolvedValue(SETTINGS);
  cp.updateSettings.mockResolvedValue(SETTINGS);
  cp.testExport.mockResolvedValue({ ok: true, status: 200, error: '' });
  cp.getDbAccess.mockResolvedValue({
    admin: { '*': 'pmm_admin' },
    agentRoles: ['agent_sql_analyst'],
  });
  cp.setDbAccess.mockResolvedValue(undefined);
  cp.getUsage.mockResolvedValue({
    people: [
      {
        user: 'dev@example.com',
        team: 'Platform',
        sessions: 4,
        costUsd: 12.5,
        tokens: 1_000_000,
        linesAdded: 120,
        commits: 3,
        activeMinutes: 90,
      },
    ],
    teams: [{ team: 'Platform', people: 1, costUsd: 12.5 }],
    repos: [{ repo: 'percona/pmm', people: 1, costUsd: 12.5 }],
    series: [{ t: NOW - 86_400_000, costUsd: 12.5, sessions: 4 }],
    models: [{ model: 'claude-sonnet-4-5', costUsd: 12.5 }],
    tools: [{ name: 'Bash', calls: 40 }],
    skills: [],
    mcp: [{ name: 'github', calls: 7 }],
  });
  cp.setAgentPermissions.mockResolvedValue(undefined);
  runs.listAgentRuns.mockResolvedValue([RUN]);
});

describe('old AI agents URLs', () => {
  it.each([
    [undefined, PMM_AI_OVERVIEW_PATH],
    ['agents', PMM_AI_OVERVIEW_PATH],
    ['approvals', `${PMM_AI_DATA_PATH}/approvals`],
    ['evals', `${PMM_AI_DATA_PATH}/quality`],
    ['rca', `${PMM_AI_DATA_PATH}/rca`],
    ['audit', PMM_AI_AUDIT_PATH],
    ['gateway', `${PMM_AI_SETTINGS_PATH}/gateway`],
  ])('sends tab %s to %s', (tab, target) => {
    expect(aiAgentsRedirectTarget(tab)).toBe(target);
  });

  it('redirects the old approvals tab to Data access', async () => {
    renderAt('/ai-agents/approvals');
    expect(await screen.findByTestId('ai-data-access')).toBeInTheDocument();
  });
});

describe('Overview', () => {
  it('shows the KPIs, the busiest agents, firing alerts and pending approvals', async () => {
    renderAt('/ai-agents/overview');

    await waitFor(() =>
      expect(screen.getByTestId('ai-kpi-agents')).toHaveTextContent('4')
    );
    expect(screen.getByTestId('ai-kpi-agents')).toHaveTextContent(
      '2 governed · 2 observed'
    );
    expect(screen.getByTestId('ai-kpi-cost')).toHaveTextContent('$31.50');
    expect(screen.getByTestId('ai-kpi-cost')).toHaveTextContent(
      'via your gateway $20.00 · reported by agents $11.50'
    );
    expect(
      within(screen.getByTestId('ai-overview-top-agents')).getByText(
        'sql-analyst'
      )
    ).toBeInTheDocument();
    expect(
      await within(screen.getByTestId('ai-overview-alerts')).findByText(
        'Error rate is 18%'
      )
    ).toBeInTheDocument();
    expect(
      await within(screen.getByTestId('ai-overview-approvals')).findByText(
        'CREATE INDEX ON orders (customer_id)'
      )
    ).toBeInTheDocument();
    expect(cp.getOverview).toHaveBeenCalledWith(24);
  });

  it('switches the time range', async () => {
    renderAt('/ai-agents/overview');
    fireEvent.click(await screen.findByTestId('ai-range-7d'));
    await waitFor(() => expect(cp.getOverview).toHaveBeenCalledWith(168));
  });

  it('offers to add an agent when there is nothing yet, to admins only', async () => {
    cp.getOverview.mockResolvedValue({
      ...OVERVIEW,
      agents: { governed: 0, observed: 0, blocked: 0 },
      runs: 0,
    });
    const { unmount } = renderAt('/ai-agents/overview');
    expect(await screen.findByTestId('ai-overview-empty')).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Add agent' })
    ).toBeInTheDocument();
    unmount();

    renderAt('/ai-agents/overview', TEST_USER_VIEWER);
    expect(await screen.findByTestId('ai-overview-empty')).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Add agent' })
    ).not.toBeInTheDocument();
  });

  it('says so when the API is unreachable', async () => {
    cp.getOverview.mockRejectedValue({
      isAxiosError: true,
      response: { status: 502, data: '' },
    });
    renderAt('/ai-agents/overview');
    expect(await screen.findAllByTestId('ai-agents-error')).not.toHaveLength(0);
  });
});

describe('Agents', () => {
  it('lists governed and observed agents with their kind and doors', async () => {
    renderAt('/ai-agents/agents');

    expect(
      await screen.findByTestId('ai-agent-kind-sql-analyst')
    ).toHaveTextContent(Shared.kind.governed);
    expect(screen.getByTestId('ai-agent-kind-cursor')).toHaveTextContent(
      Shared.kind.observed
    );
    expect(screen.getByTestId('ai-door-gateway-sql-analyst')).toHaveTextContent(
      'Gateway: yes'
    );
    expect(
      screen.getByTestId('ai-door-database-sql-analyst')
    ).toHaveTextContent('Database via PMM: yes');
    expect(screen.getByTestId('ai-door-gateway-cursor')).toHaveTextContent(
      'Gateway: no'
    );
    expect(
      screen.getByTestId('ai-agent-status-rag-assistant')
    ).toHaveTextContent('Blocked');
    expect(screen.getByTestId('ai-agents-counts')).toHaveTextContent(
      '4 agents · 2 governed · 2 observed'
    );
  });

  it('filters by kind and by search', async () => {
    renderAt('/ai-agents/agents');

    fireEvent.click(await screen.findByTestId('ai-agents-kind-observed'));
    await waitFor(() =>
      expect(
        screen.queryByTestId('ai-agent-kind-sql-analyst')
      ).not.toBeInTheDocument()
    );
    expect(screen.getByTestId('ai-agent-kind-cursor')).toBeInTheDocument();

    fireEvent.change(screen.getByTestId('ai-agents-search'), {
      target: { value: 'claude' },
    });
    await waitFor(() =>
      expect(
        screen.queryByTestId('ai-agent-kind-cursor')
      ).not.toBeInTheDocument()
    );
    expect(screen.getByTestId('ai-agent-kind-claude-code')).toBeInTheDocument();
  });

  it('keeps every key typed one at a time into the search', async () => {
    renderAt('/ai-agents/agents');

    const search = (await screen.findByTestId(
      'ai-agents-search'
    )) as HTMLInputElement;
    for (const key of 'cursor') {
      fireEvent.change(search, { target: { value: search.value + key } });
    }

    expect(search).toHaveValue('cursor');
    await waitFor(() =>
      expect(
        screen.queryByTestId('ai-agent-kind-sql-analyst')
      ).not.toBeInTheDocument()
    );
    expect(screen.getByTestId('ai-agent-kind-cursor')).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getAllByTestId('location')[0]).toHaveTextContent(
        '/ai-agents/agents?q=cursor'
      )
    );
    expect(search).toHaveValue('cursor');
  });

  it('claims an observed agent, and offers no claim for a governed one', async () => {
    renderAt('/ai-agents/agents');

    fireEvent.click(await screen.findByTestId('ai-agent-claim-cursor'));
    expect(
      screen.queryByTestId('ai-agent-claim-sql-analyst')
    ).not.toBeInTheDocument();
    fireEvent.change(screen.getByTestId('ai-claim-owner'), {
      target: { value: 'dev@example.com' },
    });
    fireEvent.change(screen.getByTestId('ai-claim-team'), {
      target: { value: 'Platform' },
    });
    fireEvent.click(screen.getByTestId('ai-claim-submit'));

    await waitFor(() =>
      expect(cp.claimAgent).toHaveBeenCalledWith('cursor', {
        owner: 'dev@example.com',
        team: 'Platform',
        description: '',
      })
    );
  });

  it('gives a viewer no add or claim action', async () => {
    renderAt('/ai-agents/agents', TEST_USER_VIEWER);

    expect(
      await screen.findByTestId('ai-agent-kind-cursor')
    ).toBeInTheDocument();
    expect(screen.queryByTestId('ai-add-agent')).not.toBeInTheDocument();
    expect(
      screen.queryByTestId('ai-agent-claim-cursor')
    ).not.toBeInTheDocument();
  });

  it('shows an empty state when PMM sees no agent', async () => {
    cp.listInventory.mockResolvedValue([]);
    renderAt('/ai-agents/agents');
    expect(await screen.findByTestId('ai-agents-empty')).toBeInTheDocument();
  });
});

describe('Agent detail', () => {
  it('shows the header with kind, doors and identity, and its recent runs', async () => {
    renderAt('/ai-agents/agents/sql-analyst');

    expect(await screen.findByTestId('ai-agent-name')).toHaveTextContent(
      'sql-analyst'
    );
    expect(screen.getByTestId('ai-agent-kind')).toHaveTextContent(
      Shared.kind.governed
    );
    expect(screen.getByTestId('ai-agent-verified')).toBeInTheDocument();
    expect(screen.getByTestId('ai-agent-meta')).toHaveTextContent(
      'Owner: maria@example.com'
    );
    expect(
      await within(screen.getByTestId('ai-agent-runs')).findByText(
        'maria@example.com'
      )
    ).toBeInTheDocument();
  });

  it('updates the header status at once when the agent is blocked', async () => {
    cp.listInventory
      .mockResolvedValueOnce(INVENTORY)
      .mockResolvedValue(
        INVENTORY.map((a) =>
          a.name === 'sql-analyst' ? { ...a, status: 'blocked' } : a
        )
      );
    renderAt('/ai-agents/agents/sql-analyst?tab=controls');

    expect(
      await screen.findByTestId('ai-agent-header-status')
    ).toHaveTextContent('Active');
    fireEvent.click(await screen.findByTestId('ai-controls-block'));

    await waitFor(() =>
      expect(screen.getByTestId('ai-agent-header-status')).toHaveTextContent(
        'Blocked'
      )
    );
  });

  it('blocks a governed agent and sets its budget from Controls', async () => {
    renderAt('/ai-agents/agents/sql-analyst?tab=controls');

    fireEvent.click(await screen.findByTestId('ai-controls-block'));
    await waitFor(() =>
      expect(api.blockAgent).toHaveBeenCalledWith('sql-analyst')
    );
    expect(enqueueSnackbar).toHaveBeenCalledWith(
      AiMessages.agents.blockedDone('sql-analyst'),
      { variant: 'success' }
    );

    fireEvent.click(screen.getByTestId('ai-controls-budget'));
    fireEvent.change(
      await screen.findByTestId('ai-agent-budget-input-sql-analyst'),
      { target: { value: '30' } }
    );
    fireEvent.click(screen.getByTestId('ai-agent-budget-submit-sql-analyst'));
    await waitFor(() =>
      expect(api.setAgentBudget).toHaveBeenCalledWith('sql-analyst', 30)
    );
  });

  it('grants database tools to a governed agent', async () => {
    renderAt('/ai-agents/agents/sql-analyst?tab=controls');

    fireEvent.click(await screen.findByTestId('ai-tool-run_sql'));
    fireEvent.click(screen.getByTestId('ai-tools-save'));
    await waitFor(() =>
      expect(cp.setAgentPermissions).toHaveBeenCalledWith('sql-analyst', [
        'top_queries',
        'explain',
        'run_sql',
      ])
    );
  });

  it('removes a governed agent once confirmed', async () => {
    renderAt('/ai-agents/agents/sql-analyst?tab=controls');

    fireEvent.click(await screen.findByTestId('ai-controls-remove'));
    fireEvent.click(await screen.findByTestId('ai-agent-remove-confirm'));
    await waitFor(() =>
      expect(api.removeAgent).toHaveBeenCalledWith('sql-analyst')
    );
  });

  it('never offers a control for an observed agent and says why', async () => {
    renderAt('/ai-agents/agents/cursor?tab=controls');

    expect(await screen.findByTestId('ai-observed-only')).toHaveTextContent(
      Shared.observedOnly
    );
    expect(
      screen.queryByRole('button', { name: AgentMessages.controls.block })
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: AgentMessages.controls.setBudget })
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: AgentMessages.controls.remove })
    ).not.toBeInTheDocument();
  });

  it('shows the database door as controlled for an observed agent that uses it', async () => {
    renderAt('/ai-agents/agents/claude-code?tab=controls');

    expect(await screen.findByTestId('ai-observed-only')).toHaveTextContent(
      AgentMessages.controls.observedDoor
    );
    expect(screen.getByTestId('ai-controls-database')).toBeInTheDocument();
    expect(screen.queryByTestId('ai-controls-gateway')).not.toBeInTheDocument();
    expect(screen.queryByTestId('ai-controls-block')).not.toBeInTheDocument();
  });

  it('shows a viewer the controls without buttons', async () => {
    renderAt('/ai-agents/agents/sql-analyst?tab=controls', TEST_USER_VIEWER);

    await waitFor(() =>
      expect(screen.getByTestId('ai-controls-spend')).toHaveTextContent(
        '$0.01 of $1.00'
      )
    );
    expect(screen.getByTestId('ai-admin-only')).toBeInTheDocument();
    expect(screen.queryByTestId('ai-controls-block')).not.toBeInTheDocument();
    expect(screen.queryByTestId('ai-controls-remove')).not.toBeInTheDocument();
  });

  it('says when it does not know the agent', async () => {
    renderAt('/ai-agents/agents/nobody');
    expect(await screen.findByTestId('ai-agent-not-found')).toBeInTheDocument();
  });
});

describe('Data access', () => {
  it('lists data actions with the decision, who they were for and links to the run and QAN', async () => {
    renderAt('/ai-agents/data');

    expect(await screen.findByText('for jo@example.com')).toBeInTheDocument();
    expect(screen.getByTestId('ai-action-decision-rejected')).toHaveTextContent(
      'Rejected'
    );
    expect(screen.getByRole('link', { name: 'Open the run' })).toHaveAttribute(
      'href',
      expect.stringContaining('/ai-agents/runs/e5f6a7b8')
    );
    expect(
      screen.getByRole('link', { name: 'Open this query in Query Analytics' })
    ).toHaveAttribute(
      'href',
      expect.stringContaining('filter_by=5872318245511906000')
    );
    expect(screen.getByTestId('ai-actions-writes')).toHaveTextContent('1');
  });

  it('approves a pending request and shows who it was for', async () => {
    api.listApprovals.mockResolvedValue([
      { ...APPROVALS[0], actingFor: 'tom@example.com' },
      APPROVALS[1],
    ]);
    renderAt('/ai-agents/data/approvals');

    expect(await screen.findByText('for tom@example.com')).toBeInTheDocument();
    expect(
      screen.queryByTestId('ai-approval-approve-6')
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId('ai-approval-approve-7'));
    await waitFor(() =>
      expect(api.decideApproval).toHaveBeenCalledWith(7, 'approve')
    );
  });

  it('explains a held write in plain words, waiting requests first', async () => {
    api.listApprovals.mockResolvedValue([
      {
        ...APPROVALS[1],
        id: 9,
        tool: 'run_sql',
        args: {
          database: 'shop',
          reason: 'UPDATE would touch about 19427 rows (more than 1000)',
          service_id: 'd741da23',
          sql: "/* agent='refund-assistant' */ UPDATE orders SET status = 'refunded'",
        },
        status: 'rejected',
        decidedBy: 'admin',
      },
      APPROVALS[0],
    ]);
    renderAt('/ai-agents/data/approvals');

    expect(await screen.findByTestId('ai-approval-reason-9')).toHaveTextContent(
      'Would update about 19,427 rows. Writes over 1,000 rows need approval.'
    );
    expect(
      screen.getByText("UPDATE orders SET status = 'refunded'")
    ).toBeInTheDocument();
    expect(screen.getByText('~19,427')).toBeInTheDocument();
    expect(screen.getByTestId('ai-approval-status-9')).toHaveTextContent(
      'Rejected'
    );
    expect(screen.getByText(/^by admin, /)).toBeInTheDocument();
    const rows = screen.getAllByTestId(/^ai-approval-status-/);
    expect(rows[0]).toHaveAttribute('data-testid', 'ai-approval-status-7');
  });

  it('gives a viewer no decision on approvals', async () => {
    renderAt('/ai-agents/data/approvals', TEST_USER_VIEWER);

    expect(
      await screen.findByText('CREATE INDEX ON orders (customer_id)')
    ).toBeInTheDocument();
    expect(
      screen.queryByTestId('ai-approval-approve-7')
    ).not.toBeInTheDocument();
  });

  it('reviews and applies the fix of a database role', async () => {
    renderAt('/ai-agents/data/roles');

    expect(
      await screen.findByText('Can delete orders but has never used it.')
    ).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('ai-role-review-sql-analyst'));
    expect(
      await screen.findByText(
        'REVOKE DELETE ON public.orders FROM agent_sql_analyst;'
      )
    ).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('ai-role-fix-apply'));
    await waitFor(() =>
      expect(cp.applyDbRoleFix).toHaveBeenCalledWith('sql-analyst', [
        'REVOKE DELETE ON public.orders FROM agent_sql_analyst;',
      ])
    );
  });

  it('says when PMM could not inspect a role', async () => {
    cp.listDbRoles.mockResolvedValue([
      { ...ROLES[0], error: 'password authentication failed' },
    ]);
    renderAt('/ai-agents/data/roles');

    expect(
      await screen.findByTestId('ai-role-error-sql-analyst')
    ).toHaveTextContent('password authentication failed');
  });

  it('shows a viewer the fix without an apply button', async () => {
    renderAt('/ai-agents/data/roles', TEST_USER_VIEWER);

    fireEvent.click(await screen.findByTestId('ai-role-review-sql-analyst'));
    expect(await screen.findByTestId('ai-role-fix-dialog')).toBeInTheDocument();
    expect(screen.queryByTestId('ai-role-fix-apply')).not.toBeInTheDocument();
  });

  it('shows the SQL quality scores and vector recall', async () => {
    renderAt('/ai-agents/data/quality');

    expect(
      await screen.findByTestId('ai-eval-score-sql-analyst-123456')
    ).toHaveTextContent('40');
    expect(screen.getByTestId('ai-eval-recall')).toHaveTextContent(
      'recall@10 = 0.72'
    );
  });

  it('lists incidents with their likely root cause', async () => {
    renderAt('/ai-agents/data/rca');

    expect(
      await screen.findByText('Hand-offs to a human of support-bot')
    ).toBeInTheDocument();
    expect(
      screen.getByText('vector store / docs (pgvector)')
    ).toBeInTheDocument();
  });
});

describe('Alerts', () => {
  it('acknowledges a firing alert', async () => {
    renderAt('/ai-agents/alerts');

    fireEvent.click(await screen.findByTestId('ai-alert-ack-17'));
    await waitFor(() => expect(cp.ackAlert).toHaveBeenCalledWith('17'));
    expect(cp.listAlerts).toHaveBeenCalledWith('firing');
  });

  it('lists resolved alerts too, and gives a viewer no acknowledge button', async () => {
    renderAt('/ai-agents/alerts?state=all', TEST_USER_VIEWER);

    expect(await screen.findByText('Error rate is 18%')).toBeInTheDocument();
    expect(cp.listAlerts).toHaveBeenCalledWith('all');
    expect(screen.queryByTestId('ai-alert-ack-17')).not.toBeInTheDocument();
  });
});

describe('Coding agents', () => {
  it('shows usage per person, team and repository', async () => {
    renderAt('/ai-agents/usage');

    expect(await screen.findByText('dev@example.com')).toBeInTheDocument();
    expect(
      within(screen.getByTestId('ai-usage-teams')).getByText('Platform')
    ).toBeInTheDocument();
    expect(
      within(screen.getByTestId('ai-usage-repos')).getByText('percona/pmm')
    ).toBeInTheDocument();
    expect(
      within(screen.getByTestId('ai-usage-mcp')).getByText('github')
    ).toBeInTheDocument();
    expect(cp.getUsage).toHaveBeenCalledWith(30);
  });
});

describe('Audit', () => {
  it('shows the audit log and exports it as CSV and JSON', async () => {
    api.listAuditRows.mockResolvedValue([
      { ...AUDIT[0], ts: Math.floor(NOW / 1000) - 60 },
    ]);
    renderAt('/ai-agents/audit');

    expect(await screen.findByText('by pmm-ui')).toBeInTheDocument();
    expect(screen.getByText('Agent blocked')).toBeInTheDocument();
    expect(screen.getByText('gateway: ok')).toBeInTheDocument();
    expect(screen.getByTestId('ai-audit-export-csv')).toHaveAttribute(
      'href',
      '/v1/ai-agents/audit/export?format=csv&hours=168'
    );
    expect(screen.getByTestId('ai-audit-export-json')).toHaveAttribute(
      'href',
      '/v1/ai-agents/audit/export?format=json&hours=168'
    );
  });
});

describe('Settings', () => {
  it('saves the gateway URL and admin key, and offers no built-in gateway', async () => {
    renderAt('/ai-agents/settings/gateway');

    const url = await screen.findByTestId('ai-gateway-url');
    expect(screen.queryByText(/built-in/i)).not.toBeInTheDocument();
    fireEvent.change(url, { target: { value: 'http://gw:4000' } });
    fireEvent.change(screen.getByTestId('ai-gateway-key'), {
      target: { value: 'sk-admin' },
    });
    fireEvent.click(screen.getByTestId('ai-gateway-save'));
    await waitFor(() =>
      expect(cp.updateSettings).toHaveBeenCalledWith({
        gateway: { url: 'http://gw:4000', adminKey: 'sk-admin', publicUrl: '' },
      })
    );
  });

  it('warns about models agents use that the gateway lacks, and shows a refused save next to the fields', async () => {
    cp.updateSettings.mockRejectedValue({
      isAxiosError: true,
      response: {
        status: 502,
        data: { detail: 'gateway unreachable: dial tcp' },
      },
    });
    renderAt('/ai-agents/settings/gateway');

    expect(await screen.findByTestId('ai-gateway-missing')).toHaveTextContent(
      'qwen-3-32b'
    );
    fireEvent.change(screen.getByTestId('ai-gateway-url'), {
      target: { value: 'http://nowhere:4000' },
    });
    fireEvent.click(screen.getByTestId('ai-gateway-save'));
    expect(
      await screen.findByTestId('ai-gateway-save-error')
    ).toHaveTextContent('gateway unreachable: dial tcp');
  });

  it('tests the saved gateway connection', async () => {
    renderAt('/ai-agents/settings/gateway');

    fireEvent.click(await screen.findByTestId('ai-gateway-test'));
    expect(
      await screen.findByTestId('ai-gateway-test-result')
    ).toHaveTextContent(SettingsMessages.gateway.testOk(1));
  });

  it('keeps content off by default and enables masking rules only when storing content', async () => {
    renderAt('/ai-agents/settings/content');

    expect(await screen.findByTestId('ai-content-help')).toHaveTextContent(
      SettingsMessages.content.offHelp
    );
    expect(screen.queryByTestId('ai-masking-add')).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId('ai-content-store'));
    expect(await screen.findByTestId('ai-masking-add')).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('ai-content-save'));
    await waitFor(() =>
      expect(cp.updateSettings).toHaveBeenCalledWith({
        content: expect.objectContaining({
          storeContent: true,
          maskingRules: expect.arrayContaining([
            expect.objectContaining({ name: 'email' }),
          ]),
        }),
      })
    );
  });

  it('sends a test event to the saved webhook', async () => {
    renderAt('/ai-agents/settings/alerts');

    fireEvent.click(await screen.findByTestId('ai-export-test'));
    expect(
      await screen.findByTestId('ai-export-test-result')
    ).toHaveTextContent(SettingsMessages.export.testOk(200));
  });

  it('adopts an identity an agent platform vouched for', async () => {
    renderAt('/ai-agents/settings/identity');

    const adopt = await screen.findByTestId('ai-identity-adopt-4');
    expect(screen.getByTestId('ai-identity-agent-4')).toHaveValue(
      'rag-assistant'
    );
    fireEvent.click(adopt);
    await waitFor(() =>
      expect(api.adoptIdentity).toHaveBeenCalledWith(4, 'rag-assistant')
    );
  });

  it('saves the admin user for database access', async () => {
    renderAt('/ai-agents/settings/database');

    expect(await screen.findByTestId('ai-db-admin')).toHaveTextContent(
      'pmm_admin'
    );
    fireEvent.change(screen.getByTestId('ai-db-admin-user'), {
      target: { value: 'pmm_agent_admin' },
    });
    fireEvent.change(screen.getByTestId('ai-db-admin-password'), {
      target: { value: 'secret' },
    });
    fireEvent.click(screen.getByTestId('ai-db-admin-save'));
    await waitFor(() =>
      expect(cp.setDbAccess).toHaveBeenCalledWith({
        admin: { '*': { username: 'pmm_agent_admin', password: 'secret' } },
      })
    );
  });

  it('shows a viewer the settings read-only', async () => {
    renderAt('/ai-agents/settings/gateway', TEST_USER_VIEWER);

    expect(await screen.findByTestId('ai-gateway-url')).toBeDisabled();
    expect(screen.queryByTestId('ai-gateway-save')).not.toBeInTheDocument();
    expect(screen.getByTestId('ai-admin-only')).toBeInTheDocument();
  });
});

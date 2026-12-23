import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import {
  PMM_AI_ALERT_RULES_URL,
  PMM_AI_APPROVALS_PATH,
  PMM_AI_AUDIT_PATH,
  PMM_AI_ROLES_PATH,
  PMM_AI_SETTINGS_PATH,
} from 'lib/constants';
import { Navigate, Route, Routes, useLocation } from 'react-router-dom';
import type { AgentRunSummary } from 'types/agentRuns.types';
import type {
  ControlPlaneSettings,
  DataActions,
  DbRole,
  InventoryAgent,
} from 'types/aiControlPlane.types';
import type {
  Approval,
  AuditRow,
  GatewayKey,
  GovernedAgent,
  IdentitiesState,
  Incident,
} from 'types/aiGovernance.types';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TEST_USER_ADMIN, TEST_USER_VIEWER } from 'utils/testStubs';
import { TestWrapper } from 'utils/testWrapper';
import { Messages as AiMessages } from './AiAgentsPage.messages';
import {
  AiAgentsListRedirect,
  AiAgentsRedirect,
  aiAgentsRedirectTarget,
  AiDataRedirect,
  aiDataRedirectTarget,
  AiSettingsRedirect,
  aiSettingsRedirectTarget,
} from './AiAgentsRedirect';
import { AgentPage } from './agents/AgentPage';
import { AgentsList } from './agents/AgentsList';
import { Messages as AgentMessages } from './agents/agent.messages';
import { AuditPage } from './audit/AuditPage';
import { ApprovalsPage } from './governance/ApprovalsPage';
import { RolesPage } from './governance/RolesPage';
import {
  AiAgentsSettingsTab,
  AiContentSettingsSection,
} from './settings/AiAgentsSettingsTab';
import { Messages as SettingsMessages } from './settings/settings.messages';
import { Shared } from './shared/shared.messages';

const api = vi.hoisted(() => ({
  listGovernedAgents: vi.fn(),
  blockAgent: vi.fn(),
  unblockAgent: vi.fn(),
  setAgentBudget: vi.fn(),
  setAgentPromptVersion: vi.fn(),
  listApprovals: vi.fn(),
  decideApproval: vi.fn(),
  listAuditRows: vi.fn(),
  getIncidents: vi.fn(),
  listIdentities: vi.fn(),
  getHarnessOptions: vi.fn(),
  addAgent: vi.fn(),
  removeAgent: vi.fn(),
  adoptIdentity: vi.fn(),
  rejectIdentity: vi.fn(),
  listAgentMembers: vi.fn(),
  setMemberBlocked: vi.fn(),
  listAgentKeys: vi.fn(),
}));

const cp = vi.hoisted(() => ({
  listInventory: vi.fn(),
  claimAgent: vi.fn(),
  listDataActions: vi.fn(),
  listDbRoles: vi.fn(),
  applyDbRoleFix: vi.fn(),
  getSettings: vi.fn(),
  updateSettings: vi.fn(),
  testExport: vi.fn(),
  getDbAccess: vi.fn(),
  setDbAccess: vi.fn(),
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

const KEYS: GatewayKey[] = [
  {
    id: 'h-agent',
    name: 'sk-...AAAA',
    alias: 'sql-analyst',
    person: '',
    team: '',
    issuedBy: 'pmm',
    blocked: false,
    blockedBy: '',
    spendUsd: 1.2,
    lastUsed: Date.now() - 60_000,
  },
  {
    id: 'h-old',
    name: 'sk-...BBBB',
    alias: 'sql-analyst:old@example.com',
    person: 'old@example.com',
    team: '',
    issuedBy: 'pmm',
    blocked: true,
    blockedBy: 'pmm',
    spendUsd: 0,
    lastUsed: null,
  },
  {
    id: 'h-laptop',
    name: 'sk-...CCCC',
    alias: 'laptop-script',
    person: 'ops@example.com',
    team: 'sql-analyst',
    issuedBy: 'gateway',
    blocked: false,
    blockedBy: '',
    spendUsd: 0.4,
    lastUsed: Date.now() - 3_600_000,
  },
];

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
  allowedModels: [],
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
  registered: false,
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
    neededModels: ['gpt-4.1-mini', 'qwen-3-32b', 'anthropic/*', 'mistral/*'],
    changedAt: null,
    reachable: true,
    models: ['gpt-4.1-mini'],
    providers: ['anthropic/*'],
    error: '',
  },
  content: { storeContent: false, maskingRules: [] },
  export: {
    webhookUrl: 'https://siem.example/hook',
    format: 'json',
    tokenSet: false,
    events: { audit: true },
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
    <div data-testid="location">{`${location.pathname}${location.search}${location.hash}`}</div>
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
          <Route path="inventory/ai-agents" element={<AgentsList />} />
          <Route path="ai-agents/agents" element={<AiAgentsListRedirect />} />
          <Route path="ai-agents/agents/:name" element={<AgentPage />} />
          <Route path="ai-agents/data/:tab?" element={<AiDataRedirect />} />
          <Route path="ai-agents/approvals" element={<ApprovalsPage />} />
          <Route path="ai-agents/roles" element={<RolesPage />} />
          <Route
            path="ai-agents/alerts"
            element={<Navigate to={PMM_AI_ALERT_RULES_URL} replace />}
          />
          <Route path="ai-agents/audit" element={<AuditPage />} />
          <Route
            path="ai-agents/settings/:tab?"
            element={<AiSettingsRedirect />}
          />
          <Route
            path="configuration/ai-agents/:tab?"
            element={<AiSettingsRedirect />}
          />
          <Route path="settings/ai-agents" element={<AiAgentsSettingsTab />} />
          <Route path="settings/otel" element={<AiContentSettingsSection />} />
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
  api.listAgentKeys.mockResolvedValue(KEYS);
  api.listAgentMembers.mockResolvedValue({
    agentBlocked: false,
    days: 30,
    note: '',
    people: [
      {
        email: 'maria@example.com',
        blocked: false,
        hasKey: true,
        lastSeen: Date.now() - 60_000,
        sessions: 3,
        costUsd: 1.5,
        changedBy: '',
        changedAt: null,
      },
      {
        email: 'joe@example.com',
        blocked: true,
        hasKey: false,
        lastSeen: null,
        sessions: 0,
        costUsd: null,
        changedBy: 'admin',
        changedAt: Date.now(),
      },
    ],
  });
  api.setMemberBlocked.mockResolvedValue({ gateway: 'ok' });
  cp.listInventory.mockResolvedValue(INVENTORY);
  cp.claimAgent.mockResolvedValue(undefined);
  cp.listDataActions.mockResolvedValue(DATA_ACTIONS);
  cp.listDbRoles.mockResolvedValue(ROLES);
  cp.applyDbRoleFix.mockImplementation(
    async (_: string, statements: string[]) => statements
  );
  cp.getSettings.mockResolvedValue(SETTINGS);
  cp.updateSettings.mockResolvedValue(SETTINGS);
  cp.testExport.mockResolvedValue({ ok: true, status: 200, error: '' });
  cp.getDbAccess.mockResolvedValue({
    admin: { '*': 'pmm_admin' },
    agentRoles: ['agent_sql_analyst'],
  });
  cp.setDbAccess.mockResolvedValue(undefined);
  cp.setAgentPermissions.mockResolvedValue(undefined);
  runs.listAgentRuns.mockResolvedValue([RUN]);
});

describe('old AI agents URLs', () => {
  it.each([
    [undefined, '/graph/d/ai-agents-overview'],
    ['overview', '/graph/d/ai-agents-overview'],
    ['usage', '/graph/d/claude-code-usage'],
    ['evals', '/graph/d/ai-agent-sql'],
    ['rca', '/inventory/ai-agents'],
    ['audit', PMM_AI_AUDIT_PATH],
    ['gateway', `${PMM_AI_SETTINGS_PATH}#gateway`],
  ])('sends tab %s to %s', (tab, target) => {
    expect(aiAgentsRedirectTarget(tab)).toBe(target);
  });

  it.each([
    [undefined, `${PMM_AI_AUDIT_PATH}?type=data`],
    ['actions', `${PMM_AI_AUDIT_PATH}?type=data`],
    ['approvals', PMM_AI_APPROVALS_PATH],
    ['roles', PMM_AI_ROLES_PATH],
    ['quality', '/graph/d/ai-agent-sql'],
    ['rca', '/inventory/ai-agents'],
  ])('sends the Data access tab %s to %s', (tab, target) => {
    expect(aiDataRedirectTarget(tab)).toBe(target);
  });

  it.each([
    [undefined, '/settings/ai-agents'],
    ['gateway', '/settings/ai-agents#gateway'],
    ['content', '/settings/otel#content'],
    ['alerts', '/settings/ai-agents#export'],
    ['identity', '/settings/ai-agents#identity'],
    ['database', '/settings/ai-agents#database'],
  ])('sends the AI settings tab %s to %s', (tab, target) => {
    expect(aiSettingsRedirectTarget(tab)).toBe(target);
  });

  it.each([
    ['/ai-agents', '/graph/d/ai-agents-overview'],
    ['/ai-agents/overview?range=7d', '/graph/d/ai-agents-overview'],
    ['/ai-agents/usage?days=30', '/graph/d/claude-code-usage'],
    ['/ai-agents/agents?kind=observed', '/inventory/ai-agents?kind=observed'],
    ['/ai-agents/data/approvals', PMM_AI_APPROVALS_PATH],
    ['/ai-agents/data?agent=x', `${PMM_AI_AUDIT_PATH}?type=data`],
    ['/ai-agents/settings/alerts', '/settings/ai-agents#export'],
    [
      '/ai-agents/alerts?state=resolved',
      '/graph/alerting/list?search=label%3Acategory%3Dai-agents',
    ],
    ['/configuration/ai-agents/content', '/settings/otel#content'],
  ])('sends %s to %s', async (from, to) => {
    renderAt(from);
    await waitFor(() =>
      expect(screen.getByTestId('location').textContent).toBe(to)
    );
  });
});

describe('Agents', () => {
  it('lists governed and observed agents with their kind and doors', async () => {
    renderAt('/inventory/ai-agents');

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
    renderAt('/inventory/ai-agents');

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
    renderAt('/inventory/ai-agents');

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
        '/inventory/ai-agents?q=cursor'
      )
    );
    expect(search).toHaveValue('cursor');
  });

  it('claims an observed agent by adding it under its name, filled in from what PMM saw', async () => {
    cp.listInventory.mockResolvedValue([
      ...INVENTORY,
      inventoryAgent({
        name: 'pmm-factory',
        kind: 'observed',
        framework: 'Claude Code',
        team: 'pmm',
        description: 'Software factory',
      }),
    ]);
    api.getHarnessOptions.mockResolvedValue({
      harnesses: [{ id: 'claude-code', name: 'Claude Code' }],
      models: ['mac-agent', 'anthropic/*'],
    });
    renderAt('/inventory/ai-agents');

    fireEvent.click(await screen.findByTestId('ai-agent-claim-pmm-factory'));
    expect(
      screen.queryByTestId('ai-agent-claim-sql-analyst')
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId('ai-agent-remove-pmm-factory')
    ).not.toBeInTheDocument();
    const name = await screen.findByTestId('ai-add-agent-name');
    expect(name).toHaveValue('pmm-factory');
    expect(name).toBeDisabled();
    expect(await screen.findByText('anthropic/*')).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('ai-add-agent-submit'));

    await waitFor(() =>
      expect(api.addAgent).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'pmm-factory',
          harness: 'claude-code',
          model: 'anthropic/*',
          team: 'pmm',
          description: 'Software factory',
        })
      )
    );
  });

  it('claims an agent of another framework with the first model the gateway offers', async () => {
    api.getHarnessOptions.mockResolvedValue({
      harnesses: [{ id: 'other', name: 'Other' }],
      models: ['mac-agent'],
    });
    renderAt('/inventory/ai-agents');

    fireEvent.click(await screen.findByTestId('ai-agent-claim-cursor'));
    expect(await screen.findByText('mac-agent')).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('ai-add-agent-submit'));

    await waitFor(() =>
      expect(api.addAgent).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'cursor',
          harness: 'other',
          model: 'mac-agent',
        })
      )
    );
  });

  it('offers Remove, not Claim, for an added agent that has used no door yet', async () => {
    cp.listInventory.mockResolvedValue([
      ...INVENTORY,
      inventoryAgent({ name: 'typo-bot', kind: 'observed', registered: true }),
    ]);
    renderAt('/inventory/ai-agents');

    expect(
      await screen.findByTestId('ai-agent-remove-typo-bot')
    ).toBeInTheDocument();
    expect(
      screen.queryByTestId('ai-agent-claim-typo-bot')
    ).not.toBeInTheDocument();
  });

  it('removes an added agent that has used no door yet from its controls', async () => {
    cp.listInventory.mockResolvedValue([
      ...INVENTORY,
      inventoryAgent({ name: 'typo-bot', kind: 'observed', registered: true }),
    ]);
    renderAt('/ai-agents/agents/typo-bot?tab=controls');
    expect(await screen.findByTestId('ai-added-unused')).toBeInTheDocument();
    fireEvent.click(await screen.findByTestId('ai-controls-remove'));
    fireEvent.click(await screen.findByTestId('ai-agent-remove-confirm'));
    await waitFor(() =>
      expect(api.removeAgent).toHaveBeenCalledWith('typo-bot')
    );
  });

  it('asks to set up the gateway before an agent can be added', async () => {
    cp.getSettings.mockResolvedValue({
      ...SETTINGS,
      gateway: { ...SETTINGS.gateway, url: '', source: 'none' },
    });
    renderAt('/inventory/ai-agents');

    fireEvent.click(await screen.findByTestId('ai-add-agent'));
    expect(
      await screen.findByTestId('ai-add-agent-no-gateway')
    ).toBeInTheDocument();
    fireEvent.change(await screen.findByTestId('ai-add-agent-name'), {
      target: { value: 'new-bot' },
    });
    expect(screen.getByTestId('ai-add-agent-submit')).toBeDisabled();
  });

  it('removes a governed agent from the list once confirmed', async () => {
    renderAt('/inventory/ai-agents');

    fireEvent.click(await screen.findByTestId('ai-agent-remove-sql-analyst'));
    fireEvent.click(await screen.findByTestId('ai-agent-remove-confirm'));
    await waitFor(() =>
      expect(api.removeAgent).toHaveBeenCalledWith('sql-analyst')
    );
  });

  it('gives a viewer no add or claim action', async () => {
    renderAt('/inventory/ai-agents', TEST_USER_VIEWER);

    expect(
      await screen.findByTestId('ai-agent-kind-cursor')
    ).toBeInTheDocument();
    expect(screen.queryByTestId('ai-add-agent')).not.toBeInTheDocument();
    expect(
      screen.queryByTestId('ai-agent-claim-cursor')
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId('ai-agent-remove-sql-analyst')
    ).not.toBeInTheDocument();
  });

  it('shows an empty state when PMM sees no agent', async () => {
    cp.listInventory.mockResolvedValue([]);
    renderAt('/inventory/ai-agents');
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

  it('links to the Agent details dashboard for this agent', async () => {
    renderAt('/ai-agents/agents/sql-analyst');

    expect(
      await screen.findByTestId('ai-agent-dashboard-link')
    ).toHaveAttribute(
      'href',
      '/graph/d/ai-agent-details?var-agent=sql-analyst'
    );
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
    fireEvent.click(await screen.findByTestId('ai-agent-block-confirm'));

    await waitFor(() =>
      expect(screen.getByTestId('ai-agent-header-status')).toHaveTextContent(
        'Blocked'
      )
    );
  });

  it('shows the models an agent used apart from the models its key allows', async () => {
    cp.listInventory.mockResolvedValue(
      INVENTORY.map((a) =>
        a.name === 'sql-analyst'
          ? {
              ...a,
              models: ['claude-opus-5-5'],
              allowedModels: ['anthropic/*'],
            }
          : a
      )
    );
    renderAt('/ai-agents/agents/sql-analyst?tab=controls');

    const allowed = await screen.findByTestId('ai-controls-allowed-models');
    expect(within(allowed).getByText('anthropic/*')).toBeInTheDocument();
    expect(
      within(allowed).queryByText('claude-opus-5-5')
    ).not.toBeInTheDocument();
  });

  it('lists the gateway keys of an agent, including keys made outside PMM', async () => {
    renderAt('/ai-agents/agents/sql-analyst?tab=controls');

    const table = await screen.findByTestId('ai-keys-table');
    expect(api.listAgentKeys).toHaveBeenCalledWith('sql-analyst');
    expect(within(table).getByText('laptop-script')).toBeInTheDocument();
    expect(
      within(table).getByText(AgentMessages.keys.madeBy.gateway)
    ).toBeInTheDocument();
    expect(
      within(table).getAllByText(AgentMessages.keys.madeBy.pmm)
    ).toHaveLength(2);
    expect(
      within(table).getByText(AgentMessages.keys.agentItself)
    ).toBeInTheDocument();
    expect(screen.queryByTestId('ai-keys-block-rest')).not.toBeInTheDocument();
  });

  it('warns when a block missed keys made outside PMM, and blocks them again', async () => {
    api.listGovernedAgents.mockResolvedValue(
      AGENTS.map((a) =>
        a.name === 'sql-analyst' ? { ...a, blocked: true } : a
      )
    );
    api.blockAgent.mockResolvedValue({
      gateway: 'ok',
      keys: 'gateway error: 1 of 1 keys made outside PMM failed',
    });
    renderAt('/ai-agents/agents/sql-analyst?tab=controls');

    const table = await screen.findByTestId('ai-keys-table');
    expect(
      within(table).getAllByText(AgentMessages.keys.status.notBlocked)
    ).toHaveLength(2);
    fireEvent.click(screen.getByTestId('ai-keys-block-rest'));
    await waitFor(() =>
      expect(enqueueSnackbar).toHaveBeenCalledWith(
        AgentMessages.controls.keysFailed(
          'gateway error: 1 of 1 keys made outside PMM failed'
        ),
        { variant: 'warning' }
      )
    );
  });

  it('blocks a governed agent and sets its budget from Controls', async () => {
    renderAt('/ai-agents/agents/sql-analyst?tab=controls');

    fireEvent.click(await screen.findByTestId('ai-controls-block'));
    const dialog = await screen.findByTestId('ai-agent-block-dialog');
    expect(api.blockAgent).not.toHaveBeenCalled();
    const listed = await within(dialog).findByTestId('ai-agent-block-keys');
    expect(within(listed).getByText('sql-analyst')).toBeInTheDocument();
    expect(within(listed).getByText('laptop-script')).toBeInTheDocument();
    expect(
      within(listed).queryByText('sql-analyst:old@example.com')
    ).not.toBeInTheDocument();
    expect(
      within(dialog).getByTestId('ai-agent-block-outside')
    ).toHaveTextContent(AgentMessages.controls.blockDialog.outside(1));
    fireEvent.click(within(dialog).getByTestId('ai-agent-block-confirm'));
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

  it('lists the people of an agent and blocks or unblocks one of them', async () => {
    renderAt('/ai-agents/agents/sql-analyst?tab=people');

    const table = await screen.findByTestId('ai-people-table');
    expect(
      await within(table).findByText('maria@example.com')
    ).toBeInTheDocument();
    expect(
      within(table).getByText(AgentMessages.people.status.active)
    ).toBeInTheDocument();
    expect(
      within(table).getByText(AgentMessages.people.status.blocked)
    ).toBeInTheDocument();

    fireEvent.click(screen.getByTestId('ai-people-block-maria@example.com'));
    await waitFor(() =>
      expect(api.setMemberBlocked).toHaveBeenCalledWith(
        'sql-analyst',
        'maria@example.com',
        true
      )
    );
    expect(enqueueSnackbar).toHaveBeenCalledWith(
      AgentMessages.people.blockedDone('maria@example.com'),
      { variant: 'success' }
    );

    fireEvent.click(screen.getByTestId('ai-people-unblock-joe@example.com'));
    await waitFor(() =>
      expect(api.setMemberBlocked).toHaveBeenCalledWith(
        'sql-analyst',
        'joe@example.com',
        false
      )
    );
  });

  it('asks to add an observed agent before people can be blocked', async () => {
    api.listGovernedAgents.mockResolvedValue([]);
    renderAt('/ai-agents/agents/sql-analyst?tab=people');

    expect(
      await screen.findByTestId('ai-people-not-governed')
    ).toBeInTheDocument();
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

  it('shows the incidents that involve the agent in its Root cause tab', async () => {
    api.getIncidents.mockResolvedValue({
      incidents: [{ ...INCIDENTS[0], affectedAgents: ['sql-analyst'] }],
      notes: [],
    });
    renderAt('/ai-agents/agents/sql-analyst?tab=rca');

    expect(
      await screen.findByText('Hand-offs to a human of support-bot')
    ).toBeInTheDocument();
    expect(
      screen.getByText('vector store / docs (pgvector)')
    ).toBeInTheDocument();
    expect(screen.getByTestId('ai-rca-refresh')).toHaveTextContent(
      'Run analysis'
    );
  });

  it('shows no incident of other agents in its Root cause tab', async () => {
    renderAt('/ai-agents/agents/sql-analyst?tab=rca');

    expect(await screen.findByTestId('ai-rca-refresh')).toBeInTheDocument();
    await waitFor(() => expect(api.getIncidents).toHaveBeenCalled());
    expect(
      screen.queryByText('Hand-offs to a human of support-bot')
    ).not.toBeInTheDocument();
  });

  it('says when it does not know the agent', async () => {
    renderAt('/ai-agents/agents/nobody');
    expect(await screen.findByTestId('ai-agent-not-found')).toBeInTheDocument();
  });
});

describe('Governance', () => {
  it('approves a pending request and shows who it was for', async () => {
    api.listApprovals.mockResolvedValue([
      { ...APPROVALS[0], actingFor: 'tom@example.com' },
      APPROVALS[1],
    ]);
    renderAt('/ai-agents/approvals');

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
    renderAt('/ai-agents/approvals');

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
    renderAt('/ai-agents/approvals', TEST_USER_VIEWER);

    expect(
      await screen.findByText('CREATE INDEX ON orders (customer_id)')
    ).toBeInTheDocument();
    expect(
      screen.queryByTestId('ai-approval-approve-7')
    ).not.toBeInTheDocument();
  });

  it('reviews and applies the fix of a database role', async () => {
    renderAt('/ai-agents/roles');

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
    renderAt('/ai-agents/roles');

    expect(
      await screen.findByTestId('ai-role-error-sql-analyst')
    ).toHaveTextContent('password authentication failed');
  });

  it('shows a viewer the fix without an apply button', async () => {
    renderAt('/ai-agents/roles', TEST_USER_VIEWER);

    fireEvent.click(await screen.findByTestId('ai-role-review-sql-analyst'));
    expect(await screen.findByTestId('ai-role-fix-dialog')).toBeInTheDocument();
    expect(screen.queryByTestId('ai-role-fix-apply')).not.toBeInTheDocument();
  });
});

describe('Audit trail', () => {
  const recentChange = { ...AUDIT[0], ts: Math.floor(NOW / 1000) - 60 };

  it('lists data actions and changes in one table, and exports the audit log', async () => {
    api.listAuditRows.mockResolvedValue([
      recentChange,
      { ...recentChange, action: 'mcp.call', tool: 'run_sql', detail: '{}' },
    ]);
    renderAt('/ai-agents/audit');

    expect(await screen.findByText('by pmm-ui')).toBeInTheDocument();
    expect(screen.getByText('Agent blocked')).toBeInTheDocument();
    expect(screen.getByText('gateway: ok')).toBeInTheDocument();
    expect(screen.getByText('for jo@example.com')).toBeInTheDocument();
    expect(screen.queryByText('Database tool call')).not.toBeInTheDocument();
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
    expect(screen.getByTestId('ai-audit-changes')).toHaveTextContent('1');
    expect(screen.getByTestId('ai-audit-export-csv')).toHaveAttribute(
      'href',
      '/v1/ai-agents/audit/export?format=csv&hours=168'
    );
    expect(screen.getByTestId('ai-audit-export-json')).toHaveAttribute(
      'href',
      '/v1/ai-agents/audit/export?format=json&hours=168'
    );
    expect(screen.getByTestId('ai-audit-export-help')).toHaveTextContent(
      'SQL that only Query Analytics saw is not in the export'
    );
  });

  it.each([
    ['data', 'for jo@example.com', 'Agent blocked'],
    ['change', 'Agent blocked', 'for jo@example.com'],
  ])('shows only %s rows when asked', async (type, shown, hidden) => {
    api.listAuditRows.mockResolvedValue([recentChange]);
    renderAt(`/ai-agents/audit?type=${type}`);

    expect(await screen.findByText(shown)).toBeInTheDocument();
    expect(screen.queryByText(hidden)).not.toBeInTheDocument();
  });
});

describe('Settings', () => {
  it('shows every AI agent setting as sections of one tab', async () => {
    renderAt('/settings/ai-agents');

    expect(await screen.findByTestId('ai-gateway-url')).toBeInTheDocument();
    for (const section of ['gateway', 'export', 'identity', 'database']) {
      expect(
        screen.getByTestId(`ai-settings-${section}-section`)
      ).toBeInTheDocument();
    }
    expect(screen.queryByTestId('ai-settings-content')).not.toBeInTheDocument();
  });

  it('saves the gateway URL and admin key, and offers no built-in gateway', async () => {
    renderAt('/settings/ai-agents');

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

  it('warns about models agents use that the gateway lacks, counting a provider it passes to as offered, and shows a refused save next to the fields', async () => {
    cp.updateSettings.mockRejectedValue({
      isAxiosError: true,
      response: {
        status: 502,
        data: { detail: 'gateway unreachable: dial tcp' },
      },
    });
    renderAt('/settings/ai-agents');

    const missing = await screen.findByTestId('ai-gateway-missing');
    expect(missing).toHaveTextContent('qwen-3-32b, mistral/*');
    expect(missing).not.toHaveTextContent('anthropic/*');
    expect(screen.getByTestId('ai-gateway-providers')).toHaveTextContent(
      'anthropic/*'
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
    renderAt('/settings/ai-agents');

    fireEvent.click(await screen.findByTestId('ai-gateway-test'));
    expect(
      await screen.findByTestId('ai-gateway-test-result')
    ).toHaveTextContent(SettingsMessages.gateway.testOk(1, 1));
  });

  it('keeps content off by default and enables masking rules only when storing content', async () => {
    renderAt('/settings/otel');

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

  it('exports audit events only, and says alerts are Grafana alert rules', async () => {
    renderAt('/settings/ai-agents');

    expect(await screen.findByTestId('ai-export-url')).toBeInTheDocument();
    expect(screen.queryByTestId('ai-alerts-budget')).not.toBeInTheDocument();
    expect(
      screen.queryByRole('checkbox', { name: 'Alerts' })
    ).not.toBeInTheDocument();
    expect(screen.getByTestId('ai-settings-alert-rules')).toHaveTextContent(
      'folder “AI agents”'
    );
    expect(screen.getByRole('link', { name: 'Alert rules' })).toHaveAttribute(
      'href',
      '/graph/alerting/list?search=label%3Acategory%3Dai-agents'
    );
  });

  it('sends a test event to the saved webhook', async () => {
    renderAt('/settings/ai-agents');

    fireEvent.click(await screen.findByTestId('ai-export-test'));
    expect(
      await screen.findByTestId('ai-export-test-result')
    ).toHaveTextContent(SettingsMessages.export.testOk(200));
  });

  it('adopts an identity an agent platform vouched for', async () => {
    renderAt('/settings/ai-agents');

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
    renderAt('/settings/ai-agents');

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
    renderAt('/settings/ai-agents', TEST_USER_VIEWER);

    expect(await screen.findByTestId('ai-gateway-url')).toBeDisabled();
    expect(screen.queryByTestId('ai-gateway-save')).not.toBeInTheDocument();
    expect(screen.getByTestId('ai-admin-only')).toBeInTheDocument();
  });
});

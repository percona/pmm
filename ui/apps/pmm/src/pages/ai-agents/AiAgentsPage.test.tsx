import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Route, Routes } from 'react-router-dom';
import type {
  Approval,
  AuditRow,
  EvalState,
  GatewayState,
  GovernedAgent,
  IdentitiesState,
  Incident,
} from 'types/aiGovernance.types';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TEST_USER_ADMIN, TEST_USER_EDITOR } from 'utils/testStubs';
import { TestWrapper } from 'utils/testWrapper';
import { AiAgentsPage } from './AiAgentsPage';
import { Messages } from './AiAgentsPage.messages';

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
  getGateway: vi.fn(),
  setGateway: vi.fn(),
  setBuiltinGateway: vi.fn(),
}));

vi.mock('api/aiGovernance', () => api);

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

const GATEWAY: GatewayState = {
  mode: 'builtin',
  externalUrl: '',
  externalPublicUrl: '',
  hasMasterKey: false,
  builtinUrl: 'https://pmm.example/llm',
  agentUrl: 'https://pmm.example/llm',
  reachable: true,
  models: ['mac-agent'],
  neededModels: ['mac-agent', 'mac-assistant'],
  changedAt: null,
  builtinEnabled: true,
  builtinState: 'running',
};

const renderPage = (path = '/ai-agents', user = TEST_USER_ADMIN) =>
  render(
    wrapWithQueryProvider(
      <TestWrapper
        routerProps={{ initialEntries: [path] }}
        userContext={{ isLoading: false, user }}
      >
        <Routes>
          <Route path="ai-agents/:tab?" element={<AiAgentsPage />} />
        </Routes>
      </TestWrapper>
    )
  );

const unreachable = {
  isAxiosError: true,
  response: { status: 502, data: '<html>502 Bad Gateway</html>' },
};

describe('AiAgentsPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.listGovernedAgents.mockResolvedValue(AGENTS);
    api.blockAgent.mockResolvedValue({ gateway: 'ok' });
    api.unblockAgent.mockResolvedValue({ gateway: 'ok' });
    api.setAgentBudget.mockResolvedValue({ gateway: 'ok' });
    api.setAgentPromptVersion.mockResolvedValue({ gateway: 'ok' });
    api.removeAgent.mockResolvedValue({ gateway: 'ok', telemetryToken: 'ok' });
    api.listApprovals.mockResolvedValue(APPROVALS);
    api.decideApproval.mockResolvedValue({
      ...APPROVALS[0],
      status: 'approved',
    });
    api.listAuditRows.mockResolvedValue(AUDIT);
    api.getEvalState.mockResolvedValue(EVALS);
    api.getIncidents.mockResolvedValue({ incidents: INCIDENTS, notes: [] });
    api.listIdentities.mockResolvedValue(IDENTITIES);
    api.getGateway.mockResolvedValue(GATEWAY);
    api.setGateway.mockImplementation(async (u: { mode: string }) => ({
      ...GATEWAY,
      mode: u.mode,
    }));
    api.setBuiltinGateway.mockImplementation(async (enabled: boolean) => ({
      ...GATEWAY,
      builtinEnabled: enabled,
      builtinState: enabled ? 'running' : 'stopped',
    }));
    api.listObservedAgents.mockResolvedValue([
      {
        name: 'team-claude',
        sources: ['metrics'],
        kinds: ['Claude Code'],
        events: 40,
        firstSeen: 1_765_000_000,
        lastSeen: 1_765_000_500,
      },
    ]);
    api.getHarnessOptions.mockResolvedValue({
      harnesses: [
        { id: 'claude-code', name: 'Claude Code' },
        { id: 'openai-sdk', name: 'OpenAI-compatible SDK' },
      ],
      models: ['mac-agent'],
    });
    api.addAgent.mockResolvedValue({
      agent: 'team-claude',
      harness: 'claude-code',
      env: { ANTHROPIC_BASE_URL: 'https://pmm/llm' },
      prompt: 'Connect the AI agent `team-claude` to PMM.',
      dashboard: '/graph/d/ai-agent-details?var-agent=team-claude',
    });
    api.adoptIdentity.mockResolvedValue({
      ...IDENTITIES.identities[0],
      status: 'adopted',
      agent: 'rag-assistant',
    });
  });

  it('lists the agents with their spend, budget and status', async () => {
    renderPage();

    expect(
      await screen.findByTestId('ai-agent-spend-sql-analyst')
    ).toHaveTextContent('0.0123 / 1.00');
    expect(
      screen.getByTestId('ai-agent-spend-rag-assistant')
    ).toHaveTextContent('n/a / 0.50');
    expect(screen.getByTestId('ai-agent-status-sql-analyst')).toHaveTextContent(
      Messages.agents.active
    );
    expect(
      screen.getByTestId('ai-agent-status-rag-assistant')
    ).toHaveTextContent(Messages.agents.blocked);
    expect(screen.getByText('top_queries')).toBeInTheDocument();
    expect(screen.getByText(Messages.agents.noLlmKey)).toBeInTheDocument();
    expect(
      screen.getByTestId('ai-agent-identity-sql-analyst')
    ).toHaveTextContent(Messages.agents.verified);
    expect(screen.getByText(Messages.agents.notVerified)).toBeInTheDocument();
  });

  it('lists agents seen only in telemetry and manages one in PMM', async () => {
    renderPage();

    fireEvent.click(
      await screen.findByTestId('ai-observed-manage-team-claude')
    );
    expect(screen.getByTestId('ai-add-agent-name')).toHaveValue('team-claude');
    fireEvent.click(screen.getByTestId('ai-add-agent-submit'));

    await waitFor(() =>
      expect(api.addAgent).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'team-claude',
          harness: 'claude-code',
        })
      )
    );
    expect(await screen.findByTestId('ai-add-agent-prompt')).toHaveTextContent(
      'Connect the AI agent `team-claude` to PMM.'
    );
    expect(screen.getByTestId('ai-add-agent-env')).toHaveTextContent(
      'export ANTHROPIC_BASE_URL=https://pmm/llm'
    );
  });

  it('adopts an identity an agent platform vouched for', async () => {
    renderPage();

    const adopt = await screen.findByTestId('ai-identity-adopt-4');
    // its nickname matches a known agent, so that agent is preselected
    expect(screen.getByTestId('ai-identity-agent-4')).toHaveValue(
      'rag-assistant'
    );
    fireEvent.click(adopt);

    await waitFor(() =>
      expect(api.adoptIdentity).toHaveBeenCalledWith(4, 'rag-assistant')
    );
  });

  it('offers block for an active agent and unblock for a blocked one', async () => {
    renderPage();

    fireEvent.click(await screen.findByTestId('ai-agent-actions-sql-analyst'));
    expect(
      await screen.findByTestId('ai-agent-block-sql-analyst')
    ).toBeInTheDocument();
    expect(
      screen.queryByTestId('ai-agent-unblock-sql-analyst')
    ).not.toBeInTheDocument();
    fireEvent.keyDown(screen.getByRole('menu'), { key: 'Escape' });

    fireEvent.click(screen.getByTestId('ai-agent-actions-rag-assistant'));
    expect(
      await screen.findByTestId('ai-agent-unblock-rag-assistant')
    ).toBeInTheDocument();
  });

  it('links each agent to its dashboard and leaves navigation to the menu', async () => {
    renderPage();

    expect(
      await screen.findByTestId('ai-agent-details-sql-analyst')
    ).toHaveAttribute(
      'href',
      '/graph/d/ai-agent-details?var-agent=sql-analyst'
    );
    expect(screen.queryByRole('link', { name: 'Agent overview' })).toBeNull();
  });

  it('blocks an agent and reloads the list', async () => {
    renderPage();

    fireEvent.click(await screen.findByTestId('ai-agent-actions-sql-analyst'));
    fireEvent.click(await screen.findByTestId('ai-agent-block-sql-analyst'));

    await waitFor(() =>
      expect(api.blockAgent).toHaveBeenCalledWith('sql-analyst')
    );
    await waitFor(() =>
      expect(api.listGovernedAgents).toHaveBeenCalledTimes(2)
    );
    expect(enqueueSnackbar).toHaveBeenCalledWith(
      Messages.agents.blockedDone('sql-analyst'),
      { variant: 'success' }
    );
  });

  it('warns when the LLM gateway does not apply a change', async () => {
    api.unblockAgent.mockResolvedValue({ gateway: 'gateway error: 500' });
    renderPage();

    fireEvent.click(
      await screen.findByTestId('ai-agent-actions-rag-assistant')
    );
    fireEvent.click(
      await screen.findByTestId('ai-agent-unblock-rag-assistant')
    );

    await waitFor(() =>
      expect(enqueueSnackbar).toHaveBeenCalledWith(
        Messages.agents.gatewayFailed('gateway error: 500'),
        { variant: 'warning' }
      )
    );
  });

  it('sets the budget of an agent', async () => {
    renderPage();

    fireEvent.click(await screen.findByTestId('ai-agent-actions-sql-analyst'));
    fireEvent.click(
      await screen.findByTestId('ai-agent-budget-open-sql-analyst')
    );
    fireEvent.change(
      await screen.findByTestId('ai-agent-budget-input-sql-analyst'),
      { target: { value: '2.5' } }
    );
    fireEvent.click(screen.getByTestId('ai-agent-budget-submit-sql-analyst'));

    await waitFor(() =>
      expect(api.setAgentBudget).toHaveBeenCalledWith('sql-analyst', 2.5)
    );
    expect(
      screen.queryByTestId('ai-agent-budget-dialog-sql-analyst')
    ).not.toBeInTheDocument();
  });

  it('removes an agent only once confirmed, then reloads the list', async () => {
    renderPage();

    fireEvent.click(await screen.findByTestId('ai-agent-actions-sql-analyst'));
    fireEvent.click(await screen.findByTestId('ai-agent-remove-sql-analyst'));
    expect(
      await screen.findByTestId('ai-agent-remove-message')
    ).toHaveTextContent('By removing agent “sql-analyst”');
    for (const effect of Messages.agents.remove.effects) {
      expect(screen.getByText(effect)).toBeInTheDocument();
    }
    fireEvent.click(screen.getByTestId('ai-agent-remove-cancel'));
    await waitFor(() =>
      expect(
        screen.queryByTestId('ai-agent-remove-dialog')
      ).not.toBeInTheDocument()
    );
    expect(api.removeAgent).not.toHaveBeenCalled();

    fireEvent.click(screen.getByTestId('ai-agent-actions-sql-analyst'));
    fireEvent.click(await screen.findByTestId('ai-agent-remove-sql-analyst'));
    fireEvent.click(await screen.findByTestId('ai-agent-remove-confirm'));

    await waitFor(() =>
      expect(api.removeAgent).toHaveBeenCalledWith('sql-analyst')
    );
    await waitFor(() =>
      expect(api.listGovernedAgents).toHaveBeenCalledTimes(2)
    );
    expect(enqueueSnackbar).toHaveBeenCalledWith(
      Messages.agents.remove.done('sql-analyst'),
      { variant: 'success' }
    );
    expect(
      screen.queryByTestId('ai-agent-remove-dialog')
    ).not.toBeInTheDocument();
  });

  it('warns when a removed agent may keep a working key', async () => {
    api.removeAgent.mockResolvedValue({
      gateway: 'ok',
      telemetryToken: 'grafana error: 403',
    });
    renderPage();

    fireEvent.click(await screen.findByTestId('ai-agent-actions-sql-analyst'));
    fireEvent.click(await screen.findByTestId('ai-agent-remove-sql-analyst'));
    fireEvent.click(await screen.findByTestId('ai-agent-remove-confirm'));

    await waitFor(() =>
      expect(enqueueSnackbar).toHaveBeenCalledWith(
        Messages.agents.remove.partlyDone('sql-analyst', [
          Messages.agents.remove.telemetryFailed('grafana error: 403'),
        ]),
        { variant: 'warning' }
      )
    );
  });

  it('switches the prompt version of an agent', async () => {
    renderPage();

    fireEvent.mouseDown(
      await screen.findByRole('combobox', {
        name: `${Messages.agents.columns.promptVersion} sql-analyst`,
      })
    );
    fireEvent.click(await screen.findByRole('option', { name: 'v2' }));

    await waitFor(() =>
      expect(api.setAgentPromptVersion).toHaveBeenCalledWith(
        'sql-analyst',
        'v2'
      )
    );
  });

  it('says so when the governance service is unreachable', async () => {
    api.listGovernedAgents.mockRejectedValue(unreachable);
    renderPage();

    expect(await screen.findByTestId('ai-agents-error')).toHaveTextContent(
      Messages.errors.unreachable
    );
  });

  it('approves a pending request and offers no decision on a decided one', async () => {
    renderPage('/ai-agents/approvals');

    expect(
      await screen.findByText('create_index(table=orders, column=customer_id)')
    ).toBeInTheDocument();
    expect(screen.getByTestId('ai-approval-status-6')).toHaveTextContent(
      'executed'
    );
    expect(
      screen.queryByTestId('ai-approval-approve-6')
    ).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId('ai-approval-approve-7'));

    await waitFor(() =>
      expect(api.decideApproval).toHaveBeenCalledWith(7, 'approve')
    );
    await waitFor(() => expect(api.listApprovals).toHaveBeenCalledTimes(2));
  });

  it('shows the latest SQL scores and vector recall', async () => {
    renderPage('/ai-agents/evals');

    expect(
      await screen.findByTestId('ai-eval-score-sql-analyst-123456')
    ).toHaveTextContent('40');
    expect(
      screen.getByText('seq scan on orders (~500000 rows)')
    ).toBeInTheDocument();
    expect(screen.getByTestId('ai-eval-recall')).toHaveTextContent(
      'recall@10 = 0.72'
    );
  });

  it('shows the audit log', async () => {
    renderPage('/ai-agents/audit');

    expect(await screen.findByText('pmm-ui')).toBeInTheDocument();
    expect(api.listAuditRows).toHaveBeenCalledWith(100);
  });

  it('lists the incidents with their likely root cause', async () => {
    renderPage('/ai-agents/rca');

    expect(
      await screen.findByText('Hand-offs to a human of support-bot')
    ).toBeInTheDocument();
    expect(
      screen.getByText('vector store / docs (pgvector)')
    ).toBeInTheDocument();
    expect(
      screen.getByTestId('ai-incident-status-1796800000-recall-docs')
    ).toHaveTextContent('Ongoing');
    expect(api.getIncidents).toHaveBeenCalledWith(3);
  });

  it('hands an incident to the Assistant with its analysis', async () => {
    renderPage('/ai-agents/rca');

    fireEvent.click(await screen.findByRole('button', { name: 'Expand' }));
    const href =
      (
        await screen.findByTestId('ai-incident-ask-1796800000-recall-docs')
      ).getAttribute('href') ?? '';
    const ask = new URLSearchParams(href.split('?')[1]).get('ask') ?? '';

    expect(href.split('?')[0]).toMatch(/assistant$/);
    expect(ask).toContain('Likely root cause (high confidence): vector store');
    expect(ask).toContain('Preceded by: shop: setting hnsw.ef_search set');
    expect(ask).toContain('Suggested fix:');
  });

  it('shows the governed gateway and the models it lacks', async () => {
    renderPage('/ai-agents/gateway');

    expect(await screen.findByTestId('ai-gateway-status')).toHaveTextContent(
      'Active: the gateway built into PMM'
    );
    expect(screen.getByTestId('ai-gateway-agent-url')).toHaveTextContent(
      'https://pmm.example/llm'
    );
    expect(screen.getByTestId('ai-gateway-missing-models')).toHaveTextContent(
      'mac-assistant'
    );
    expect(screen.getByTestId('ai-gateway-save')).toBeDisabled();
  });

  it('switches to an external gateway with its URL and admin key', async () => {
    renderPage('/ai-agents/gateway');

    fireEvent.click(
      await screen.findByRole('radio', { name: Messages.gateway.external })
    );
    expect(screen.getByTestId('ai-gateway-switch-warning')).toBeInTheDocument();
    expect(screen.getByTestId('ai-gateway-save')).toBeDisabled();

    fireEvent.change(screen.getByTestId('ai-gateway-url'), {
      target: { value: 'http://litellm.corp:4000' },
    });
    fireEvent.change(screen.getByTestId('ai-gateway-master-key'), {
      target: { value: 'sk-admin' },
    });
    fireEvent.click(screen.getByTestId('ai-gateway-save'));

    await waitFor(() =>
      expect(api.setGateway).toHaveBeenCalledWith({
        mode: 'external',
        url: 'http://litellm.corp:4000',
        masterKey: 'sk-admin',
        publicUrl: '',
      })
    );
    await waitFor(() =>
      expect(enqueueSnackbar).toHaveBeenCalledWith(
        Messages.gateway.saved('external'),
        { variant: 'success' }
      )
    );
  });

  it('keeps the saved admin key when the URL does not change', async () => {
    api.getGateway.mockResolvedValue({
      ...GATEWAY,
      mode: 'external',
      externalUrl: 'http://litellm.corp:4000',
      hasMasterKey: true,
    });
    renderPage('/ai-agents/gateway');

    fireEvent.change(await screen.findByTestId('ai-gateway-public-url'), {
      target: { value: 'https://llm.corp' },
    });
    fireEvent.click(screen.getByTestId('ai-gateway-save'));

    await waitFor(() =>
      expect(api.setGateway).toHaveBeenCalledWith({
        mode: 'external',
        url: 'http://litellm.corp:4000',
        masterKey: undefined,
        publicUrl: 'https://llm.corp',
      })
    );
  });

  it('turns the built-in gateway off and shows its state', async () => {
    renderPage('/ai-agents/gateway');

    expect(
      await screen.findByTestId('ai-gateway-builtin-state')
    ).toHaveTextContent('Running');
    expect(screen.getByTestId('ai-gateway-builtin')).toHaveTextContent(
      Messages.gateway.builtinNote
    );
    const toggle = screen.getByLabelText(Messages.gateway.builtinSwitch);
    expect(toggle).toBeChecked();

    fireEvent.click(toggle);

    await waitFor(() =>
      expect(api.setBuiltinGateway).toHaveBeenCalledWith(false)
    );
    await waitFor(() =>
      expect(enqueueSnackbar).toHaveBeenCalledWith(
        Messages.gateway.builtinSaved(false),
        { variant: 'success' }
      )
    );
    expect(api.setGateway).not.toHaveBeenCalled();
  });

  it('turns the built-in gateway on', async () => {
    api.getGateway.mockResolvedValue({
      ...GATEWAY,
      builtinEnabled: false,
      builtinState: 'stopped',
    });
    renderPage('/ai-agents/gateway');

    expect(
      await screen.findByTestId('ai-gateway-builtin-state')
    ).toHaveTextContent('Stopped');
    expect(screen.getByTestId('ai-gateway-builtin-off')).toBeInTheDocument();
    const toggle = screen.getByLabelText(Messages.gateway.builtinSwitch);
    expect(toggle).not.toBeChecked();

    fireEvent.click(toggle);

    await waitFor(() =>
      expect(api.setBuiltinGateway).toHaveBeenCalledWith(true)
    );
    await waitFor(() =>
      expect(enqueueSnackbar).toHaveBeenCalledWith(
        Messages.gateway.builtinSaved(true),
        { variant: 'success' }
      )
    );
  });

  it('reports a built-in gateway that did not start', async () => {
    api.getGateway.mockResolvedValue({
      ...GATEWAY,
      builtinEnabled: false,
      builtinState: 'stopped',
    });
    api.setBuiltinGateway.mockRejectedValue({
      isAxiosError: true,
      response: {
        status: 500,
        data: {
          detail: 'the built-in gateway is on, but did not start: timeout',
        },
      },
    });
    renderPage('/ai-agents/gateway');

    fireEvent.click(
      await screen.findByLabelText(Messages.gateway.builtinSwitch)
    );

    await waitFor(() =>
      expect(enqueueSnackbar).toHaveBeenCalledWith(
        'the built-in gateway is on, but did not start: timeout',
        { variant: 'error' }
      )
    );
  });

  it('does not switch to the built-in gateway while it is off', async () => {
    api.getGateway.mockResolvedValue({
      ...GATEWAY,
      mode: 'external',
      externalUrl: 'http://litellm.corp:4000',
      hasMasterKey: true,
      builtinEnabled: false,
      builtinState: 'stopped',
    });
    renderPage('/ai-agents/gateway');

    fireEvent.click(
      await screen.findByRole('radio', {
        name: Messages.gateway.builtin('https://pmm.example/llm'),
      })
    );

    expect(screen.getByTestId('ai-gateway-builtin-off')).toBeInTheDocument();
    expect(screen.getByTestId('ai-gateway-save')).toBeDisabled();
  });

  it('is restricted to admins', () => {
    renderPage('/ai-agents', TEST_USER_EDITOR);

    expect(screen.getByTestId('unauthorized')).toBeInTheDocument();
    expect(api.listGovernedAgents).not.toHaveBeenCalled();
  });
});

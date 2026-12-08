import {
  blockAgent,
  decideApproval,
  getEvalState,
  listGovernedAgents,
  runRootCauseAnalysis,
  setAgentBudget,
  setAgentPromptVersion,
} from './aiGovernance';

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));

vi.mock('./api', () => ({ aiGovernanceApi: { get, post } }));

describe('aiGovernance API', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('maps the snake_case agent list', async () => {
    get.mockResolvedValue({
      data: [
        {
          name: 'sql-analyst',
          blocked: true,
          max_budget: 1.5,
          spend: null,
          prompt_version: 'v2',
          permissions: ['explain'],
          pending_approvals: 2,
          has_llm_key: true,
        },
      ],
    });

    expect(await listGovernedAgents()).toEqual([
      {
        name: 'sql-analyst',
        blocked: true,
        maxBudget: 1.5,
        spend: null,
        promptVersion: 'v2',
        permissions: ['explain'],
        pendingApprovals: 2,
        hasLlmKey: true,
      },
    ]);
    expect(get).toHaveBeenCalledWith('/agents');
  });

  it('sends agent changes in the service format and returns the gateway outcome', async () => {
    post.mockResolvedValue({ data: { gateway: 'gateway error: down' } });

    expect(await blockAgent('rag assistant')).toEqual({
      gateway: 'gateway error: down',
    });
    expect(post).toHaveBeenCalledWith(
      '/agents/rag%20assistant/block',
      undefined
    );

    post.mockResolvedValue({ data: { gateway: 'ok' } });
    await setAgentBudget('sql-analyst', 2.5);
    expect(post).toHaveBeenLastCalledWith('/agents/sql-analyst/budget', {
      max_budget: 2.5,
    });

    post.mockResolvedValue({ data: { prompt_version: 'v2' } });
    expect(await setAgentPromptVersion('sql-analyst', 'v2')).toEqual({
      gateway: 'ok',
    });
    expect(post).toHaveBeenLastCalledWith('/agents/sql-analyst/config', {
      prompt_version: 'v2',
    });
  });

  it('posts a decision to the approval', async () => {
    post.mockResolvedValue({
      data: {
        id: 3,
        agent: 'dba-agent',
        tool: 'create_index',
        args: { table: 'orders', column: 'customer_id' },
        status: 'approved',
        created_at: 100,
        decided_at: 200,
        result: null,
      },
    });

    expect(await decideApproval(3, 'approve')).toMatchObject({
      id: 3,
      status: 'approved',
      args: { table: 'orders', column: 'customer_id' },
      createdAt: 100,
      decidedAt: 200,
    });
    expect(post).toHaveBeenCalledWith('/approvals/3/approve');
  });

  it('has no recall sample until the service reports one', async () => {
    get.mockResolvedValue({
      data: {
        sql: [],
        recall: {},
        status: { sql_eval: 'not run yet', recall_eval: 'not run yet' },
      },
    });

    expect(await getEvalState()).toEqual({
      sql: [],
      recall: null,
      sqlEvalStatus: 'not run yet',
      recallEvalStatus: 'not run yet',
    });
  });

  it('maps the SQL scores and the recall sample', async () => {
    get.mockResolvedValue({
      data: {
        sql: [
          {
            ts: 10,
            agent: 'sql-analyst',
            tool: 'search_orders',
            prompt_version: 'v1',
            queryid: '42',
            score: 85,
            reasons: [],
            mean_ms: 3.5,
            calls: 4,
            query: 'SELECT 1',
          },
        ],
        recall: {
          recall_at_10: 0.95,
          ef_search: 40,
          index_present: true,
          questions: 20,
          ts: 11,
        },
        status: { sql_eval: 'ok', recall_eval: 'ok' },
      },
    });

    const state = await getEvalState();

    expect(state.sql[0]).toMatchObject({
      promptVersion: 'v1',
      meanMs: 3.5,
      score: 85,
    });
    expect(state.recall).toEqual({
      recallAt10: 0.95,
      efSearch: 40,
      indexPresent: true,
      questions: 20,
      ts: 11,
    });
  });

  it('asks for a root cause analysis over the given window', async () => {
    get.mockResolvedValue({ data: { markdown: '## RCA', findings: [] } });

    expect(await runRootCauseAnalysis(30)).toEqual({ markdown: '## RCA' });
    expect(get).toHaveBeenCalledWith('/rca', { params: { minutes: 30 } });
  });
});

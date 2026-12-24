import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { Route, Routes, useLocation } from 'react-router-dom';
import { TEST_USER_VIEWER } from 'utils/testStubs';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { Messages } from './AgentRuns.messages';
import { AgentRunsPage } from './AgentRunsPage';
import { CLAUDE_TRACE, runSummary, SUPPORT_TRACE } from './runs.fixtures';

const { listAgentRuns, listUntracedAgents } = vi.hoisted(() => ({
  listAgentRuns: vi.fn(),
  listUntracedAgents: vi.fn(),
}));

vi.mock('api/agentRuns', async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  listAgentRuns,
  listUntracedAgents,
}));

const RUNS = [
  runSummary(),
  runSummary({
    traceId: SUPPORT_TRACE,
    agent: 'support-bot',
    kind: 'agent',
    person: '',
    actingFor: 'noah@example.com',
    repo: '',
    team: '',
    tools: [{ name: 'search_help_center', count: 1 }],
    toolCalls: 1,
    skills: [],
    subagents: [],
    modelCalls: 2,
    cost: 0.0029,
    waitedMs: 0,
    escalated: true,
    status: 'escalated',
  }),
];

const RunProbe = () => <div data-testid="probe">{useLocation().pathname}</div>;

const renderPage = (path = '/ai-agents/runs') =>
  render(
    wrapWithQueryProvider(
      <TestWrapper
        routerProps={{ initialEntries: [path] }}
        userContext={{ isLoading: false, user: TEST_USER_VIEWER }}
      >
        <Routes>
          <Route path="ai-agents/runs" element={<AgentRunsPage />} />
          <Route path="ai-agents/runs/:traceId" element={<RunProbe />} />
        </Routes>
      </TestWrapper>
    )
  );

describe('AgentRunsPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    listAgentRuns.mockResolvedValue(RUNS);
    listUntracedAgents.mockResolvedValue([]);
  });

  it('shows who each run was for: the end user, or the developer of a coding agent', async () => {
    renderPage();

    expect(
      await screen.findByTestId(`run-acting-for-${SUPPORT_TRACE}`)
    ).toHaveTextContent('noah@example.com');
    expect(
      screen.getByTestId(`run-acting-for-${CLAUDE_TRACE}`)
    ).toHaveTextContent('dev@example.com');
  });

  it('filters by who the run was for', async () => {
    renderPage('/ai-agents/runs?for=noah%40example.com');

    await screen.findByTestId(`run-row-${SUPPORT_TRACE}`);
    expect(
      screen.queryByTestId(`run-row-${CLAUDE_TRACE}`)
    ).not.toBeInTheDocument();
  });

  it('lists the runs of every agent with what they did', async () => {
    renderPage();

    const claude = await screen.findByTestId(`run-row-${CLAUDE_TRACE}`);
    expect(within(claude).getByText('claude-code-runners')).toBeInTheDocument();
    expect(within(claude).getByText('Claude Code')).toBeInTheDocument();
    expect(within(claude).getByText('dev@example.com')).toBeInTheDocument();
    expect(
      within(claude).getByText('percona/pmm-qa · team pmm')
    ).toBeInTheDocument();
    expect(within(claude).getByText('Explore')).toBeInTheDocument();
    expect(within(claude).getByText('pmm-qa:repos')).toBeInTheDocument();
    expect(within(claude).getByText('Bash ×2')).toBeInTheDocument();
    expect(
      within(claude).getByText('github: get_file_contents')
    ).toBeInTheDocument();
    expect(within(claude).getByText('waited 2.0 s')).toBeInTheDocument();

    const bot = screen.getByTestId(`run-row-${SUPPORT_TRACE}`);
    expect(within(bot).getByText('search_help_center')).toBeInTheDocument();
    expect(
      within(bot).getByText(Messages.status.escalated)
    ).toBeInTheDocument();
    expect(within(bot).getByText(/\$0\.0029/)).toBeInTheDocument();

    expect(screen.getByTestId('runs-kpi-runs')).toHaveTextContent('2');
    expect(screen.getByTestId('runs-kpi-problems')).toHaveTextContent('1');
  });

  it('links to the AI overview dashboard', async () => {
    renderPage();

    expect(await screen.findByTestId('runs-dashboard-link')).toHaveAttribute(
      'href',
      '/graph/d/ai-agents-overview'
    );
  });

  it('opens a run', async () => {
    renderPage();

    fireEvent.click(await screen.findByTestId(`run-row-${SUPPORT_TRACE}`));

    expect(screen.getByTestId('probe')).toHaveTextContent(
      `/ai-agents/runs/${SUPPORT_TRACE}`
    );
  });

  it('filters by agent from the URL and by runs that need attention', async () => {
    renderPage('/ai-agents/runs?agent=support-bot');

    await screen.findByTestId(`run-row-${SUPPORT_TRACE}`);
    expect(
      screen.queryByTestId(`run-row-${CLAUDE_TRACE}`)
    ).not.toBeInTheDocument();

    fireEvent.click(
      within(screen.getByTestId('runs-problems')).getByRole('switch')
    );
    expect(screen.getByTestId(`run-row-${SUPPORT_TRACE}`)).toBeInTheDocument();
  });

  it('hides runs that went fine when asked for problems only', async () => {
    renderPage('/ai-agents/runs?problems=1');

    await screen.findByTestId(`run-row-${SUPPORT_TRACE}`);
    expect(
      screen.queryByTestId(`run-row-${CLAUDE_TRACE}`)
    ).not.toBeInTheDocument();
  });

  it('queries the chosen time range', async () => {
    renderPage('/ai-agents/runs?range=1h');

    await waitFor(() => expect(listAgentRuns).toHaveBeenCalled());
    const [from, to] = listAgentRuns.mock.calls[0];
    expect(to - from).toBe(60 * 60 * 1000);
  });

  it('says when there are no runs', async () => {
    listAgentRuns.mockResolvedValue([]);
    renderPage();

    expect(await screen.findByTestId('runs-empty')).toHaveTextContent(
      Messages.list.empty
    );
  });

  it('names the agents that send Claude Code metrics but no traces, and the settings that turn traces on', async () => {
    listAgentRuns.mockResolvedValue([]);
    listUntracedAgents.mockResolvedValue(['pmm-factory']);
    renderPage();

    const notice = await screen.findByTestId('runs-untraced');
    expect(notice).toHaveTextContent(
      'pmm-factory sends Claude Code metrics but no traces'
    );
    expect(notice).toHaveTextContent('CLAUDE_CODE_ENHANCED_TELEMETRY_BETA=1');
    expect(notice).toHaveTextContent('OTEL_TRACES_EXPORTER=otlp');
  });

  it('says nothing about traces when every agent sends them', async () => {
    renderPage();

    await screen.findByTestId(`run-acting-for-${SUPPORT_TRACE}`);
    expect(screen.queryByTestId('runs-untraced')).not.toBeInTheDocument();
  });

  it('shows a query error', async () => {
    listAgentRuns.mockRejectedValue(new Error('boom'));
    renderPage();

    expect(await screen.findByTestId('runs-error')).toHaveTextContent('boom');
  });
});

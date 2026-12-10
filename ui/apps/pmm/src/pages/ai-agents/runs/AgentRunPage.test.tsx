import { fireEvent, render, screen, within } from '@testing-library/react';
import { Route, Routes } from 'react-router-dom';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { Messages } from './AgentRuns.messages';
import { AgentRunPage } from './AgentRunPage';
import {
  CLAUDE_CODE_SPANS,
  CLAUDE_TRACE,
  SUPPORT_BOT_SPANS,
  SUPPORT_TRACE,
} from './runs.fixtures';

const { getRunSpans } = vi.hoisted(() => ({ getRunSpans: vi.fn() }));

vi.mock('api/agentRuns', async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  getRunSpans,
}));

const renderPage = (traceId: string) =>
  render(
    wrapWithQueryProvider(
      <TestWrapper
        routerProps={{ initialEntries: [`/ai-agents/runs/${traceId}`] }}
      >
        <Routes>
          <Route path="ai-agents/runs/:traceId" element={<AgentRunPage />} />
        </Routes>
      </TestWrapper>
    )
  );

describe('AgentRunPage', () => {
  beforeEach(() => vi.clearAllMocks());

  it('sums up a Claude Code run and lists its steps', async () => {
    getRunSpans.mockResolvedValue(CLAUDE_CODE_SPANS);
    renderPage(CLAUDE_TRACE);

    expect(await screen.findByTestId('run-agent')).toHaveTextContent(
      'claude-code-runners'
    );
    expect(screen.getByTestId('run-meta')).toHaveTextContent(
      'Claude Code · dev@example.com · percona/pmm-qa · team pmm'
    );
    expect(screen.getByTestId('run-kpi-duration')).toHaveTextContent('23 s');
    expect(screen.getByTestId('run-kpi-model')).toHaveTextContent('3');
    expect(screen.getByTestId('run-kpi-tools')).toHaveTextContent('7');
    expect(screen.getByTestId('run-kpi-errors')).toHaveTextContent('1');
    expect(screen.getByTestId('run-status-error')).toBeInTheDocument();
    expect(
      within(screen.getByTestId('run-tools')).getByText('Bash ×2')
    ).toBeInTheDocument();

    const steps = screen.getByTestId('run-steps');
    expect(
      within(steps).getByText('Subagent Explore (3 steps)')
    ).toBeInTheDocument();
    expect(
      within(steps).getByText('MCP github: get_file_contents')
    ).toBeInTheDocument();
    expect(within(steps).getByText('Skill pmm-qa:repos')).toBeInTheDocument();
    expect(
      within(steps).getByText('Waiting for permission')
    ).toBeInTheDocument();
    expect(within(steps).getByText('File does not exist')).toBeInTheDocument();
    expect(getRunSpans).toHaveBeenCalledWith(CLAUDE_TRACE);
  });

  it('collapses a subagent', async () => {
    getRunSpans.mockResolvedValue(CLAUDE_CODE_SPANS);
    renderPage(CLAUDE_TRACE);

    const steps = await screen.findByTestId('run-steps');
    expect(within(steps).getByText('SubagentHandback')).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('step-toggle-agent'));
    expect(
      within(steps).queryByText('SubagentHandback')
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId('step-toggle-agent'));
    expect(within(steps).getByText('SubagentHandback')).toBeInTheDocument();
  });

  it('filters the steps to problems', async () => {
    getRunSpans.mockResolvedValue(CLAUDE_CODE_SPANS);
    renderPage(CLAUDE_TRACE);

    await screen.findByTestId('run-steps');
    fireEvent.click(screen.getByTestId('steps-filter-problems'));

    const steps = screen.getByTestId('run-steps');
    expect(within(steps).getByText('Read foo.go')).toBeInTheDocument();
    expect(
      within(steps).getByText('Waiting for permission')
    ).toBeInTheDocument();
    expect(
      within(steps).queryByText('MCP github: get_file_contents')
    ).not.toBeInTheDocument();
  });

  it('opens a step in the side panel with its safe details', async () => {
    getRunSpans.mockResolvedValue(CLAUDE_CODE_SPANS);
    renderPage(CLAUDE_TRACE);

    fireEvent.click(await screen.findByTestId('step-sub-bash'));

    const panel = screen.getByTestId('step-panel');
    expect(within(panel).getByTestId('step-panel-title')).toHaveTextContent(
      'Bash: find . -name chaos-vm.sh 2>&1 | head'
    );
    expect(
      within(panel).getAllByText(
        'cd /opt/pmm-ai && find . -name chaos-vm.sh 2>&1 | head'
      ).length
    ).toBeGreaterThan(0);
    expect(
      within(panel).getByText(Messages.step.attributesHint)
    ).toBeInTheDocument();

    fireEvent.click(screen.getByTestId('step-panel-close'));
    expect(screen.queryByTestId('step-panel')).not.toBeInTheDocument();
  });

  it('shows the failure of a failed step', async () => {
    getRunSpans.mockResolvedValue(CLAUDE_CODE_SPANS);
    renderPage(CLAUDE_TRACE);

    fireEvent.click(await screen.findByTestId('step-read'));

    expect(screen.getByTestId('step-panel-error')).toHaveTextContent(
      'File does not exist'
    );
  });

  it('reads a support bot run: SQL, cost and escalation', async () => {
    getRunSpans.mockResolvedValue(SUPPORT_BOT_SPANS);
    renderPage(SUPPORT_TRACE);

    expect(await screen.findByTestId('run-agent')).toHaveTextContent(
      'support-bot'
    );
    expect(screen.getByTestId('run-status-escalated')).toBeInTheDocument();
    expect(screen.getByTestId('run-kpi-cost')).toHaveTextContent('$0.0029');
    expect(screen.getByTestId('run-facts')).toHaveTextContent(
      'Retrieval hit rate: 50 %'
    );

    const steps = screen.getByTestId('run-steps');
    expect(
      within(steps).getByText('Escalated to a person')
    ).toBeInTheDocument();
    expect(within(steps).queryByText('auth')).not.toBeInTheDocument();
    expect(
      within(steps).queryByText('Received Proxy Server Request')
    ).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId('step-search'));
    expect(
      within(screen.getByTestId('step-panel')).getAllByText(
        /FROM docs ORDER BY embedding/
      ).length
    ).toBeGreaterThan(0);
  });

  it('says when the run is not in PMM', async () => {
    getRunSpans.mockResolvedValue([]);
    renderPage(SUPPORT_TRACE);

    expect(await screen.findByTestId('run-not-found')).toHaveTextContent(
      Messages.run.notFound
    );
  });

  it('does not query for something that is not a trace ID', () => {
    renderPage('not-a-trace');

    expect(screen.getByText(Messages.run.badId)).toBeInTheDocument();
    expect(getRunSpans).not.toHaveBeenCalled();
  });
});

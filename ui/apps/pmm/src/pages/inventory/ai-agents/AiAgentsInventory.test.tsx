import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { Messages as AiMessages } from 'pages/ai-agents/AiAgentsPage.messages';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { AiAgentsInventory } from './AiAgentsInventory';

const api = vi.hoisted(() => ({
  listGovernedAgents: vi.fn(),
  listObservedAgents: vi.fn(),
  getHarnessOptions: vi.fn(),
  addAgent: vi.fn(),
  removeAgent: vi.fn(),
}));

vi.mock('api/aiGovernance', () => api);

const { enqueueSnackbar } = vi.hoisted(() => ({ enqueueSnackbar: vi.fn() }));

vi.mock('notistack', () => ({ enqueueSnackbar }));

const renderInventory = () =>
  render(
    wrapWithQueryProvider(<TestWrapper>{<AiAgentsInventory />}</TestWrapper>)
  );

const openRemoveDialog = async (name: string) => {
  const row = (await screen.findByText(name)).closest('tr');
  expect(row).not.toBeNull();
  fireEvent.click(
    within(row as HTMLElement).getByRole('button', { name: 'Row Actions' })
  );
  fireEvent.click(
    await screen.findByRole('menuitem', { name: AiMessages.agents.remove.menu })
  );
  return screen.findByTestId('ai-agent-remove-dialog');
};

describe('AiAgentsInventory', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.listGovernedAgents.mockResolvedValue([
      {
        name: 'support-bot',
        blocked: false,
        maxBudget: 5,
        spend: 1,
        promptVersion: 'v1',
        permissions: [],
        pendingApprovals: 0,
        hasLlmKey: true,
        harness: null,
        identity: null,
      },
      {
        name: 'team-claude',
        blocked: false,
        maxBudget: 5,
        spend: 0,
        promptVersion: 'v1',
        permissions: [],
        pendingApprovals: 0,
        hasLlmKey: true,
        harness: 'claude-code',
        identity: null,
      },
    ]);
    api.listObservedAgents.mockResolvedValue([]);
    api.getHarnessOptions.mockResolvedValue({
      harnesses: [{ id: 'claude-code', name: 'Claude Code' }],
      models: ['mac-agent'],
    });
    api.removeAgent.mockResolvedValue({ gateway: 'ok', telemetryToken: 'ok' });
  });

  it('lists the governed agents and opens the add dialog', async () => {
    renderInventory();

    expect(await screen.findByText('support-bot')).toHaveAttribute(
      'href',
      '/graph/d/ai-agent-details?var-agent=support-bot'
    );
    expect(screen.getByText('team-claude')).toHaveAttribute(
      'href',
      '/graph/d/claude-code-usage?var-service=team-claude'
    );
    fireEvent.click(screen.getByTestId('inventory-add-ai-agent'));
    expect(screen.getByTestId('ai-add-agent-dialog')).toBeInTheDocument();
  });

  it('removes an agent from its row actions once confirmed, then reloads the list', async () => {
    renderInventory();

    const dialog = await openRemoveDialog('team-claude');
    expect(
      within(dialog).getByTestId('ai-agent-remove-message')
    ).toHaveTextContent('By removing agent “team-claude”');
    fireEvent.click(within(dialog).getByTestId('ai-agent-remove-cancel'));
    await waitFor(() =>
      expect(
        screen.queryByTestId('ai-agent-remove-dialog')
      ).not.toBeInTheDocument()
    );
    expect(api.removeAgent).not.toHaveBeenCalled();

    fireEvent.click(
      within(await openRemoveDialog('team-claude')).getByTestId(
        'ai-agent-remove-confirm'
      )
    );

    await waitFor(() =>
      expect(api.removeAgent).toHaveBeenCalledWith('team-claude')
    );
    await waitFor(() =>
      expect(api.listGovernedAgents).toHaveBeenCalledTimes(2)
    );
    expect(enqueueSnackbar).toHaveBeenCalledWith(
      AiMessages.agents.remove.done('team-claude'),
      { variant: 'success' }
    );
  });

  it('shows the gateway result of a removal that left the key working', async () => {
    api.removeAgent.mockResolvedValue({
      gateway: 'gateway error: down',
      telemetryToken: 'ok',
    });
    renderInventory();

    fireEvent.click(
      within(await openRemoveDialog('support-bot')).getByTestId(
        'ai-agent-remove-confirm'
      )
    );

    await waitFor(() =>
      expect(enqueueSnackbar).toHaveBeenCalledWith(
        AiMessages.agents.remove.partlyDone('support-bot', [
          AiMessages.agents.remove.gatewayFailed('gateway error: down'),
        ]),
        { variant: 'warning' }
      )
    );
  });
});

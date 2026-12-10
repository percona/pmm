import { fireEvent, render, screen } from '@testing-library/react';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { AiAgentsInventory } from './AiAgentsInventory';

const api = vi.hoisted(() => ({
  listGovernedAgents: vi.fn(),
  listObservedAgents: vi.fn(),
  getHarnessOptions: vi.fn(),
  addAgent: vi.fn(),
}));

vi.mock('api/aiGovernance', () => api);

describe('AiAgentsInventory', () => {
  beforeEach(() => {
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
  });

  it('lists the governed agents and opens the add dialog', async () => {
    render(
      wrapWithQueryProvider(<TestWrapper>{<AiAgentsInventory />}</TestWrapper>)
    );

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
});

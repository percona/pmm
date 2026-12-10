import { render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { NeedsAttention } from './NeedsAttention';

const useProblems = vi.fn();
vi.mock('hooks/api/useHome', () => ({
  useProblems: () => useProblems(),
}));

const problem = {
  severity: 'warning',
  service: 'mysql-1',
  node: 'node-1',
  what: 'Replication lag',
  source: 'alert',
  since: '2026-01-01T10:00:00Z',
};

const renderCard = () =>
  render(
    <TestWrapper>
      <NeedsAttention onAsk={vi.fn()} />
    </TestWrapper>
  );

describe('NeedsAttention', () => {
  it('labels the list with the number of problems', () => {
    useProblems.mockReturnValue({
      data: { problems: [problem, { ...problem, what: 'Disk full' }] },
      isLoading: false,
      error: null,
    });
    renderCard();

    expect(
      screen.getByRole('heading', { level: 2, name: 'Needs attention · 2' })
    ).toBeInTheDocument();
  });

  it('shows no count while loading', () => {
    useProblems.mockReturnValue({
      data: undefined,
      isLoading: true,
      error: null,
    });
    renderCard();

    expect(screen.getByText('Needs attention')).toBeInTheDocument();
  });

  it('shows placeholder rows instead of a spinner while loading', () => {
    useProblems.mockReturnValue({
      data: undefined,
      isLoading: true,
      error: null,
    });
    renderCard();

    expect(screen.getAllByTestId('problem-skeleton')).toHaveLength(3);
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
  });
});

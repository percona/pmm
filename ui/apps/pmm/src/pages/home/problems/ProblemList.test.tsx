import { render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { Problem } from 'types/home.types';
import { ProblemList } from './ProblemList';

const problem: Problem = {
  severity: 'critical',
  service: 'mysql-1',
  node: 'node-1',
  what: 'Replication lag',
  source: 'alert',
  since: '2026-01-01T10:00:00Z',
  url: '/graph/alerting',
};

describe('ProblemList', () => {
  it('shows the row and asks about it', () => {
    const onAsk = vi.fn();
    render(
      <TestWrapper>
        <ProblemList problems={[problem]} onAsk={onAsk} />
      </TestWrapper>
    );

    expect(screen.getByText('mysql-1')).toBeInTheDocument();
    expect(screen.getByText('Replication lag')).toBeInTheDocument();
    expect(screen.getByText('critical')).toBeInTheDocument();
    screen.getByRole('button', { name: 'Ask about this' }).click();
    expect(onAsk).toHaveBeenCalledWith(
      'Investigate: Replication lag on mysql-1'
    );
  });

  it('falls back to the node and hides Ask without onAsk', () => {
    render(
      <TestWrapper>
        <ProblemList problems={[{ ...problem, service: '' }]} />
      </TestWrapper>
    );

    expect(screen.getByText('node-1')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Ask about this' })).toBeNull();
  });
});

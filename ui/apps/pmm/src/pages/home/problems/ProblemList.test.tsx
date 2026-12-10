import { ReactElement } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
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

const renderList = (ui: ReactElement) =>
  render(<TestWrapper>{ui}</TestWrapper>);

describe('ProblemList', () => {
  it('shows the row and asks about it', () => {
    const onAsk = vi.fn();
    renderList(<ProblemList problems={[problem]} onAsk={onAsk} />);

    expect(screen.getByText('mysql-1')).toBeInTheDocument();
    expect(screen.getByText('Replication lag')).toBeInTheDocument();
    expect(screen.getByText('critical')).toBeInTheDocument();
    screen
      .getByRole('button', { name: 'Ask about Replication lag on mysql-1' })
      .click();
    expect(onAsk).toHaveBeenCalledWith(
      'Investigate: Replication lag on mysql-1'
    );
  });

  it('falls back to the node and hides Ask without onAsk', () => {
    renderList(<ProblemList problems={[{ ...problem, service: '' }]} />);

    expect(screen.getByText('node-1')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Ask/ })).toBeNull();
  });

  it('links to PMM when there is a url', () => {
    renderList(<ProblemList problems={[problem]} />);

    expect(
      screen.getByRole('link', {
        name: 'Open Replication lag on mysql-1 in PMM',
      })
    ).toHaveAttribute('href', '/graph/alerting');
  });

  it('has no link without a url', () => {
    renderList(<ProblemList problems={[{ ...problem, url: '' }]} />);

    expect(screen.queryByRole('link', { name: /^Open/ })).toBeNull();
  });

  it('shows the age relative to now with the full date as title', () => {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date('2026-01-01T10:12:00Z'));
    try {
      renderList(<ProblemList problems={[problem]} />);

      expect(screen.getByText('12 min')).toHaveAttribute(
        'title',
        new Date(problem.since).toLocaleString()
      );
    } finally {
      vi.useRealTimers();
    }
  });

  it('keeps the full text of a long problem in the title', () => {
    const what = 'x'.repeat(300);
    renderList(<ProblemList problems={[{ ...problem, what }]} />);

    expect(screen.getByText(what)).toHaveAttribute('title', what);
  });

  it('keeps a long service name on one line with its full text in the title', () => {
    const service = 's'.repeat(200);
    renderList(<ProblemList problems={[{ ...problem, service }]} />);

    expect(screen.getByText(service)).toHaveAttribute('title', service);
  });

  it('collapses rows after the limit and expands them', () => {
    const problems = Array.from({ length: 7 }, (_, i) => ({
      ...problem,
      what: `problem ${i}`,
    }));
    renderList(<ProblemList problems={problems} collapseAfter={5} />);

    expect(screen.getAllByText(/^problem \d$/)).toHaveLength(5);
    fireEvent.click(screen.getByRole('button', { name: 'Show 2 more' }));
    expect(screen.getAllByText(/^problem \d$/)).toHaveLength(7);
    fireEvent.click(screen.getByRole('button', { name: 'Show less' }));
    expect(screen.getAllByText(/^problem \d$/)).toHaveLength(5);
  });

  it('says so when nothing needs attention', () => {
    renderList(<ProblemList problems={[]} />);

    expect(screen.getByText('Nothing needs attention')).toBeInTheDocument();
  });
});

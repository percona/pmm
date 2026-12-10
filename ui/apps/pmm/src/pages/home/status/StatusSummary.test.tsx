import { render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { SERVICES_REPORTING_EXPR, StatusSummary } from './StatusSummary';

const useProblems = vi.fn();
const useInstantQuery = vi.fn();
vi.mock('hooks/api/useHome', () => ({
  useProblems: () => useProblems(),
}));
vi.mock('hooks/api/useMetrics', () => ({
  useInstantQuery: (...args: unknown[]) => useInstantQuery(...args),
}));

const now = new Date('2026-01-01T12:00:00Z');

const problem = (severity: string) => ({
  severity,
  service: 'mysql-1',
  node: 'node-1',
  what: 'Something',
  source: 'alert',
  since: '2026-01-01T10:00:00Z',
  url: '',
});

const renderSummary = () =>
  render(
    <TestWrapper>
      <StatusSummary now={now} />
    </TestWrapper>
  );

const tileOf = (label: string) =>
  screen.getByText(label).closest('[data-testid="status-tile"]');

describe('StatusSummary', () => {
  it('shows the problem counts and the services reporting', () => {
    useProblems.mockReturnValue({
      data: {
        problems: [
          problem('critical'),
          ...Array.from({ length: 5 }, () => problem('warning')),
          problem('notice'),
        ],
      },
      isLoading: false,
      error: null,
    });
    useInstantQuery.mockReturnValue({
      data: [{ labels: {}, value: 6 }],
      isLoading: false,
      error: null,
    });
    renderSummary();

    expect(tileOf('Critical')).toHaveTextContent('1');
    expect(tileOf('Warnings')).toHaveTextContent('5');
    expect(tileOf('Notices')).toHaveTextContent('1');
    expect(tileOf('Services reporting')).toHaveTextContent('6');
    expect(useInstantQuery).toHaveBeenCalledWith(SERVICES_REPORTING_EXPR, now);
  });

  it('shows dashes when nothing could be loaded', () => {
    useProblems.mockReturnValue({
      data: undefined,
      isLoading: false,
      error: new Error('boom'),
    });
    useInstantQuery.mockReturnValue({
      data: [],
      isLoading: false,
      error: null,
    });
    renderSummary();

    expect(screen.getAllByText('—')).toHaveLength(4);
  });
});

import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { getProblems } from 'api/problems';
import type { Problem, Problems } from 'types/problems.types';
import { LocationProbe, wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AssistantProvider, useAssistant } from '../assistantContext';
import { NeedsAttention } from './NeedsAttention';

vi.mock('api/problems');

const getProblemsMock = vi.mocked(getProblems);

const problem = (n: number, fields: Partial<Problem> = {}): Problem => ({
  severity: 'warning',
  source: 'alert',
  what: `Problem ${n}`,
  serviceName: `db${n}`,
  ...fields,
});

const found = (
  problems: Problem[],
  fields: Partial<Problems> = {}
): Problems => ({ problems, total: problems.length, skipped: [], ...fields });

const Asked = () => {
  const { question } = useAssistant();
  return (
    <output data-rules={question?.alertRuleUids}>{question?.prompt}</output>
  );
};

const renderSection = (props: {
  max: number;
  allPath?: string;
  visible?: boolean;
  canAsk?: boolean;
}) =>
  render(
    <TestWrapper>
      {wrapWithQueryProvider(
        <AssistantProvider>
          <NeedsAttention visible {...props} />
          <Asked />
        </AssistantProvider>
      )}
      <LocationProbe />
    </TestWrapper>
  );

describe('NeedsAttention', () => {
  beforeEach(() => getProblemsMock.mockReset());

  it('lists what is wrong and where, with a link into this PMM', async () => {
    getProblemsMock.mockResolvedValue(
      found([
        problem(1, {
          severity: 'critical',
          what: '<img src=x> is down',
          pmmUrl: 'https://other.example/graph/alerting/grafana/u1/view',
        }),
        problem(2, { source: 'health', serviceName: undefined, nodeName: 'n' }),
      ])
    );
    renderSection({ max: 3 });

    const [first, second] = await screen.findAllByRole('listitem');
    expect(first).toHaveTextContent('Critical');
    expect(first).toHaveTextContent('Alert');
    expect(first).toHaveTextContent('<img src=x> is down');
    expect(first).toHaveTextContent('db1');
    expect(second).toHaveTextContent('Health check');
    expect(second).toHaveTextContent('n');
    expect(within(second).queryByRole('link')).not.toBeInTheDocument();
    expect(
      screen.getByRole('region', { name: 'Needs attention (2)' })
    ).toBeInTheDocument();

    fireEvent.click(within(first).getByRole('link'));
    expect(screen.getByTestId('location-probe')).toHaveTextContent(
      '/graph/alerting/grafana/u1/view'
    );
  });

  it.each<[Partial<Problem>, string, string]>([
    [
      { source: 'alert' },
      'Investigate: Problem 1',
      'Investigate the alert "Problem 1" on the service "db1".',
    ],
    [
      { source: 'health' },
      'Ask about: Problem 1',
      'Look into the problem "Problem 1" on the service "db1"',
    ],
  ])('asks the assistant about %j', async (fields, name, prompt) => {
    getProblemsMock.mockResolvedValue(found([problem(1, fields)]));
    renderSection({ max: 3 });

    fireEvent.click(await screen.findByRole('button', { name }));

    expect(screen.getByRole('status')).toHaveTextContent(prompt);
  });

  it('names the rule of the alert that it asks about', async () => {
    getProblemsMock.mockResolvedValue(
      found([
        problem(1, {
          pmmUrl: 'https://pmm.example/graph/alerting/grafana/u1/view',
        }),
      ])
    );
    renderSection({ max: 3 });

    fireEvent.click(
      await screen.findByRole('button', { name: 'Investigate: Problem 1' })
    );

    expect(screen.getByRole('status')).toHaveAttribute('data-rules', 'u1');
  });

  it('shows the rest of the list in place', async () => {
    getProblemsMock.mockResolvedValue(
      found([problem(1), problem(2), problem(3)], { total: 9 })
    );
    renderSection({ max: 2 });

    expect(await screen.findAllByRole('listitem')).toHaveLength(2);
    fireEvent.click(screen.getByRole('button', { name: 'Show all 9' }));

    expect(screen.getAllByRole('listitem')).toHaveLength(3);
    expect(screen.getByText('Showing the first 3 of 9.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Show less' }));
    expect(screen.getAllByRole('listitem')).toHaveLength(2);
  });

  it('links to the page with the whole list', async () => {
    getProblemsMock.mockResolvedValue(found([problem(1), problem(2)]));
    renderSection({ max: 1, allPath: '/assistant' });

    fireEvent.click(await screen.findByRole('link', { name: 'Show all 2' }));

    expect(screen.getByTestId('location-probe')).toHaveTextContent(
      '/assistant'
    );
  });

  it('says when nothing needs attention, and what was not checked', async () => {
    getProblemsMock.mockResolvedValue(
      found([], {
        skipped: [{ source: 'advisor', reason: "your role can't read it" }],
      })
    );
    renderSection({ max: 3 });

    expect(
      screen.getByRole('status', { name: 'Checking what needs attention' })
    ).toBeInTheDocument();
    expect(
      await screen.findByText('Nothing needs attention')
    ).toBeInTheDocument();
    expect(
      screen.getByText("Not checked: Advisors (your role can't read it).")
    ).toBeInTheDocument();
  });

  it('asks PMM Server for nothing while nobody sees it', async () => {
    renderSection({ max: 3, visible: false });
    await act(async () => {});

    expect(getProblemsMock).not.toHaveBeenCalled();
  });

  it('reads the list again only on request, and says when it did', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime('2026-12-30T14:05:00Z');
    getProblemsMock.mockResolvedValueOnce(found([problem(1)]));
    getProblemsMock.mockResolvedValueOnce(found([problem(2)]));
    renderSection({ max: 3 });
    const refresh = await screen.findByRole('button', { name: /^Refresh/ });
    const before = refresh.textContent;
    expect(before).toMatch(/^Updated \d\d:05$/);

    await act(() => vi.advanceTimersByTimeAsync(11 * 60_000));
    expect(getProblemsMock).toHaveBeenCalledOnce();
    fireEvent.click(refresh);

    expect(await screen.findByText('Problem 2')).toBeInTheDocument();
    expect(screen.getByText(/^Updated \d\d:16$/)).toBeInTheDocument();
    vi.useRealTimers();
  });

  it('offers to try again after a failure', async () => {
    getProblemsMock.mockRejectedValueOnce(new Error('internal detail'));
    getProblemsMock.mockResolvedValueOnce(found([problem(1)]));
    renderSection({ max: 3 });

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'PMM could not check what needs attention.'
    );
    expect(screen.queryByText(/internal detail/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));

    expect(await screen.findByText('Problem 1')).toBeInTheDocument();
  });

  it('has no Ask buttons without an assistant', async () => {
    getProblemsMock.mockResolvedValue(found([problem(1)]));
    renderSection({ max: 5, canAsk: false });

    expect(await screen.findByText(/Problem 1/)).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /^Ask/ })
    ).not.toBeInTheDocument();
  });
});

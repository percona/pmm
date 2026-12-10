import { fireEvent, render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { TimeWindow, View } from 'types/home.types';
import { AnswerCard, AnswerCardProps } from './AnswerCard';

vi.mock('hooks/api/useMetrics', () => ({
  useRangeQueries: () => ({ data: [], isLoading: false, error: null }),
  useRangeQuery: () => ({ data: [], isLoading: false, error: null }),
  useInstantQuery: () => ({ data: [], isLoading: false, error: null }),
}));

const to = new Date('2026-01-01T12:00:00Z');
const window_: TimeWindow = { from: new Date(to.getTime() - 3600000), to };

const steps = [
  { tool: 'pmm_inventory', ok: true, summary: 'two services' },
  { tool: 'pmm_query_metrics', ok: true, summary: '' },
  { tool: 'pmm_query_metrics', ok: true, summary: '' },
];

const view: View = {
  title: 'Why it is slow',
  range: '15m',
  blocks: [{ id: 'a', type: 'text', text: 'Hello' }],
};

const renderCard = (props: Partial<AnswerCardProps> = {}) =>
  render(
    <TestWrapper>
      <AnswerCard view={view} window={window_} {...props} />
    </TestWrapper>
  );

describe('AnswerCard', () => {
  it('shows the prompt, the steps and skeletons while running without blocks', () => {
    const { rerender } = renderCard({
      view: null,
      running: true,
      prompt: 'Why is it slow?',
      steps,
    });

    expect(screen.getByText('You asked')).toBeInTheDocument();
    expect(screen.getByText('Why is it slow?')).toBeInTheDocument();
    expect(screen.getByText('Listed the services')).toBeInTheDocument();
    expect(screen.getAllByTestId('block-skeleton')).toHaveLength(2);

    rerender(
      <TestWrapper>
        <AnswerCard
          view={view}
          window={window_}
          running
          prompt="Why is it slow?"
          steps={steps}
        />
      </TestWrapper>
    );
    expect(screen.queryAllByTestId('block-skeleton')).toHaveLength(0);
  });

  it('shows the header of a ready answer', () => {
    const onClearRange = vi.fn();
    renderCard({
      meta: 'written at 20:27',
      steps,
      onClearRange,
      actions: <button>Pin</button>,
    });

    expect(screen.getByText('Why it is slow')).toBeInTheDocument();
    expect(screen.getByText('AI answer')).toBeInTheDocument();
    expect(screen.getByText('Last 15m')).toBeInTheDocument();
    expect(screen.getByText('written at 20:27 · 3 steps')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Pin' })).toBeInTheDocument();
    screen.getByRole('button', { name: 'Clear range' }).click();
    expect(onClearRange).toHaveBeenCalledTimes(1);
    expect(screen.getByText('Hello')).toBeInTheDocument();
  });

  it('toggles the steps of a ready answer', () => {
    renderCard({ steps });

    expect(screen.queryByText('Listed the services')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Show steps' }));
    expect(screen.getByText('Listed the services')).toBeInTheDocument();
  });

  it('has no step count or toggle without steps', () => {
    renderCard({ meta: 'written at 20:27' });

    expect(screen.getByText('written at 20:27')).toBeInTheDocument();
    expect(screen.queryByText(/steps/)).toBeNull();
    expect(screen.queryByRole('button', { name: 'Show steps' })).toBeNull();
  });

  it('shows no step count and no toggle for an empty step list', () => {
    renderCard({ meta: 'written at 20:27', steps: [] });

    expect(screen.getByText('written at 20:27')).toBeInTheDocument();
    expect(screen.queryByText(/steps?$/)).toBeNull();
    expect(screen.queryByRole('button', { name: 'Show steps' })).toBeNull();
  });

  it('shows the steps open when there is no page', () => {
    renderCard({ view: null, prompt: 'Why?', steps });

    expect(screen.getByText('Listed the services')).toBeInTheDocument();
  });

  it('closes the steps when the question changes', () => {
    const { rerender } = renderCard({ prompt: 'one', steps });
    fireEvent.click(screen.getByRole('button', { name: 'Show steps' }));
    expect(screen.getByText('Listed the services')).toBeInTheDocument();

    rerender(
      <TestWrapper>
        <AnswerCard view={view} window={window_} prompt="two" steps={steps} />
      </TestWrapper>
    );

    expect(screen.queryByText('Listed the services')).toBeNull();
    expect(screen.getByRole('button', { name: 'Show steps' })).toBeVisible();
  });

  it('titles the answer with an h3, or the component it is given', () => {
    const { rerender } = renderCard();
    expect(
      screen.getByRole('heading', { level: 3, name: 'Why it is slow' })
    ).toBeInTheDocument();

    rerender(
      <TestWrapper>
        <AnswerCard view={view} window={window_} titleComponent="h1" />
      </TestWrapper>
    );
    expect(
      screen.getByRole('heading', { level: 1, name: 'Why it is slow' })
    ).toBeInTheDocument();
  });

  it('has no range chip when shared', () => {
    renderCard({ shared: true, onClearRange: vi.fn() });

    expect(screen.queryByText('Last 15m')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Clear range' })).toBeNull();
  });

  it('shows the prompt and the error of an answer that failed before a page', () => {
    renderCard({
      view: null,
      running: false,
      prompt: 'Why is it slow?',
      error: 'boom',
    });

    expect(screen.getByText('Why is it slow?')).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('boom');
    expect(screen.queryByTestId('block-skeleton')).toBeNull();
  });

  it('shows the message next to the AutoAwesome icon', () => {
    renderCard({ view: null, message: 'All good' });

    expect(screen.getByText('All good')).toBeInTheDocument();
    expect(screen.getByTestId('AutoAwesomeIcon')).toBeInTheDocument();
  });
});

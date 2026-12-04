import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TestWrapper } from 'utils/testWrapper';
import { Pin, TimeWindow, View } from 'types/home.types';
import { PinnedViewCard } from './PinnedViewCard';

const updatePin = vi.fn();
const deleteView = vi.fn();
const streamAssistant = vi.fn();

vi.mock('api/home', () => ({
  updatePin: (...args: unknown[]) => updatePin(...args),
  deleteView: (...args: unknown[]) => deleteView(...args),
  createShare: vi.fn(),
  listPins: vi.fn(),
}));
vi.mock('api/home.stream', () => ({
  streamAssistant: (...args: unknown[]) => streamAssistant(...args),
}));
vi.mock('../view/ViewRenderer', () => ({
  ViewRenderer: ({
    view,
    onClearRange,
  }: {
    view: View;
    onClearRange?: () => void;
  }) => (
    <div>
      {`rendered ${view.title}`}
      {onClearRange && <button onClick={onClearRange}>clear range</button>}
    </div>
  ),
}));

const to = new Date('2026-01-01T12:00:00Z');
const window_: TimeWindow = { from: new Date(to.getTime() - 3600000), to };

const spec: View = { title: 'Load', blocks: [], range: '15m' };
const pin: Pin = { id: 'p1', spec, updatedAt: '2026-01-01T12:00:00Z' };

const renderCard = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <TestWrapper>
        <PinnedViewCard pin={pin} window={window_} pageRange="1h" />
      </TestWrapper>
    </QueryClientProvider>
  );

describe('PinnedViewCard', () => {
  beforeEach(() => {
    updatePin.mockReset().mockResolvedValue(undefined);
    deleteView.mockReset().mockResolvedValue(undefined);
    streamAssistant.mockReset();
  });

  it('shows the title and its actions', () => {
    renderCard();

    expect(screen.getByText('Load')).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Ask a follow-up' })
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Share' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Unpin' })).toBeInTheDocument();
  });

  it('removes the pinned range with the chip x', async () => {
    renderCard();

    fireEvent.click(screen.getByRole('button', { name: 'clear range' }));

    await waitFor(() => expect(updatePin).toHaveBeenCalledTimes(1));
    expect(updatePin).toHaveBeenCalledWith('p1', { ...spec, range: '' });
  });

  it('unpins the answer', async () => {
    renderCard();

    fireEvent.click(screen.getByRole('button', { name: 'Unpin' }));

    await waitFor(() => expect(deleteView).toHaveBeenCalledTimes(1));
    expect(deleteView).toHaveBeenCalledWith('p1');
  });

  it('opens and cancels the follow-up box', () => {
    renderCard();

    expect(screen.queryByLabelText('Ask a follow-up')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Ask a follow-up' }));
    expect(screen.getByLabelText('Ask a follow-up')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Update pin' })).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));

    expect(screen.queryByLabelText('Ask a follow-up')).not.toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Ask a follow-up' })
    ).toBeInTheDocument();
  });

  it('asks about the pinned view and updates the pin with the new one', async () => {
    const updated: View = { title: 'Load, per node', blocks: [] };
    streamAssistant.mockImplementationOnce(async (_body, onEvent) => {
      onEvent({ type: 'view', view: updated });
      onEvent({ type: 'done', view: updated });
    });
    renderCard();

    fireEvent.click(screen.getByRole('button', { name: 'Ask a follow-up' }));
    fireEvent.change(screen.getByLabelText('Ask a follow-up'), {
      target: { value: 'split by node' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Send' }));

    await waitFor(() => expect(streamAssistant).toHaveBeenCalledTimes(1));
    const body = streamAssistant.mock.calls[0][0];
    expect(body.prompt).toBe('split by node');
    expect(body.range.expr).toBe('1h');
    expect(body.view).toEqual(spec);

    const button = screen.getByRole('button', { name: 'Update pin' });
    await waitFor(() => expect(button).toBeEnabled());
    fireEvent.click(button);

    await waitFor(() => expect(updatePin).toHaveBeenCalledTimes(1));
    expect(updatePin).toHaveBeenCalledWith('p1', updated);
    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: 'Update pin' })
      ).not.toBeInTheDocument()
    );
  });
});

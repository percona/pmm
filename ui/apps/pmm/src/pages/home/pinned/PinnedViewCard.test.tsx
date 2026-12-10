import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TestWrapper } from 'utils/testWrapper';
import { Pin, TimeWindow, View } from 'types/home.types';
import { PinnedViewCard } from './PinnedViewCard';

const updatePin = vi.fn();
const deleteView = vi.fn();
const getAssistantStatus = vi.fn();
const streamAssistant = vi.fn();

vi.mock('api/home', () => ({
  updatePin: (...args: unknown[]) => updatePin(...args),
  deleteView: (...args: unknown[]) => deleteView(...args),
  getAssistantStatus: () => getAssistantStatus(),
  createShare: vi.fn(),
  listPins: vi.fn(),
}));
vi.mock('api/home.stream', () => ({
  streamAssistant: (...args: unknown[]) => streamAssistant(...args),
}));
vi.mock('../view/ViewRenderer', () => ({
  ViewRenderer: ({ view }: { view: View }) => (
    <div>{`rendered ${view.title}`}</div>
  ),
}));

const to = new Date('2026-01-01T12:00:00Z');
const window_: TimeWindow = { from: new Date(to.getTime() - 3600000), to };
const later = new Date('2026-01-01T12:10:00Z');
const refreshWindow = vi.fn(() => later);

const spec: View = {
  title: 'Load',
  writtenAt: '2026-01-01T15:02:00',
  blocks: [{ id: 'b1', type: 'text', text: 'conclusion' }],
  range: '15m',
};
const pin: Pin = { id: 'p1', spec, updatedAt: '2026-01-01T12:00:00Z' };

const renderCard = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <TestWrapper>
        <PinnedViewCard
          pin={pin}
          window={window_}
          pageRange="1h"
          refreshWindow={refreshWindow}
        />
      </TestWrapper>
    </QueryClientProvider>
  );

const openCard = () =>
  fireEvent.click(screen.getByRole('button', { name: 'Open Load' }));

describe('PinnedViewCard', () => {
  beforeEach(() => {
    updatePin.mockReset().mockResolvedValue(undefined);
    deleteView.mockReset().mockResolvedValue(undefined);
    getAssistantStatus.mockReset().mockResolvedValue(true);
    streamAssistant.mockReset();
    refreshWindow.mockClear();
  });

  it('is closed at first: title, range, first sentence and Open', () => {
    renderCard();

    expect(screen.getByText('Load')).toBeInTheDocument();
    expect(screen.getByText('Last 15m')).toBeInTheDocument();
    expect(screen.getByText('conclusion')).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Open Load' })
    ).toBeInTheDocument();
    expect(screen.queryByText('rendered Load')).not.toBeInTheDocument();
  });

  it('titles the closed card with an h3', () => {
    renderCard();

    expect(
      screen.getByRole('heading', { level: 3, name: 'Load' })
    ).toBeInTheDocument();
  });

  it('shows only the title, the range and Open without text or chart', () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <TestWrapper>
          <PinnedViewCard
            pin={{ ...pin, spec: { title: 'Empty', blocks: [] } }}
            window={window_}
            pageRange="1h"
            refreshWindow={refreshWindow}
          />
        </TestWrapper>
      </QueryClientProvider>
    );

    expect(screen.getByText('Empty')).toBeInTheDocument();
    expect(screen.getByText('Home range')).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Open Empty' })
    ).toBeInTheDocument();
  });

  it('opens into the answer card with its actions and closes', async () => {
    renderCard();
    openCard();

    expect(screen.getByText('rendered Load')).toBeInTheDocument();
    expect(screen.getByText('written at 15:02')).toBeInTheDocument();
    expect(
      await screen.findByRole('button', { name: 'Ask a follow-up' })
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Share Load' })
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Unpin Load' })
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Close Load' }));

    expect(screen.queryByText('rendered Load')).not.toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Open Load' })
    ).toBeInTheDocument();
  });

  it('moves focus to the title on Open and back to Open on Close', () => {
    renderCard();
    openCard();

    expect(screen.getByRole('heading', { name: 'Load' })).toHaveFocus();

    fireEvent.click(screen.getByRole('button', { name: 'Close Load' }));

    expect(screen.getByRole('button', { name: 'Open Load' })).toHaveFocus();
  });

  it('echoes the follow-up question in the nested answer', async () => {
    streamAssistant.mockImplementationOnce(async () => {
      await new Promise(() => {});
    });
    renderCard();
    openCard();

    fireEvent.click(
      await screen.findByRole('button', { name: 'Ask a follow-up' })
    );
    fireEvent.change(screen.getByLabelText('Ask a follow-up'), {
      target: { value: 'split by node' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Send' }));

    expect(await screen.findByText('You asked')).toBeVisible();
    expect(screen.getByText('split by node')).toBeVisible();
  });

  it('offers no follow-up without a model', async () => {
    getAssistantStatus.mockResolvedValue(false);
    renderCard();
    openCard();

    await waitFor(() => expect(getAssistantStatus).toHaveBeenCalled());
    expect(
      screen.getByRole('button', { name: 'Unpin Load' })
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Ask a follow-up' })
    ).not.toBeInTheDocument();
  });

  it('removes the pinned range with the chip x', async () => {
    renderCard();
    openCard();

    fireEvent.click(screen.getByRole('button', { name: 'Clear range' }));

    await waitFor(() => expect(updatePin).toHaveBeenCalledTimes(1));
    expect(updatePin).toHaveBeenCalledWith('p1', { ...spec, range: '' });
  });

  it('unpins the answer', async () => {
    renderCard();
    openCard();

    fireEvent.click(screen.getByRole('button', { name: 'Unpin Load' }));

    await waitFor(() => expect(deleteView).toHaveBeenCalledTimes(1));
    expect(deleteView).toHaveBeenCalledWith('p1');
  });

  it('opens and cancels the follow-up box', async () => {
    renderCard();
    openCard();

    expect(screen.queryByLabelText('Ask a follow-up')).not.toBeInTheDocument();
    fireEvent.click(
      await screen.findByRole('button', { name: 'Ask a follow-up' })
    );
    expect(screen.getByLabelText('Ask a follow-up')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Update pin' })).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));

    expect(screen.queryByLabelText('Ask a follow-up')).not.toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Ask a follow-up' })
    ).toBeInTheDocument();
  });

  it('asks about the pinned view and updates the pin with the new one', async () => {
    const updated: View = { ...spec, title: 'Load, per node' };
    streamAssistant.mockImplementationOnce(async (_body, onEvent) => {
      onEvent({ type: 'view', view: updated });
      onEvent({ type: 'done', view: updated });
    });
    renderCard();
    openCard();

    fireEvent.click(
      await screen.findByRole('button', { name: 'Ask a follow-up' })
    );
    fireEvent.change(screen.getByLabelText('Ask a follow-up'), {
      target: { value: 'split by node' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Send' }));

    await waitFor(() => expect(streamAssistant).toHaveBeenCalledTimes(1));
    const body = streamAssistant.mock.calls[0][0];
    expect(body.prompt).toBe('split by node');
    expect(body.range).toEqual({
      expr: '1h',
      from: new Date(later.getTime() - 3600000).toISOString(),
      to: later.toISOString(),
    });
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

  it('cannot update the pin with a stopped answer that has no blocks', async () => {
    streamAssistant.mockImplementationOnce(async (_body, onEvent) => {
      onEvent({ type: 'view', view: { title: 'Load', blocks: [] } });
      await new Promise(() => {});
    });
    renderCard();
    openCard();

    fireEvent.click(
      await screen.findByRole('button', { name: 'Ask a follow-up' })
    );
    fireEvent.change(screen.getByLabelText('Ask a follow-up'), {
      target: { value: 'drop everything' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Send' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Stop' }));

    expect(screen.getByRole('button', { name: 'Update pin' })).toBeDisabled();
    expect(screen.queryByLabelText('Ask a follow-up')).not.toBeInTheDocument();
  });
});

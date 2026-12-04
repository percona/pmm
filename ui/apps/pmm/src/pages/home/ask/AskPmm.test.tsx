import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TestWrapper } from 'utils/testWrapper';
import { TimeWindow } from 'types/home.types';
import { AskPmm, NO_MODEL_TEXT } from './AskPmm';

const getAssistantStatus = vi.fn();
const streamAssistant = vi.fn();

vi.mock('api/home', () => ({
  getAssistantStatus: () => getAssistantStatus(),
  pinView: vi.fn(),
  createShare: vi.fn(),
}));
vi.mock('api/home.stream', () => ({
  streamAssistant: (...args: unknown[]) => streamAssistant(...args),
}));
vi.mock('../view/ViewRenderer', () => ({
  ViewRenderer: ({ view }: { view: { title: string } }) => (
    <div>{`rendered ${view.title}`}</div>
  ),
}));

const to = new Date('2026-01-01T12:00:00Z');
const window_: TimeWindow = { from: new Date(to.getTime() - 3600000), to };

const renderAsk = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <TestWrapper>
        <AskPmm pageRange="1h" window={window_} />
      </TestWrapper>
    </QueryClientProvider>
  );

describe('AskPmm', () => {
  beforeEach(() => {
    getAssistantStatus.mockReset();
    streamAssistant.mockReset();
  });

  it('explains how to get a model when there is none', async () => {
    getAssistantStatus.mockResolvedValue(false);
    renderAsk();

    expect(await screen.findByText(NO_MODEL_TEXT)).toBeInTheDocument();
    expect(screen.queryByLabelText('Ask PMM')).not.toBeInTheDocument();
  });

  it('shows the view, the message and the time it was written', async () => {
    getAssistantStatus.mockResolvedValue(true);
    streamAssistant.mockImplementation(async (_body, onEvent) => {
      onEvent({
        type: 'view',
        view: { title: 'Load', blocks: [], writtenAt: '2026-01-01T15:02:00' },
      });
      onEvent({ type: 'message', text: 'Here it is' });
      onEvent({
        type: 'done',
        view: { title: 'Load', blocks: [], writtenAt: '2026-01-01T15:02:00' },
      });
    });
    renderAsk();

    fireEvent.change(await screen.findByLabelText('Ask PMM'), {
      target: { value: 'show load' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Ask' }));

    expect(await screen.findByText('rendered Load')).toBeInTheDocument();
    expect(screen.getByText('Here it is')).toBeInTheDocument();
    expect(screen.getByText('written at 15:02')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Pin' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Share' })).toBeInTheDocument();
  });

  it('shows the server message when the request fails', async () => {
    getAssistantStatus.mockResolvedValue(true);
    streamAssistant.mockRejectedValue(new Error('MCP is disabled'));
    renderAsk();

    fireEvent.change(await screen.findByLabelText('Ask PMM'), {
      target: { value: 'x' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Ask' }));

    await waitFor(() =>
      expect(screen.getByText('MCP is disabled')).toBeInTheDocument()
    );
  });
});

import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TestWrapper } from 'utils/testWrapper';
import { TimeWindow } from 'types/home.types';
import { AskPmm, AskRequest, NO_MODEL_TEXT } from './AskPmm';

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
  ViewRenderer: ({
    view,
    onClearRange,
  }: {
    view: { title: string; range?: string };
    onClearRange?: () => void;
  }) => (
    <div>
      {`rendered ${view.title}${view.range ? ` last ${view.range}` : ''}`}
      <button onClick={onClearRange}>clear range</button>
    </div>
  ),
}));

const to = new Date('2026-01-01T12:00:00Z');
const window_: TimeWindow = { from: new Date(to.getTime() - 3600000), to };

const makeTree = (request?: AskRequest) => (
  <QueryClientProvider client={client}>
    <TestWrapper>
      <AskPmm pageRange="1h" window={window_} request={request} />
    </TestWrapper>
  </QueryClientProvider>
);

let client: QueryClient;

const renderAsk = (request?: AskRequest) => {
  client = new QueryClient();
  return render(makeTree(request));
};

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

  it('runs a request once the model status says there is a model', async () => {
    let resolveStatus: (v: boolean) => void = () => {};
    getAssistantStatus.mockReturnValue(
      new Promise<boolean>((resolve) => {
        resolveStatus = resolve;
      })
    );
    streamAssistant.mockImplementation(async () => {});
    renderAsk({ id: 1, prompt: 'Investigate: slow on db1' });

    expect(streamAssistant).not.toHaveBeenCalled();

    resolveStatus(true);

    await waitFor(() => expect(streamAssistant).toHaveBeenCalledTimes(1));
    expect(streamAssistant.mock.calls[0][0].prompt).toBe(
      'Investigate: slow on db1'
    );
    expect(streamAssistant.mock.calls[0][0].range.expr).toBe('1h');
  });

  it('ignores a request when there is no model, even after rerenders', async () => {
    getAssistantStatus.mockResolvedValue(false);
    const { rerender } = renderAsk({ id: 1, prompt: 'Investigate: x on y' });

    expect(await screen.findByText(NO_MODEL_TEXT)).toBeInTheDocument();
    rerender(makeTree({ id: 1, prompt: 'Investigate: x on y' }));

    expect(streamAssistant).not.toHaveBeenCalled();
  });

  it('removes the range from the view itself with the chip x', async () => {
    getAssistantStatus.mockResolvedValue(true);
    const ranged = { title: 'Load', blocks: [], range: '15m' };
    streamAssistant.mockImplementationOnce(async (_body, onEvent) => {
      onEvent({ type: 'view', view: ranged });
      onEvent({ type: 'done', view: ranged });
    });
    renderAsk();

    fireEvent.change(await screen.findByLabelText('Ask PMM'), {
      target: { value: 'q' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
    expect(
      await screen.findByText('rendered Load last 15m')
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'clear range' }));
    expect(screen.getByText('rendered Load')).toBeInTheDocument();

    streamAssistant.mockImplementationOnce(async () => {});
    fireEvent.change(screen.getByLabelText('Ask a follow-up'), {
      target: { value: 'more' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Send' }));

    await waitFor(() => expect(streamAssistant).toHaveBeenCalledTimes(2));
    expect(streamAssistant.mock.calls[1][0].view).toEqual({
      title: 'Load',
      blocks: [],
      range: undefined,
    });
  });
});

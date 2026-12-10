import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TestWrapper } from 'utils/testWrapper';
import { StreamEvent, TimeWindow, View } from 'types/home.types';
import { AskPmm, AskRequest, NO_MODEL_TEXT } from './AskPmm';
import { ASK_SUGGESTIONS } from './PromptBox';

const getAssistantStatus = vi.fn();
const streamAssistant = vi.fn();
const pinView = vi.fn();
const updatePin = vi.fn();

vi.mock('api/home', () => ({
  getAssistantStatus: () => getAssistantStatus(),
  pinView: (...args: unknown[]) => pinView(...args),
  updatePin: (...args: unknown[]) => updatePin(...args),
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
const refreshWindow = vi.fn(() => to);

const answer = (title: string, extra: Partial<View> = {}): View => ({
  title,
  blocks: [{ id: 'b1', type: 'text', text: 'conclusion' }],
  ...extra,
});

const answering =
  (v: View) => async (_body: unknown, onEvent: (e: StreamEvent) => void) => {
    onEvent({ type: 'view', view: v });
    onEvent({ type: 'done', view: v });
  };

const makeTree = (request?: AskRequest) => (
  <QueryClientProvider client={client}>
    <TestWrapper>
      <AskPmm
        pageRange="1h"
        window={window_}
        refreshWindow={refreshWindow}
        request={request}
      />
    </TestWrapper>
  </QueryClientProvider>
);

let client: QueryClient;

const renderAsk = (request?: AskRequest) => {
  client = new QueryClient();
  return render(makeTree(request));
};

const askPmm = async (prompt: string) => {
  fireEvent.change(await screen.findByLabelText('Ask PMM'), {
    target: { value: prompt },
  });
  fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
};

const followUp = (prompt: string) => {
  fireEvent.change(screen.getByLabelText('Ask a follow-up'), {
    target: { value: prompt },
  });
  fireEvent.click(screen.getByRole('button', { name: 'Send' }));
};

describe('AskPmm', () => {
  beforeEach(() => {
    getAssistantStatus.mockReset();
    streamAssistant.mockReset();
    pinView.mockReset().mockResolvedValue({ id: 'p1', homeUrl: '/home' });
    updatePin.mockReset().mockResolvedValue(undefined);
    refreshWindow.mockClear();
  });

  it('explains how to get a model when there is none', async () => {
    getAssistantStatus.mockResolvedValue(false);
    renderAsk();

    expect(await screen.findByText(NO_MODEL_TEXT)).toBeInTheDocument();
    expect(screen.queryByLabelText('Ask PMM')).not.toBeInTheDocument();
  });

  it('keeps the card header when there is no model', async () => {
    getAssistantStatus.mockResolvedValue(false);
    renderAsk();

    expect(await screen.findByText(NO_MODEL_TEXT)).toBeVisible();
    expect(screen.getByRole('heading', { name: 'Ask PMM' })).toBeVisible();
    expect(screen.getByText('AI · answers with live data')).toBeVisible();
  });

  it('shows the card header and the suggestions before anything is asked', async () => {
    getAssistantStatus.mockResolvedValue(true);
    renderAsk();

    expect(
      await screen.findByText('AI · answers with live data')
    ).toBeVisible();
    expect(screen.getByRole('heading', { name: 'Ask PMM' })).toBeVisible();
    for (const suggestion of ASK_SUGGESTIONS) {
      expect(screen.getByText(suggestion)).toBeInTheDocument();
    }
  });

  it('asks a suggestion as is', async () => {
    getAssistantStatus.mockResolvedValue(true);
    streamAssistant.mockImplementation(async () => {});
    renderAsk();

    fireEvent.click(await screen.findByText('How are my databases doing?'));

    await waitFor(() => expect(streamAssistant).toHaveBeenCalledTimes(1));
    expect(streamAssistant.mock.calls[0][0].prompt).toBe(
      'How are my databases doing?'
    );
  });

  it('puts the actions in the answer header and the follow-up in its footer', async () => {
    getAssistantStatus.mockResolvedValue(true);
    streamAssistant.mockImplementation(answering(answer('Load')));
    renderAsk();

    await askPmm('show load');

    const heading = await screen.findByRole('heading', { name: 'Load' });
    expect(screen.queryByText(ASK_SUGGESTIONS[0])).toBeNull();
    const card = heading.closest('.MuiPaper-root') as HTMLElement;
    expect(within(card).getByRole('button', { name: 'Pin' })).toBeVisible();
    expect(within(card).getByRole('button', { name: 'Share' })).toBeVisible();
    expect(within(card).getByLabelText('Ask a follow-up')).toBeVisible();
  });

  it('shows the title, the view, the message and the time it was written', async () => {
    getAssistantStatus.mockResolvedValue(true);
    const load = answer('Load', { writtenAt: '2026-01-01T15:02:00' });
    streamAssistant.mockImplementation(async (_body, onEvent) => {
      onEvent({ type: 'view', view: load });
      onEvent({ type: 'message', text: 'Here it is' });
      onEvent({ type: 'done', view: load });
    });
    renderAsk();

    await askPmm('show load');

    expect(await screen.findByText('rendered Load')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Load' })).toBeInTheDocument();
    expect(screen.getByText('Here it is')).toBeInTheDocument();
    expect(screen.getByText(/written at 15:02/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Pin' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Share' })).toBeInTheDocument();
  });

  it('asks over the window the Home moves to when the question is sent', async () => {
    getAssistantStatus.mockResolvedValue(true);
    streamAssistant.mockImplementation(answering(answer('Load')));
    renderAsk();

    await askPmm('show load');

    await waitFor(() => expect(streamAssistant).toHaveBeenCalledTimes(1));
    expect(refreshWindow).toHaveBeenCalledTimes(1);
    expect(streamAssistant.mock.calls[0][0].range).toEqual({
      expr: '1h',
      from: window_.from.toISOString(),
      to: to.toISOString(),
    });
  });

  it('hides the actions on a stopped answer that has no title or blocks', async () => {
    getAssistantStatus.mockResolvedValue(true);
    streamAssistant.mockImplementation(async (_body, onEvent) => {
      onEvent({
        type: 'view',
        view: { title: '', blocks: [{ id: 'b1', type: 'text', text: 'x' }] },
      });
      await new Promise(() => {});
    });
    renderAsk();

    await askPmm('show load');
    expect(await screen.findByText('rendered')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }));

    expect(screen.queryByRole('button', { name: 'Pin' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Share' })).toBeNull();
    expect(screen.queryByLabelText('Ask a follow-up')).toBeNull();
  });

  it('keeps the question, the steps and the suggestions after a stop before any page', async () => {
    getAssistantStatus.mockResolvedValue(true);
    streamAssistant.mockImplementation(async (_body, onEvent) => {
      onEvent({
        type: 'step',
        step: { tool: 'pmm_inventory', ok: true, summary: 'two services' },
      });
      await new Promise(() => {});
    });
    renderAsk();

    await askPmm('show load');
    expect(await screen.findAllByText('Listed the services')).not.toHaveLength(
      0
    );
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }));

    expect(screen.getByText('You asked')).toBeVisible();
    expect(screen.getByText('show load')).toBeVisible();
    expect(screen.getByText('Listed the services')).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Stop' })).toBeNull();
    expect(screen.getByText(ASK_SUGGESTIONS[0])).toBeVisible();
  });

  it('scrolls the card into view when a request arrives', async () => {
    const scrollIntoView = vi.fn();
    Element.prototype.scrollIntoView = scrollIntoView;
    try {
      getAssistantStatus.mockResolvedValue(true);
      streamAssistant.mockImplementation(async () => {});
      renderAsk({ id: 1, prompt: 'Investigate: slow on db1' });

      await waitFor(() => expect(scrollIntoView).toHaveBeenCalledTimes(1));
      expect(scrollIntoView).toHaveBeenCalledWith({
        block: 'start',
        behavior: 'smooth',
      });
      expect(scrollIntoView.mock.contexts[0]).toBe(
        screen
          .getByRole('heading', { name: 'Ask PMM' })
          .closest('.MuiPaper-root')
      );
    } finally {
      // @ts-expect-error jsdom has no scrollIntoView
      delete Element.prototype.scrollIntoView;
    }
  });

  it('updates its pin after a follow-up instead of pinning again', async () => {
    getAssistantStatus.mockResolvedValue(true);
    const first = answer('Load');
    const refined = answer('Load per node');
    streamAssistant
      .mockImplementationOnce(answering(first))
      .mockImplementationOnce(answering(refined));
    renderAsk();

    await askPmm('show load');
    fireEvent.click(await screen.findByRole('button', { name: 'Pin' }));
    expect(
      await screen.findByRole('button', { name: 'Pinned' })
    ).toBeDisabled();
    expect(pinView).toHaveBeenCalledWith(first);

    followUp('per node');
    fireEvent.click(await screen.findByRole('button', { name: 'Update pin' }));

    await waitFor(() => expect(updatePin).toHaveBeenCalledTimes(1));
    expect(updatePin).toHaveBeenCalledWith('p1', refined);
    expect(pinView).toHaveBeenCalledTimes(1);
    expect(
      await screen.findByRole('button', { name: 'Pinned' })
    ).toBeDisabled();
  });

  it('shows the server message when the request fails', async () => {
    getAssistantStatus.mockResolvedValue(true);
    streamAssistant.mockRejectedValue(new Error('MCP is disabled'));
    renderAsk();

    await askPmm('x');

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
    const ranged = answer('Load', { range: '15m' });
    streamAssistant.mockImplementationOnce(answering(ranged));
    renderAsk();

    await askPmm('q');
    expect(await screen.findByText('Last 15m')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Clear range' }));
    expect(screen.queryByText('Last 15m')).toBeNull();

    streamAssistant.mockImplementationOnce(async () => {});
    followUp('more');

    await waitFor(() => expect(streamAssistant).toHaveBeenCalledTimes(2));
    expect(streamAssistant.mock.calls[1][0].view).toEqual({
      ...ranged,
      range: undefined,
    });
  });
});

import { fireEvent, render, screen, within } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { AdreChatPanel } from './AdreChatPanel';
import type { AlertItem } from './AdreAlertsPanel';

const { handleSend, stop, chatOptions, chatState, fromChat } = vi.hoisted(
  () => ({
    handleSend: vi.fn(),
    stop: vi.fn(),
    chatOptions: vi.fn(),
    chatState: {
      allMessages: [] as unknown[],
      conversationId: null as number | null,
      loading: false,
    },
    fromChat: vi.fn(),
  })
);

vi.mock('hooks/api/useAdre', () => ({
  useAdreModels: () => ({ data: [], status: 'success' }),
}));

vi.mock('hooks/api/useInvestigations', () => ({
  useSimilarToIncident: () => ({ data: [] }),
  useCreateInvestigation: () => ({ mutate: vi.fn(), isPending: false }),
  useCreateInvestigationFromChat: () => ({
    mutate: fromChat,
    isPending: false,
  }),
}));

vi.mock('hooks/useAdreChat', () => ({
  formatTimestamp: () => '',
  useAdreChat: (options: unknown) => {
    chatOptions(options);
    return {
      response: '',
      reasoning: '',
      loading: chatState.loading,
      progressSteps: [],
      allMessages: chatState.allMessages,
      settings: undefined,
      chatError: null,
      handleSend,
      stop,
      conversationId: chatState.conversationId,
      conversations: [{ id: 5, title: 'Failed logins' }],
      conversationsLoading: false,
      newChat: vi.fn(),
      deleteConversation: vi.fn(),
      selectConversation: vi.fn(),
      searchHits: [],
      searchLoading: false,
      runSearch: vi.fn(),
      scrollToMessageId: null,
      clearScrollToMessage: vi.fn(),
    };
  },
}));

const answered = [
  { role: 'user', content: 'Why does shop_app fail to log in?' },
  {
    role: 'assistant',
    content: 'Failed logins ran at about 100 a minute.',
    progressSteps: [{ id: '1', toolName: 'pmm_logs_patterns', status: 'done' }],
    usage: { model: 'opus5', totalTokens: 467900, totalCost: 0.511 },
  },
];

const alerts: AlertItem[] = [
  { fingerprint: 'f1', labels: { alertname: 'PMM agent down' } },
];

const renderPanel = (path = '/assistant', panelAlerts: AlertItem[] = []) =>
  render(
    wrapWithQueryProvider(
      <TestWrapper routerProps={{ initialEntries: [path] }}>
        <AdreChatPanel alerts={panelAlerts} />
      </TestWrapper>
    )
  );

// MUI's useMediaQuery reads window.matchMedia, which jsdom lacks.
const setWide = (wide: boolean) =>
  vi.stubGlobal(
    'matchMedia',
    vi.fn((query: string) => ({
      matches: wide,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }))
  );

describe('AdreChatPanel', () => {
  beforeEach(() => {
    chatState.allMessages = [];
    chatState.conversationId = null;
    chatState.loading = false;
    localStorage.clear();
  });
  afterEach(() => vi.unstubAllGlobals());

  it('sets your messages apart as bubbles on the right', () => {
    chatState.allMessages = answered;
    renderPanel();

    const mine = screen.getByRole('article', { name: 'Your message' });
    expect(mine).toHaveTextContent('Why does shop_app fail to log in?');
    expect(mine).toHaveStyle({ alignSelf: 'flex-end' });
    const answer = screen.getByRole('article', { name: 'Assistant answer' });
    expect(answer).toHaveTextContent(
      'Failed logins ran at about 100 a minute.'
    );
    expect(answer).not.toHaveStyle({ alignSelf: 'flex-end' });
  });

  it('stops a running answer and shows how long it has run', () => {
    chatState.loading = true;
    chatState.allMessages = [
      { role: 'user', content: 'Why the lag?', timestamp: Date.now() },
      {
        role: 'assistant',
        content: '',
        timestamp: Date.now(),
        streaming: true,
      },
    ];
    renderPanel();

    expect(screen.getByRole('status')).toHaveTextContent('Thinking… 0:0');
    expect(
      screen.queryByRole('button', { name: 'Send' })
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }));
    expect(stop).toHaveBeenCalledTimes(1);
  });

  it('turns an answered chat into an investigation', () => {
    const { unmount } = renderPanel();
    expect(
      screen.queryByRole('toolbar', { name: 'Chat actions' })
    ).not.toBeInTheDocument();
    unmount();

    chatState.allMessages = answered;
    chatState.conversationId = 5;
    renderPanel();
    const toolbar = screen.getByRole('toolbar', { name: 'Chat actions' });
    expect(toolbar).toHaveTextContent('Failed logins');
    fireEvent.click(
      within(toolbar).getByRole('button', { name: 'Turn into investigation' })
    );
    expect(fromChat).toHaveBeenCalledWith(5, expect.anything());
  });

  it('prefills the question from ?ask= without sending it', () => {
    renderPanel('/assistant?ask=hello');
    expect(screen.getByDisplayValue('hello')).toBeInTheDocument();
    expect(handleSend).not.toHaveBeenCalled();
  });

  it('starts a new chat for a question from another page', () => {
    renderPanel('/assistant?ask=hello');
    expect(chatOptions).toHaveBeenLastCalledWith({ startFresh: true });
  });

  it('reopens the last chat otherwise', () => {
    renderPanel();
    expect(chatOptions).toHaveBeenLastCalledWith({ startFresh: false });
  });

  it('switches mode with a compact toggle that explains each mode', async () => {
    renderPanel();
    const fast = screen.getByRole('button', { name: 'Fast' });
    fireEvent.click(fast);
    expect(fast).toHaveAttribute('aria-pressed', 'true');
    expect(
      screen.getByRole('button', { name: 'Investigation' })
    ).toHaveAttribute('aria-pressed', 'false');
    fireEvent.mouseOver(fast);
    expect(
      await screen.findByText('Quick answers, lighter analysis')
    ).toBeInTheDocument();
  });

  it("puts the latest answer's steps in the side panel and its usage under it", () => {
    setWide(true);
    chatState.allMessages = answered;
    renderPanel('/assistant', alerts);
    const rail = screen.getByRole('complementary', { name: 'Answer details' });
    expect(rail).toHaveTextContent('pmm_logs_patterns');
    expect(rail).toHaveTextContent('PMM agent down');
    expect(rail).not.toHaveTextContent('$0.511');
    expect(screen.getAllByText('pmm_logs_patterns')).toHaveLength(1);
    expect(
      screen.getByText('opus5 · 467.9k tokens · $0.511')
    ).toBeInTheDocument();
  });

  it('collapses the chats and the side panel to the edges and remembers it', () => {
    setWide(true);
    chatState.allMessages = answered;
    const { unmount } = renderPanel('/assistant', alerts);
    fireEvent.click(screen.getByRole('button', { name: 'Collapse chats' }));
    expect(
      screen.queryByRole('navigation', { name: 'Chats' })
    ).not.toBeInTheDocument();
    fireEvent.click(
      screen.getByRole('button', { name: 'Collapse side panel' })
    );
    expect(
      screen.queryByRole('complementary', { name: 'Answer details' })
    ).not.toBeInTheDocument();
    // The steps go back under the answer.
    expect(
      screen.getByRole('button', { name: 'Steps · 1' })
    ).toBeInTheDocument();
    // The strip keeps the alerts in sight.
    expect(
      screen.getByRole('button', {
        name: 'Expand side panel (1 firing alert)',
      })
    ).toBeInTheDocument();

    unmount();
    renderPanel('/assistant', alerts);
    expect(
      screen.queryByRole('navigation', { name: 'Chats' })
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Expand chats' }));
    expect(
      screen.getByRole('navigation', { name: 'Chats' })
    ).toBeInTheDocument();
  });

  it('resizes the chats and the side panel', () => {
    setWide(true);
    renderPanel('/assistant', alerts);
    const chats = screen.getByRole('separator', { name: 'Resize chats' });
    expect(chats).toHaveAttribute('aria-valuenow', '260');
    fireEvent.keyDown(chats, { key: 'ArrowRight' });
    expect(chats).toHaveAttribute('aria-valuenow', '276');
    const side = screen.getByRole('separator', { name: 'Resize side panel' });
    expect(side).toHaveAttribute('aria-valuenow', '340');
    fireEvent.keyDown(side, { key: 'ArrowLeft' });
    expect(side).toHaveAttribute('aria-valuenow', '356');
  });

  it('keeps them with the answer and folds alerts away on narrow screens', () => {
    setWide(false);
    chatState.allMessages = answered;
    renderPanel('/assistant', alerts);
    expect(
      screen.queryByRole('complementary', { name: 'Answer details' })
    ).not.toBeInTheDocument();
    expect(
      screen.getByText('opus5 · 467.9k tokens · $0.511')
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: '1 firing alert' })
    ).toBeInTheDocument();
  });
});

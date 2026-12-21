import { fireEvent, render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { AdreChatWidget } from './AdreChatWidget';

const { stop, clearHistory, chat } = vi.hoisted(() => ({
  stop: vi.fn(),
  clearHistory: vi.fn(),
  chat: {
    loading: false,
    conversationId: 5 as number | null,
    allMessages: [] as unknown[],
  },
}));

vi.mock('hooks/useAdreChat', () => ({
  formatTimestamp: () => '',
  useAdreChat: () => ({
    loading: chat.loading,
    progressSteps: [],
    allMessages: chat.allMessages,
    settings: { enabled: true, url: 'http://holmes:5050' },
    response: '',
    reasoning: '',
    handleSend: vi.fn(),
    stop,
    clearHistory,
    conversationId: chat.conversationId,
    conversations: [{ id: 5, title: 'Replica lag' }],
  }),
}));

vi.mock('contexts/grafana', () => ({
  useGrafana: () => ({ grafanaDocumentTitle: 'MySQL Instance Summary' }),
}));

vi.mock('./AdreChart', () => ({
  default: ({ spec }: { spec: unknown }) => (
    <pre data-testid="chart-spec">{JSON.stringify(spec)}</pre>
  ),
}));

const openWidget = () => {
  render(
    <TestWrapper
      routerProps={{ initialEntries: ['/graph/d/mysql-instance-summary'] }}
    >
      <AdreChatWidget />
    </TestWrapper>
  );
  fireEvent.click(screen.getByRole('button', { name: 'Open Assistant chat' }));
};

describe('AdreChatWidget', () => {
  beforeAll(() => {
    // jsdom has no layout, so no scrollIntoView.
    Element.prototype.scrollIntoView = vi.fn();
  });

  beforeEach(() => {
    vi.clearAllMocks();
    chat.loading = false;
    chat.conversationId = 5;
    chat.allMessages = [];
  });

  it('names the conversation it continues and starts a new one', () => {
    openWidget();
    expect(screen.getByText('Replica lag')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'New conversation' }));
    expect(clearHistory).toHaveBeenCalledTimes(1);
  });

  it('says when there is no conversation yet', () => {
    chat.conversationId = null;
    openWidget();
    expect(screen.getByText('New conversation')).toBeInTheDocument();
  });

  it('stops a running answer instead of sending', () => {
    chat.loading = true;
    chat.allMessages = [
      { role: 'user', content: 'Why the lag?', timestamp: 1 },
      { role: 'assistant', content: '', timestamp: 2, streaming: true },
    ];
    openWidget();
    expect(
      screen.queryByRole('button', { name: 'Send' })
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }));
    expect(stop).toHaveBeenCalledTimes(1);
  });

  it('draws a chart with the attributes it was written with', async () => {
    chat.allMessages = [
      {
        role: 'assistant',
        timestamp: 1,
        content:
          '```chart ds="Metrics" title="QPS by service" from="2026-12-10T17:35:00Z" to="2026-12-10T18:35:00Z" unit=ops\n' +
          'sum by (service_name) (rate(mysql_global_status_queries[1m]))\n```\n',
      },
    ];
    openWidget();
    expect(
      JSON.parse((await screen.findByTestId('chart-spec')).textContent ?? '')
    ).toEqual({
      ds: 'Metrics',
      title: 'QPS by service',
      from: '2026-12-10T17:35:00Z',
      to: '2026-12-10T18:35:00Z',
      unit: 'ops',
      query: 'sum by (service_name) (rate(mysql_global_status_queries[1m]))',
    });
  });
});

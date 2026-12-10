import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TestWrapper } from 'utils/testWrapper';
import { TimeWindow, View } from 'types/home.types';
import { HomePage } from './HomePage';

const drawn: { title: string; window: TimeWindow }[] = [];
const summaryNows: Date[] = [];

const streamAssistant = vi.fn();

vi.mock('api/home.stream', () => ({
  streamAssistant: (...args: unknown[]) => streamAssistant(...args),
}));
vi.mock('api/home', () => ({
  getProblems: () =>
    Promise.resolve({
      problems: [
        {
          severity: 'critical',
          service: 'db1',
          node: 'n1',
          what: 'Replication lag',
          source: 'alert',
          since: '2026-01-01T11:00:00Z',
          url: '',
        },
      ],
      skipped: [],
    }),
  getAssistantStatus: () => Promise.resolve(true),
  listPins: () =>
    Promise.resolve({
      version: 'v',
      views: [
        {
          id: 'p1',
          spec: {
            title: 'Pinned answer',
            blocks: [{ id: 'p', type: 'text', text: 'x' }],
          },
          updatedAt: '2026-01-01T12:00:00Z',
        },
      ],
    }),
  pinView: vi.fn(),
  updatePin: vi.fn(),
  deleteView: vi.fn(),
  createShare: vi.fn(),
}));
vi.mock('./status/StatusSummary', () => ({
  StatusSummary: ({ now }: { now: Date }) => {
    summaryNows.push(now);
    return <div data-testid="status-summary" />;
  },
}));
vi.mock('./view/ViewRenderer', () => ({
  ViewRenderer: ({ view, window }: { view: View; window: TimeWindow }) => {
    drawn.push({ title: view.title, window });
    return <div>view</div>;
  },
}));

const openPinned = async () =>
  fireEvent.click(
    await screen.findByRole('button', { name: 'Open Pinned answer' })
  );

const renderHome = (url: string) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <TestWrapper routerProps={{ initialEntries: [url] }}>
        <HomePage />
      </TestWrapper>
    </QueryClientProvider>
  );

describe('HomePage', () => {
  beforeEach(() => {
    drawn.length = 0;
    summaryNows.length = 0;
    streamAssistant.mockReset();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('shows the sections in order', async () => {
    renderHome('/home');

    const summary = await screen.findByTestId('status-summary');
    const ask = await screen.findByRole('heading', { name: 'Ask PMM' });
    const attention = await screen.findByText('Needs attention · 1');
    const pinned = await screen.findByText('Pinned · 1');
    const follows = (a: HTMLElement, b: HTMLElement) =>
      Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
    expect(follows(summary, ask)).toBe(true);
    expect(follows(ask, attention)).toBe(true);
    expect(follows(attention, pinned)).toBe(true);
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeInTheDocument();
  });

  it('has one h1 and h2s for the sections', async () => {
    renderHome('/home');

    await screen.findByText('Pinned · 1');
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Home');
    const h2s = screen
      .getAllByRole('heading', { level: 2 })
      .map((h) => h.textContent);
    expect(h2s).toEqual(['Ask PMM', 'Needs attention · 1', 'Pinned · 1']);
  });

  it('gives the summary the end of the window and moves it on refresh', async () => {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date('2026-01-01T12:00:00Z'));
    renderHome('/home');
    await screen.findByTestId('status-summary');
    expect(summaryNows.at(-1)).toEqual(new Date('2026-01-01T12:00:00Z'));

    vi.setSystemTime(new Date('2026-01-01T12:10:00Z'));
    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));

    await waitFor(() =>
      expect(summaryNows.at(-1)).toEqual(new Date('2026-01-01T12:10:00Z'))
    );
  });

  it('passes the window of the range in the URL to the blocks', async () => {
    renderHome('/home?range=6h');

    await openPinned();
    await screen.findByText('view');
    const w = drawn[0].window;
    expect(w.to.getTime() - w.from.getTime()).toBe(6 * 3600000);
  });

  it('defaults to one hour', async () => {
    renderHome('/home');

    await openPinned();
    await screen.findByText('view');
    const w = drawn[0].window;
    expect(w.to.getTime() - w.from.getTime()).toBe(3600000);
  });

  it('asks about a problem with the investigate prompt', async () => {
    streamAssistant.mockImplementation(async () => {});
    renderHome('/home?range=6h');

    await screen.findByText('Replication lag');
    fireEvent.click(
      screen.getByRole('button', {
        name: 'Ask about Replication lag on db1',
      })
    );

    await waitFor(() => expect(streamAssistant).toHaveBeenCalledTimes(1));
    const body = streamAssistant.mock.calls[0][0];
    expect(body.prompt).toBe('Investigate: Replication lag on db1');
    expect(body.range.expr).toBe('6h');
  });

  it('draws an answer over the window it was asked over, on a page opened earlier', async () => {
    vi.useFakeTimers({ toFake: ['Date'] });
    const opened = new Date('2026-01-01T12:00:00Z');
    const asked = new Date('2026-01-01T12:30:00Z');
    vi.setSystemTime(opened);
    const answer: View = {
      title: 'Answer',
      blocks: [{ id: 'b1', type: 'text', text: 'x' }],
    };
    streamAssistant.mockImplementation(async (_body, onEvent) => {
      onEvent({ type: 'view', view: answer });
      onEvent({ type: 'done', view: answer });
    });
    renderHome('/home');
    await openPinned();
    await screen.findByText('view');
    expect(drawn[0].window.to).toEqual(opened);

    vi.setSystemTime(asked);
    fireEvent.change(await screen.findByLabelText('Ask PMM'), {
      target: { value: 'show load' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Ask' }));

    await waitFor(() =>
      expect(drawn.some((d) => d.title === 'Answer')).toBe(true)
    );
    const body = streamAssistant.mock.calls[0][0];
    expect(body.range.to).toBe(asked.toISOString());
    const lastWindow = (title: string) =>
      drawn.filter((d) => d.title === title).at(-1)?.window;
    expect(lastWindow('Answer')?.to).toEqual(asked);
    expect(lastWindow('Answer')?.from.toISOString()).toBe(body.range.from);
    expect(lastWindow('Pinned answer')?.to).toEqual(asked);
  });
});

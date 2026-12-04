import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TestWrapper } from 'utils/testWrapper';
import { TimeWindow } from 'types/home.types';
import { HomePage } from './HomePage';

const windows: TimeWindow[] = [];

vi.mock('api/home', () => ({
  getProblems: () => Promise.resolve({ problems: [], skipped: [] }),
  getAssistantStatus: () => Promise.resolve(true),
  listPins: () =>
    Promise.resolve({
      version: 'v',
      views: [
        {
          id: 'p1',
          spec: { title: 'Pinned answer', blocks: [] },
          updatedAt: '2026-01-01T12:00:00Z',
        },
      ],
    }),
  pinView: vi.fn(),
  updatePin: vi.fn(),
  deleteView: vi.fn(),
  createShare: vi.fn(),
}));
vi.mock('./view/ViewRenderer', () => ({
  ViewRenderer: ({ window }: { window: TimeWindow }) => {
    windows.push(window);
    return <div>view</div>;
  },
}));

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
    windows.length = 0;
  });

  it('shows the three sections in order', async () => {
    renderHome('/home');

    const headings = await screen.findAllByRole('heading', { level: 2 });
    expect(headings.map((h) => h.textContent)).toEqual([
      'Needs attention',
      'Pinned',
      'Ask PMM',
    ]);
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeInTheDocument();
  });

  it('passes the window of the range in the URL to the blocks', async () => {
    renderHome('/home?range=6h');

    await screen.findByText('view');
    const w = windows[0];
    expect(w.to.getTime() - w.from.getTime()).toBe(6 * 3600000);
  });

  it('defaults to one hour', async () => {
    renderHome('/home');

    await screen.findByText('view');
    const w = windows[0];
    expect(w.to.getTime() - w.from.getTime()).toBe(3600000);
  });
});

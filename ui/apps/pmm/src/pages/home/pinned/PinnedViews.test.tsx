import { act, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TestWrapper } from 'utils/testWrapper';
import { PinsResponse, TimeWindow } from 'types/home.types';
import { PinnedViews } from './PinnedViews';

const listPins = vi.fn();

vi.mock('api/home', () => ({
  listPins: () => listPins(),
  getAssistantStatus: () => Promise.resolve(true),
  updatePin: vi.fn(),
  deleteView: vi.fn(),
  createShare: vi.fn(),
}));

const to = new Date('2026-01-01T12:00:00Z');
const window_: TimeWindow = { from: new Date(to.getTime() - 3600000), to };

const pins = (...titles: string[]): PinsResponse => ({
  version: 'v',
  views: titles.map((title, i) => ({
    id: `p${i}`,
    spec: { title, blocks: [] },
    updatedAt: '2026-01-01T12:00:00Z',
  })),
});

describe('PinnedViews', () => {
  it('shows the empty state', async () => {
    listPins.mockResolvedValue(pins());
    render(
      <QueryClientProvider client={new QueryClient()}>
        <TestWrapper>
          <PinnedViews
            window={window_}
            pageRange="1h"
            refreshWindow={() => to}
          />
        </TestWrapper>
      </QueryClientProvider>
    );

    expect(
      await screen.findByText('Answers you pin appear here.')
    ).toBeInTheDocument();
    expect(
      screen.getByRole('heading', { level: 2, name: 'Pinned' })
    ).toBeVisible();
  });

  it('shows an answer pinned elsewhere on the next read', async () => {
    const client = new QueryClient();
    listPins.mockResolvedValue(pins('First'));
    render(
      <QueryClientProvider client={client}>
        <TestWrapper>
          <PinnedViews
            window={window_}
            pageRange="1h"
            refreshWindow={() => to}
          />
        </TestWrapper>
      </QueryClientProvider>
    );
    expect(await screen.findByText('First')).toBeInTheDocument();
    expect(
      screen.getByRole('heading', { level: 2, name: 'Pinned · 1' })
    ).toBeInTheDocument();

    listPins.mockResolvedValue(pins('First', 'Second'));
    await act(() => client.invalidateQueries({ queryKey: ['home:pins'] }));

    expect(await screen.findByText('Second')).toBeInTheDocument();
    expect(screen.getByText('First')).toBeInTheDocument();
    expect(screen.getByText('Pinned · 2')).toBeInTheDocument();
  });
});

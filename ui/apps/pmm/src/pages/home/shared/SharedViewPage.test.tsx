import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AxiosError } from 'axios';
import { Route, Routes } from 'react-router-dom';
import { TestWrapper } from 'utils/testWrapper';
import { Share, View } from 'types/home.types';
import { SharedViewPage } from './SharedViewPage';

const getShare = vi.fn();
const pinView = vi.fn();
const deleteView = vi.fn();

vi.mock('api/home', () => ({
  getShare: (...args: unknown[]) => getShare(...args),
  pinView: (...args: unknown[]) => pinView(...args),
  deleteView: (...args: unknown[]) => deleteView(...args),
  listPins: vi.fn(),
}));
vi.mock('../view/ViewRenderer', () => ({
  ViewRenderer: ({
    view,
    shared,
    onEmptyChange,
  }: {
    view: View;
    shared?: boolean;
    onEmptyChange?: (id: string, empty: boolean) => void;
  }) => (
    <div>
      {`rendered ${view.title} shared=${String(shared)}`}
      <button onClick={() => onEmptyChange?.('b1', true)}>report empty</button>
    </div>
  ),
}));

const spec: View = {
  title: 'Load',
  writtenAt: '2026-01-01T11:58:00Z',
  blocks: [{ id: 'b1', type: 'text', text: 'hi' }],
  range: '15m',
};
const share: Share = {
  spec,
  from: '2026-01-01T11:00:00Z',
  to: '2026-01-01T12:00:00Z',
  userLogin: 'ana',
  createdAt: '2026-01-01T12:05:00Z',
  isOwner: false,
};

const notFound = () => {
  const error = new AxiosError('not found');
  error.response = { status: 404 } as AxiosError['response'];
  return error;
};

const renderPage = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <TestWrapper routerProps={{ initialEntries: ['/home/shared/s1'] }}>
        <Routes>
          <Route path="home/shared/:id" element={<SharedViewPage />} />
          <Route path="home" element={<div>native home</div>} />
        </Routes>
      </TestWrapper>
    </QueryClientProvider>
  );

describe('SharedViewPage', () => {
  beforeEach(() => {
    getShare.mockReset().mockResolvedValue(share);
    pinView.mockReset().mockResolvedValue({ id: 'p1', homeUrl: '/home' });
    deleteView.mockReset().mockResolvedValue(undefined);
  });

  it('titles the page with an h1', async () => {
    renderPage();

    expect(
      await screen.findByRole('heading', { level: 1, name: 'Load' })
    ).toBeInTheDocument();
  });

  it('says the link no longer exists on a 404', async () => {
    getShare.mockRejectedValue(notFound());
    renderPage();

    expect(
      await screen.findByText('This link no longer exists.')
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Go to Home' })).toHaveAttribute(
      'href',
      '/home'
    );
  });

  it('shows a generic error for other failures', async () => {
    getShare.mockRejectedValue(new Error('boom'));
    renderPage();

    expect(await screen.findByText('boom')).toBeInTheDocument();
    expect(
      screen.queryByText('This link no longer exists.')
    ).not.toBeInTheDocument();
  });

  it('shows the banner and renders the view as shared', async () => {
    renderPage();

    expect(await screen.findByText(/Shared by ana/)).toBeInTheDocument();
    expect(screen.getByText('rendered Load shared=true')).toBeInTheDocument();
    expect(
      screen.queryByText(/Some blocks show no data for you/)
    ).not.toBeInTheDocument();
  });

  it('says when the answer was written, not when the link was made', async () => {
    renderPage();

    const banner = await screen.findByText(/Shared by ana/);
    expect(banner).toHaveTextContent(
      `written at ${new Date('2026-01-01T11:58:00Z').toLocaleString()}`
    );
    expect(banner).not.toHaveTextContent(
      new Date('2026-01-01T12:05:00Z').toLocaleString()
    );
  });

  it('adds a sentence to the banner when a block is empty', async () => {
    renderPage();

    fireEvent.click(
      await screen.findByRole('button', { name: 'report empty' })
    );

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Some blocks show no data for you. The text was written for ana.'
    );
  });

  it('shows no range chip', async () => {
    renderPage();

    await screen.findByText(/Shared by ana/);
    expect(screen.queryByText('Last 15m')).not.toBeInTheDocument();
    expect(screen.getByText('AI answer')).toBeInTheDocument();
  });

  it('pins the shared spec to the Home and goes there', async () => {
    renderPage();

    fireEvent.click(
      await screen.findByRole('button', { name: 'Pin to my Home' })
    );

    await waitFor(() => expect(pinView).toHaveBeenCalledTimes(1));
    expect(pinView).toHaveBeenCalledWith(spec);
    expect(await screen.findByText('native home')).toBeInTheDocument();
  });

  it('offers Delete link only to the owner', async () => {
    renderPage();
    await screen.findByText(/Shared by ana/);
    expect(
      screen.queryByRole('button', { name: 'Delete link' })
    ).not.toBeInTheDocument();
  });

  it('deletes the link for the owner and goes Home', async () => {
    getShare.mockResolvedValue({ ...share, isOwner: true });
    renderPage();

    fireEvent.click(await screen.findByRole('button', { name: 'Delete link' }));

    await waitFor(() => expect(deleteView).toHaveBeenCalledTimes(1));
    expect(deleteView).toHaveBeenCalledWith('s1');
    expect(await screen.findByText('native home')).toBeInTheDocument();
  });
});

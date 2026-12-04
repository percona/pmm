import { render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TestWrapper } from 'utils/testWrapper';
import { TimeWindow, View } from 'types/home.types';
import { ShareDialog } from './ShareDialog';

const createShare = vi.fn();

vi.mock('api/home', () => ({
  createShare: (...args: unknown[]) => createShare(...args),
}));

const to = new Date('2026-01-01T12:00:00Z');
const pageWindow: TimeWindow = { from: new Date(to.getTime() - 3600000), to };

const renderDialog = (spec: View) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <TestWrapper>
        <ShareDialog spec={spec} window={pageWindow} onClose={vi.fn()} />
      </TestWrapper>
    </QueryClientProvider>
  );

describe('ShareDialog', () => {
  beforeEach(() => {
    createShare
      .mockReset()
      .mockResolvedValue({ id: 's1', url: '/pmm-ui/s/s1' });
  });

  it('shares the page window and shows origin plus url', async () => {
    const spec: View = { title: 'Load', blocks: [] };
    renderDialog(spec);

    await waitFor(() => expect(createShare).toHaveBeenCalledTimes(1));
    expect(createShare).toHaveBeenCalledWith(spec, pageWindow);
    expect(
      await screen.findByText(`${window.location.origin}/pmm-ui/s/s1`)
    ).toBeInTheDocument();
  });

  it('shares the view own range as an absolute window ending at the page end', async () => {
    const spec: View = { title: 'Load', blocks: [], range: '15m' };
    renderDialog(spec);

    await waitFor(() => expect(createShare).toHaveBeenCalledTimes(1));
    const [sentSpec, sentWindow] = createShare.mock.calls[0] as [
      View,
      TimeWindow,
    ];
    expect(sentSpec).toEqual(spec);
    expect(sentWindow.to).toEqual(to);
    expect(sentWindow.to.getTime() - sentWindow.from.getTime()).toBe(
      15 * 60000
    );
  });

  it('shares the page window when the view range is not valid', async () => {
    const spec: View = { title: 'Load', blocks: [], range: '1h30m' };

    expect(() => renderDialog(spec)).not.toThrow();

    await waitFor(() => expect(createShare).toHaveBeenCalledTimes(1));
    expect(createShare).toHaveBeenCalledWith(spec, pageWindow);
  });
});

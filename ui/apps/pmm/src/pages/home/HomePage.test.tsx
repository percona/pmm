import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { listPins } from 'api/assistant';
import { getMetricsDatasourceUid, queryInstant, queryRange } from 'api/metrics';
import { getProblems } from 'api/problems';
import type { Pin } from 'types/assistant.types';
import {
  LocationProbe,
  wrapWithQueryProvider,
  wrapWithSettings,
} from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AssistantProvider } from 'webmcp/assistant/assistantContext';
import { HomePage } from './HomePage';

const assistant = vi.hoisted(() => ({ available: true }));
vi.mock('api/assistant');
vi.mock('api/metrics');
vi.mock('api/problems');
vi.mock('webmcp/assistant/useAssistantAvailable', () => ({
  useAssistantAvailable: () => assistant.available,
}));

const NOW = new Date('2026-12-30T14:20:00Z');
const END = NOW.getTime() / 1000;
const pin: Pin = {
  pinId: 'p1',
  title: 'Uptime',
  block: JSON.stringify({
    type: 'stat',
    title: 'Uptime',
    query: 'uptime',
    period_from: 'now-2h',
  }),
  createdAt: NOW.toISOString(),
};

const renderPage = (path = '/home') =>
  render(
    <TestWrapper routerProps={{ initialEntries: [path] }}>
      {wrapWithQueryProvider(
        wrapWithSettings(
          <AssistantProvider>
            <HomePage />
          </AssistantProvider>,
          {
            settings: { mcpEnabled: true },
            frontend: { datasources: { Metrics: { uid: 'uid1' } } },
          }
        )
      )}
      <LocationProbe />
    </TestWrapper>
  );

const location = () => screen.getByTestId('location-probe').textContent;
const uptime = () => screen.findByRole('group', { name: 'Uptime' });
// The times that the data on the page was read for.
const ends = () => [
  ...new Set(vi.mocked(queryInstant).mock.calls.map(([, , time]) => time)),
];

beforeEach(() => {
  vi.useFakeTimers({ now: NOW, toFake: ['Date'] });
  assistant.available = true;
  vi.mocked(listPins).mockReset().mockResolvedValue([pin]);
  vi.mocked(getMetricsDatasourceUid).mockReset().mockResolvedValue('uid1');
  vi.mocked(queryRange).mockReset().mockResolvedValue([]);
  vi.mocked(queryInstant)
    .mockReset()
    .mockResolvedValue([{ labels: {}, value: 42 }]);
  vi.mocked(getProblems)
    .mockReset()
    .mockResolvedValue({
      problems: [
        { severity: 'critical', source: 'alert', what: 'MySQL is down' },
      ],
      total: 1,
      skipped: [],
    });
});
afterEach(() => vi.useRealTimers());

describe('HomePage', () => {
  it('shows the status, the Ask box, what needs attention and the pins', async () => {
    renderPage();

    await waitFor(() =>
      expect(
        screen.getByRole('group', { name: 'Critical and errors' })
      ).toHaveTextContent('1')
    );
    expect(
      screen.getByRole('textbox', { name: 'Ask a question' })
    ).toBeInTheDocument();
    expect(await screen.findByText(/MySQL is down/)).toBeInTheDocument();
    await waitFor(async () =>
      expect(await uptime()).toHaveTextContent('Last 2 hours, until 14:20')
    );
    expect(ends()).toEqual([END]);
    expect(
      screen.getByRole('link', { name: 'Open the Home dashboard' })
    ).toHaveAttribute('href', '/graph/d/pmm-home');
  });

  it('keeps the chosen range in the address', async () => {
    renderPage('/home?tab=x');
    await uptime();
    expect(screen.getByRole('button', { name: 'As saved' })).toHaveAttribute(
      'aria-pressed',
      'true'
    );

    fireEvent.click(screen.getByRole('button', { name: 'Last 15 minutes' }));

    expect(location()).toBe('/home?tab=x&range=15m');
    await waitFor(async () =>
      expect(await uptime()).toHaveTextContent('Last 15 minutes, until 14:20')
    );
    // What needs attention doesn't depend on it.
    expect(getProblems).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole('button', { name: 'As saved' }));

    expect(location()).toBe('/home?tab=x');
    await waitFor(async () =>
      expect(await uptime()).toHaveTextContent('Last 2 hours, until 14:20')
    );
  });

  it.each([
    ['/home?range=24h', 'Last 24 hours', 'Last 1 day, until 14:20'],
    ['/home?range=99y', 'As saved', 'Last 2 hours, until 14:20'],
  ])('opens %s on its range', async (path, button, period) => {
    renderPage(path);

    await waitFor(async () => expect(await uptime()).toHaveTextContent(period));
    expect(screen.getByRole('button', { name: button })).toHaveAttribute(
      'aria-pressed',
      'true'
    );
  });

  it('reads everything again over one end', async () => {
    renderPage();
    await screen.findByText(/MySQL is down/);
    await waitFor(async () => expect(await uptime()).toHaveTextContent('42'));
    vi.mocked(queryInstant).mockClear();
    vi.setSystemTime(NOW.getTime() + 120_000);

    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));

    await waitFor(async () =>
      expect(await uptime()).toHaveTextContent('Last 2 hours, until 14:22')
    );
    expect(ends()).toEqual([END + 120]);
    expect(getProblems).toHaveBeenCalledTimes(2);
    expect(listPins).toHaveBeenCalledTimes(2);
  });

  it('works without the assistant, and offers nothing to ask', async () => {
    assistant.available = false;
    renderPage();

    expect(await screen.findByText(/MySQL is down/)).toBeInTheDocument();
    expect(await uptime()).toBeInTheDocument();
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /^Ask/ })
    ).not.toBeInTheDocument();
  });
});

import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { getUsage } from 'api/assistant';
import type { AssistantUsage, TokenUsage } from 'types/assistant.types';
import type { User } from 'types/user.types';
import { TEST_USER_ADMIN, TEST_USER_EDITOR } from 'utils/testStubs';
import { LocationProbe, wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AssistantUsagePage } from './AssistantUsagePage';

vi.mock('api/assistant');

const get = vi.mocked(getUsage);

const usage = (values: Partial<TokenUsage>): TokenUsage => ({
  requests: 1,
  requestsWithoutCost: 0,
  inputTokens: 0,
  cachedTokens: 0,
  outputTokens: 0,
  ...values,
});

const USAGE: AssistantUsage = {
  total: usage({
    requests: 1240,
    requestsWithoutCost: 12,
    inputTokens: 2_000_000,
    cachedTokens: 1_500_000,
    outputTokens: 40_000,
    cost: 3.456,
  }),
  byUser: [
    {
      userId: 0,
      login: '',
      usage: usage({ inputTokens: 1_500_000, requestsWithoutCost: 1 }),
    },
    {
      userId: 2,
      login: 'jane',
      usage: usage({
        requests: 9,
        requestsWithoutCost: 3,
        inputTokens: 500_000,
        cachedTokens: 1000,
        outputTokens: 40_000,
        cost: 0.0042,
      }),
    },
    { userId: 3, login: 'sam', usage: usage({ outputTokens: 1, cost: 1 }) },
  ],
  byModel: [{ model: 'vendor/model', usage: usage({ inputTokens: 2 }) }],
  byDay: [{ day: '2026-12-30', usage: usage({ inputTokens: 2 }) }],
};

const renderPage = (query = '', user: User = TEST_USER_ADMIN) =>
  render(
    <TestWrapper
      userContext={{ isLoading: false, user }}
      routerProps={{ initialEntries: [`/assistant/usage${query}`] }}
    >
      {wrapWithQueryProvider(<AssistantUsagePage />)}
      <LocationProbe />
    </TestWrapper>
  );

const table = (name: string) => within(screen.getByRole('region', { name }));
const cells = (row: HTMLElement) =>
  within(row)
    .getAllByRole('cell')
    .map(({ textContent }) => textContent);
const rowsOf = async (name: string, first: string) => {
  await screen.findByRole('cell', { name: first });
  return table(name).getAllByRole('row').slice(1).map(cells);
};

beforeEach(() => {
  localStorage.clear();
  vi.useFakeTimers({ toFake: ['Date'], now: Date.parse('2026-12-30T14:00Z') });
  get.mockReset().mockResolvedValue(USAGE);
});

afterEach(() => vi.useRealTimers());

describe('AssistantUsagePage', () => {
  it('shows the totals, and for how many requests the cost is unknown', async () => {
    renderPage();

    const totals = within(await screen.findByRole('region', { name: 'Total' }));
    await totals.findByText('2.04M');
    expect(totals.getByRole('group', { name: 'Tokens' })).toHaveTextContent(
      '2.04M'
    );
    expect(totals.getByRole('group', { name: 'Requests' })).toHaveTextContent(
      '1,240'
    );
    expect(totals.getByRole('group', { name: 'Cost' })).toHaveTextContent(
      '$3.46'
    );
    expect(
      totals.getByText(
        "Input: 2,000,000 tokens, 1,500,000 of them from the provider's cache. Output: 40,000 tokens. Cost unknown for 12 requests."
      )
    ).toBeInTheDocument();
    expect(
      screen.getByRole('group', { name: 'Tokens per day' })
    ).toBeInTheDocument();
  });

  it('lists the users and the models, the most tokens first', async () => {
    renderPage();

    expect(await rowsOf('By user', 'jane')).toEqual([
      ['Service accounts', '1,500,000', '1,500,000', '0', '0', '1', 'Unknown'],
      [
        'jane',
        '540,000',
        '500,000',
        '1,000',
        '40,000',
        '9',
        '$0.0042Unknown for 3',
      ],
      ['sam', '1', '0', '0', '1', '1', '$1.00'],
    ]);
    expect(await rowsOf('By model', 'vendor/model')).toEqual([
      ['vendor/model', '2', '2', '0', '0', '1', 'Unknown'],
    ]);
  });

  it('sorts one table without the other, by the address', async () => {
    renderPage('?users.sort=cost:desc');

    const rows = await rowsOf('By user', 'jane');
    expect(rows.map(([name]) => name)).toEqual([
      'sam',
      'jane',
      'Service accounts',
    ]);
    expect(
      table('By model').getByRole('columnheader', { name: /Tokens/ })
    ).toHaveAttribute('aria-sort', 'descending');
  });

  it('asks for another range, and keeps it in the address', async () => {
    renderPage();
    await rowsOf('By user', 'jane');
    expect(get.mock.lastCall?.[0]).toEqual({
      from: '2026-12-01',
      to: '2026-12-30',
    });
    expect(
      screen.getByRole('button', { name: 'Last 30 days' })
    ).toHaveAttribute('aria-pressed', 'true');

    fireEvent.click(screen.getByRole('button', { name: 'Last 7 days' }));

    await waitFor(() =>
      expect(get.mock.lastCall?.[0]).toEqual({
        from: '2026-12-24',
        to: '2026-12-30',
      })
    );
    expect(screen.getByTestId('location-probe')).toHaveTextContent(
      '/assistant/usage?days=7'
    );
  });

  it('takes the range from the address', async () => {
    renderPage('?days=90');

    await waitFor(() =>
      expect(get.mock.lastCall?.[0]).toEqual({
        from: '2026-10-02',
        to: '2026-12-30',
      })
    );
  });

  it('says when nobody asked anything', async () => {
    get.mockResolvedValue({
      total: usage({ requests: 0 }),
      byUser: [],
      byModel: [],
      byDay: [],
    });
    renderPage();

    expect(
      await screen.findByText('No questions in these days')
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Last 90 days' })
    ).toBeInTheDocument();
  });

  it('says when it can not be loaded, and tries again', async () => {
    get.mockRejectedValueOnce(new Error('failed'));
    renderPage();
    expect(
      await screen.findByText('PMM could not load the usage.')
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));

    await rowsOf('By user', 'jane');
  });

  it('is only for administrators', () => {
    renderPage('', TEST_USER_EDITOR);

    expect(screen.getByTestId('unauthorized')).toBeInTheDocument();
    expect(get).not.toHaveBeenCalled();
  });
});

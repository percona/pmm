import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { enqueueSnackbar } from 'notistack';
import type { ComponentProps } from 'react';
import { Route, Routes } from 'react-router-dom';
import { TEST_USER_ADMIN, TEST_USER_VIEWER } from 'utils/testStubs';
import {
  LocationProbe,
  wrapWithQueryProvider,
  wrapWithSettings,
} from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createPin, deletePin, listPins } from 'api/assistant';
import { BlockCard } from './BlockCard';
import type { BlockSnapshot } from './blocks.types';
import {
  bars,
  LONG_QUERY,
  NOW,
  problems,
  query,
  stat,
  timeseries,
  topQueries,
} from './testSnapshots';

vi.mock('api/assistant');
vi.mock('notistack', () => ({ enqueueSnackbar: vi.fn() }));
const assistant = vi.hoisted(() => ({ available: true }));
vi.mock('../useAssistantAvailable', () => ({
  useAssistantAvailable: () => assistant.available,
}));

const renderCard = (
  snapshot: BlockSnapshot,
  user = TEST_USER_ADMIN,
  props: Partial<ComponentProps<typeof BlockCard>> = {}
) =>
  render(
    <TestWrapper
      userContext={{
        isLoading: false,
        user: {
          ...user,
          preferences: { timezone: 'UTC', ...user.preferences },
        },
      }}
    >
      {wrapWithQueryProvider(
        wrapWithSettings(
          <Routes>
            <Route
              path="*"
              element={
                <>
                  <BlockCard snapshot={snapshot} {...props} />
                  <LocationProbe />
                </>
              }
            />
          </Routes>,
          { frontend: { datasources: { Metrics: { uid: 'uid1' } } } }
        )
      )}
    </TestWrapper>
  );

beforeEach(() => {
  vi.useFakeTimers({ now: NOW, toFake: ['Date'] });
  vi.mocked(listPins).mockReset().mockResolvedValue([]);
  vi.mocked(createPin).mockReset().mockResolvedValue();
  vi.mocked(deletePin).mockReset().mockResolvedValue();
});

afterEach(() => {
  assistant.available = true;
  vi.useRealTimers();
});

describe('BlockCard', () => {
  it('shows its title and the period of its data', () => {
    renderCard(stat);

    expect(screen.getByRole('group', { name: 'The title' })).toHaveTextContent(
      'Last 6 hours, until 14:05'
    );
  });

  // The text of each row of the table that is the legend of the chart.
  const seriesRows = () =>
    within(screen.getByRole('table', { name: 'Series of the chart' }))
      .getAllByRole<HTMLTableRowElement>('row')
      .map(({ cells }) => [...cells].map((cell) => cell.textContent));

  it('draws a chart with the numbers of each series, the threshold and the series left out', () => {
    const { container } = renderCard(timeseries);

    expect(container.querySelectorAll('.MuiLineChart-line')).toHaveLength(2);
    expect(seriesRows()).toEqual([
      ['Series', 'Min', 'Avg', 'Max', 'Last'],
      ['<b>db1</b>', '1 ops/s', '1.5 ops/s', '2 ops/s', '2 ops/s'],
      ['db2', '3 ops/s', '3.5 ops/s', '4 ops/s', '4 ops/s'],
    ]);
    expect(
      screen.getByText('Dashed line: Limit, 3 ops/s.')
    ).toBeInTheDocument();
    expect(
      screen.getByText('Showing the 2 highest of 18 series.')
    ).toBeInTheDocument();
    expect(screen.queryByText(/changed at/i)).not.toBeInTheDocument();
  });

  const steps = (names: string[]): BlockSnapshot<'timeseries'> => ({
    ...timeseries,
    data: {
      ...timeseries.data,
      series: names.map((name) => ({
        name,
        points: Array.from({ length: 20 }, (_, i) => [
          Date.parse('2026-12-30T13:55:00Z') / 1000 + i * 60,
          i < 10 ? 5 : 12,
        ]),
      })),
    },
  });

  it('says when the level of a series changed, in the time zone of the user', () => {
    renderCard(steps(['db1']), {
      ...TEST_USER_ADMIN,
      preferences: { ...TEST_USER_ADMIN.preferences, timezone: 'Asia/Tokyo' },
    });

    expect(
      screen.getByText('Changed at 23:05: 5 ops/s to 12 ops/s')
    ).toBeInTheDocument();
  });

  it('names the series that changed when there are several', () => {
    renderCard(steps(['db1', 'db2']));

    for (const name of ['db1', 'db2']) {
      expect(
        screen.getByText(`${name} changed at 14:05: 5 ops/s to 12 ops/s`)
      ).toBeInTheDocument();
    }
  });

  it.each([
    [16, 'Dashed line: Limit, 16 ops/s.', 1],
    [1000, 'Limit: 1k ops/s, far above this chart.', 0],
  ])(
    'keeps a threshold of %d off the chart when it would flatten the lines',
    (value, note, lines) => {
      const { container } = renderCard({
        ...timeseries,
        data: { ...timeseries.data, threshold: { value, label: 'Limit' } },
      });

      expect(screen.getByText(note)).toBeInTheDocument();
      expect(
        container.querySelectorAll('.MuiChartsReferenceLine-root')
      ).toHaveLength(lines);
    }
  );

  it('shows one value with its trend', () => {
    renderCard(stat);

    expect(
      screen.getByRole('group', { name: 'Latest value' })
    ).toHaveTextContent('51.5%');
    expect(
      screen.getByRole('group', { name: /^Latest 51.5%/ })
    ).toBeInTheDocument();
  });

  it('shows one bar per label, a zero as 0', () => {
    renderCard(bars);

    expect(screen.getAllByRole('term').map((term) => term.textContent)).toEqual(
      ['select', 'commit']
    );
    expect(screen.getByText('145')).toBeInTheDocument();
    expect(screen.queryByText('No data')).not.toBeInTheDocument();
    expect(screen.getByText('Showing the 2 highest of 7.')).toBeInTheDocument();
  });

  it('lists queries as text that links to Query Analytics', () => {
    const { container } = renderCard(topQueries);

    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByRole('link', { name: LONG_QUERY })).toHaveAttribute(
      'href',
      '/graph/d/pmm-qan/pmm-query-analytics?from=1798617900000&to=1798639500000&var-service_name=db1&filter_by=Q1&query_selected=true'
    );
    expect(screen.getByRole('link', { name: 'Q2' })).toBeInTheDocument();
    expect(
      screen.getByText('Load 0.5 · avg 2.27 s · 1.2k calls')
    ).toBeInTheDocument();
    expect(screen.getByText('Showing 2 of 131 queries.')).toBeInTheDocument();
  });

  it('shows the numbers that Query Analytics has for a query', () => {
    renderCard(query);

    expect(screen.getByText(LONG_QUERY)).toBeInTheDocument();
    expect(screen.getAllByRole('term').map((term) => term.textContent)).toEqual(
      ['Average latency', 'Calls', 'Load', 'Rows sent per call']
    );
    expect(
      screen.getAllByRole('definition').map((value) => value.textContent)
    ).toEqual(['2.27 s', '1.2k', '0.5', '3']);
  });

  it('lists problems with a button to ask, except in the enlarged view', async () => {
    renderCard(problems);

    const card = screen.getByRole('group', { name: 'The title' });
    expect(card).toHaveTextContent('At 14:05');
    expect(card).toHaveTextContent('Down');
    expect(card).toHaveTextContent('Showing the first 1 of 4.');
    expect(card).toHaveTextContent('Not checked: Query Analytics (it failed).');
    expect(
      within(card).getByRole('button', { name: 'Investigate: Down' })
    ).toBeInTheDocument();
    expect(
      within(card).getByRole('link', { name: 'Open the full list' })
    ).toHaveAttribute('href', '/home');

    fireEvent.click(screen.getByRole('button', { name: 'Enlarge' }));

    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('Down');
    expect(
      within(dialog).queryByRole('button', { name: 'Investigate: Down' })
    ).not.toBeInTheDocument();
  });

  it('offers no question about a problem while the assistant is off', () => {
    assistant.available = false;
    renderCard(problems);

    expect(screen.getByRole('group')).toHaveTextContent('Down');
    expect(
      screen.queryByRole('button', { name: 'Investigate: Down' })
    ).not.toBeInTheDocument();
  });

  it('keeps the title and the actions of a block that can not be drawn', () => {
    // React logs what a boundary catches.
    vi.spyOn(console, 'error').mockImplementation(() => {});
    renderCard({ ...bars, data: null } as unknown as BlockSnapshot, undefined, {
      actions: <button>Remove</button>,
    });

    const card = screen.getByRole('group', { name: 'The title' });
    expect(card).toHaveTextContent('PMM could not show this item.');
    expect(
      within(card).getByRole('button', { name: 'Remove' })
    ).toBeInTheDocument();
  });

  it('cuts long query text, and shows all of it when enlarged', async () => {
    renderCard(query);
    expect(screen.getByText(LONG_QUERY)).toHaveStyle({ overflow: 'hidden' });

    fireEvent.click(screen.getByRole('button', { name: 'Enlarge' }));

    const dialog = await screen.findByRole('dialog', { name: 'The title' });
    expect(within(dialog).getByText(LONG_QUERY)).not.toHaveStyle({
      overflow: 'hidden',
    });
    expect(dialog).toHaveTextContent('Last 6 hours, until 14:05');

    fireEvent.click(within(dialog).getByRole('button', { name: 'close' }));
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    );
  });

  it('opens a link in this tab and closes the enlarged view', async () => {
    renderCard(topQueries);
    fireEvent.click(screen.getByRole('button', { name: 'Enlarge' }));
    const dialog = await screen.findByRole('dialog');

    fireEvent.click(within(dialog).getByRole('link', { name: 'Q2' }));

    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    );
    expect(screen.getByTestId('location-probe')).toHaveTextContent(
      'filter_by=Q2'
    );
  });

  it.each([
    [timeseries, 'rate(x[5m])', false],
    [stat, 'up', false],
    [bars, 'topk(5, x)', true],
  ])(
    'opens the query of a $type block in Explore',
    (snapshot, expr, instant) => {
      renderCard(snapshot);

      const href = screen
        .getByRole('link', { name: 'Open in Explore' })
        .getAttribute('href');
      const panes = new URL(href ?? '', 'http://pmm.test').searchParams.get(
        'panes'
      );
      expect(JSON.parse(panes ?? '').a).toMatchObject({
        datasource: 'uid1',
        queries: [{ expr, instant }],
        range: { from: '1798617900000', to: '1798639500000' },
      });
    }
  );

  it('leaves out the Explore link for a Viewer, who has no access to it', () => {
    renderCard(timeseries, TEST_USER_VIEWER);

    expect(screen.queryByRole('link')).not.toBeInTheDocument();
  });

  it.each([
    [topQueries, 'filter_by', null],
    [query, 'filter_by', 'Q1'],
  ])(
    'opens a $type block in Query Analytics for a Viewer',
    (snapshot, param, value) => {
      renderCard(snapshot, TEST_USER_VIEWER);

      const href = screen
        .getByRole('link', { name: 'Open in Query Analytics' })
        .getAttribute('href');
      expect(
        new URL(href ?? '', 'http://pmm.test').searchParams.get(param)
      ).toBe(value);
    }
  );

  it('pins what it shows without its data, and takes the pin away again', async () => {
    renderCard(topQueries, TEST_USER_VIEWER);

    fireEvent.click(screen.getByRole('button', { name: 'Pin to Home' }));

    await waitFor(() => expect(createPin).toHaveBeenCalledOnce());
    const [{ title, block }] = vi.mocked(createPin).mock.calls[0];
    expect(title).toBe('The title');
    expect(JSON.parse(block)).toEqual({
      type: 'top_queries',
      title: 'The title',
      service_name: 'db1',
      order_by: 'latency',
      limit: 10,
      period_from: 'now-21600s',
    });

    await waitFor(() =>
      expect(enqueueSnackbar).toHaveBeenCalledWith('Pinned to Home', {
        variant: 'success',
      })
    );

    vi.mocked(listPins).mockResolvedValue([
      { pinId: 'p1', title: 'Renamed', block, createdAt: '' },
    ]);
    // The list is read again after a change.
    cleanup();
    renderCard(topQueries, TEST_USER_VIEWER);
    fireEvent.click(
      await screen.findByRole('button', { name: 'Remove the pin' })
    );

    await waitFor(() =>
      expect(vi.mocked(deletePin).mock.calls[0]?.[0]).toBe('p1')
    );
    expect(createPin).toHaveBeenCalledOnce();
  });

  it('offers no pin for a list of problems, or next to other actions', () => {
    renderCard(problems);
    renderCard(stat, TEST_USER_ADMIN, {
      actions: <button>Other</button>,
      note: 'Data as of 14:05',
    });

    expect(
      screen.queryByRole('button', { name: /pin/i })
    ).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Other' })).toBeInTheDocument();
    expect(screen.getByText('Data as of 14:05')).toBeInTheDocument();
  });
});

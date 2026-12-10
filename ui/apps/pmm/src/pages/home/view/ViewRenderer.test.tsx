import { render, screen, waitFor } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { Block, TimeWindow, View } from 'types/home.types';
import { ViewRenderer } from './ViewRenderer';

const rangeQueries = vi.fn();
const instantQuery = vi.fn();
const topQueries = vi.fn();
const queryDetail = vi.fn();
const problems = vi.fn();

vi.mock('hooks/api/useMetrics', () => ({
  useRangeQueries: (...args: unknown[]) => rangeQueries(...args),
  useRangeQuery: (...args: unknown[]) => rangeQueries(...args),
  useInstantQuery: (...args: unknown[]) => instantQuery(...args),
}));
vi.mock('hooks/api/useQan', () => ({
  useTopQueries: (...args: unknown[]) => topQueries(...args),
  useQueryDetail: (...args: unknown[]) => queryDetail(...args),
}));
vi.mock('hooks/api/useHome', () => ({
  useProblems: (...args: unknown[]) => problems(...args),
}));

const to = new Date('2026-01-01T12:00:00Z');
const window_: TimeWindow = { from: new Date(to.getTime() - 3600000), to };

const series = {
  data: [
    {
      labels: { instance: 'db1' },
      points: [
        { time: new Date(to.getTime() - 60000), value: 1 },
        { time: to, value: 2 },
      ],
    },
  ],
  isLoading: false,
  error: null,
};

const ok = (data: unknown) => ({ data, isLoading: false, error: null });

const renderView = (view: View, props = {}) =>
  render(
    <TestWrapper>
      <ViewRenderer view={view} window={window_} {...props} />
    </TestWrapper>
  );

beforeEach(() => {
  vi.clearAllMocks();
  rangeQueries.mockImplementation((exprs: unknown) =>
    Array.isArray(exprs) ? exprs.map(() => series) : series
  );
  instantQuery.mockReturnValue(
    ok([{ labels: { instance: 'db1' }, value: 42 }])
  );
  topQueries.mockReturnValue(
    ok([
      {
        queryid: 'q1',
        fingerprint: 'SELECT 1',
        database: 'd',
        load: 1.5,
        qps: 1,
        numQueries: 10,
        avgLatency: 0.2,
      },
    ])
  );
  queryDetail.mockReturnValue(
    ok({
      fingerprint: 'SELECT * FROM t',
      avgLatency: 0.5,
      count: 7,
      load: 1,
      example: 'SELECT * FROM t WHERE id = 1',
      rowsExamined: 100,
      rowsSent: 3,
      plan: 'Seq Scan on t',
    })
  );
  problems.mockReturnValue(ok({ problems: [], skipped: [] }));
});

const all: Block[] = [
  { id: 'b1', type: 'text', text: 'Hello **world**' },
  {
    id: 'b2',
    type: 'timeseries',
    title: 'CPU',
    queries: [{ expr: 'up' }],
  },
  { id: 'b3', type: 'stat', title: 'Conns', query: { expr: 'conns' } },
  {
    id: 'b4',
    type: 'bars',
    title: 'By host',
    query: { expr: 'x' },
    labelName: 'instance',
  },
  {
    id: 'b5',
    type: 'top_queries',
    title: 'Top',
    serviceName: 'svc',
  },
  {
    id: 'b6',
    type: 'query',
    title: 'One query',
    serviceName: 'svc',
    queryid: 'q1',
  },
  { id: 'b7', type: 'problems', title: 'Problems' },
];

describe('ViewRenderer', () => {
  it('renders one block of each type', async () => {
    renderView({ title: 'T', blocks: all });

    expect(screen.getByText('world')).toBeInTheDocument();
    for (const title of [
      'CPU',
      'Conns',
      'By host',
      'Top',
      'One query',
      'Problems',
    ]) {
      expect(screen.getByText(title)).toBeInTheDocument();
    }
    expect(screen.getByText('Seq Scan on t')).toBeInTheDocument();
    expect(screen.getByText('No data in this range')).toBeInTheDocument();
    expect(
      screen.queryByText('Nothing needs attention')
    ).not.toBeInTheDocument();
    expect(await screen.findByText('SELECT 1')).toBeInTheDocument();
    expect(
      screen.getByRole('link', { name: 'Open EXPLAIN in QAN' })
    ).toHaveAttribute('href', expect.stringContaining('details_tab=explain'));
  });

  it('shows a failed block without breaking the others', () => {
    instantQuery.mockReturnValue({
      data: undefined,
      isLoading: false,
      error: new Error('boom'),
    });
    renderView({
      title: 'T',
      blocks: [
        { id: 'b1', type: 'text', text: 'still here' },
        { id: 'b3', type: 'stat', title: 'Conns', query: { expr: 'c' } },
      ],
    });

    expect(screen.getByText('Query failed: boom')).toBeInTheDocument();
    expect(screen.getByText('still here')).toBeInTheDocument();
  });

  it('explains an empty block when shared and reports it', async () => {
    instantQuery.mockReturnValue(ok([]));
    const onEmptyChange = vi.fn();
    renderView(
      {
        title: 'T',
        blocks: [
          { id: 'b3', type: 'stat', title: 'Conns', query: { expr: 'c' } },
          {
            id: 'b2',
            type: 'bars',
            title: 'Bars',
            query: { expr: 'c' },
            labelName: 'instance',
          },
        ],
      },
      { shared: true, onEmptyChange }
    );

    expect(
      screen.getAllByText('No data. You may not have access to this service.')
    ).toHaveLength(2);
    await waitFor(() => expect(onEmptyChange).toHaveBeenCalledWith('b2', true));
  });

  it('says no data in this range when not shared', () => {
    instantQuery.mockReturnValue(ok([]));
    renderView({
      title: 'T',
      blocks: [
        {
          id: 'b2',
          type: 'bars',
          query: { expr: 'c' },
          labelName: 'instance',
        },
      ],
    });

    expect(screen.getByText('No data in this range')).toBeInTheDocument();
  });

  it.each([
    ['an empty QAN answer', {}],
    ['a query that ran 0 times', { fingerprint: 'SELECT 1', count: 0 }],
  ])('reports a query block with %s as empty', async (_, detail) => {
    queryDetail.mockReturnValue(
      ok({ fingerprint: '', avgLatency: 0, count: 0, load: 0, ...detail })
    );
    const onEmptyChange = vi.fn();
    renderView(
      { title: 'T', blocks: [all[5]] },
      { shared: true, onEmptyChange }
    );

    expect(
      screen.getByText('No data. You may not have access to this service.')
    ).toBeInTheDocument();
    expect(screen.queryByText(/0 ms/)).not.toBeInTheDocument();
    await waitFor(() => expect(onEmptyChange).toHaveBeenCalledWith('b6', true));
  });

  it('reports a problems block empty when no problem is of its service', async () => {
    problems.mockReturnValue(
      ok({
        problems: [
          {
            severity: 'critical',
            service: 'pg-1',
            node: 'n1',
            what: 'Too many connections',
            source: 'health',
            since: '',
            url: '',
          },
        ],
        skipped: [],
      })
    );
    const onEmptyChange = vi.fn();
    renderView(
      {
        title: 'T',
        blocks: [
          { id: 'p', type: 'problems', title: 'P', serviceName: 'mysql-1' },
        ],
      },
      { shared: true, onEmptyChange }
    );

    expect(
      screen.getByText('No data. You may not have access to this service.')
    ).toBeInTheDocument();
    expect(screen.queryByText('Too many connections')).not.toBeInTheDocument();
    await waitFor(() => expect(onEmptyChange).toHaveBeenCalledWith('p', true));
  });

  it('gives only the first text block a lead', () => {
    renderView({
      title: 'T',
      blocks: [
        { id: 't1', type: 'text', text: 'First.\n\nMore.' },
        { id: 't2', type: 'text', text: 'Second.\n\nMore.' },
      ],
    });

    const leads = screen.getAllByTestId('text-lead');
    expect(leads).toHaveLength(1);
    expect(leads[0]).toHaveTextContent('First.');
  });

  it('gives a half block six columns and a full block twelve', () => {
    renderView({
      title: 'T',
      blocks: [
        { id: 'h', type: 'text', text: 'half', width: 'half' },
        { id: 'f', type: 'text', text: 'full' },
      ],
    });

    expect(screen.getByTestId('block-h')).toHaveAttribute('data-columns', '6');
    expect(screen.getByTestId('block-f')).toHaveAttribute('data-columns', '12');
  });

  it('uses the view range and clears it', () => {
    const onClearRange = vi.fn();
    renderView({ title: 'T', range: '1h', blocks: [all[2]] }, { onClearRange });

    expect(screen.getByText('Last 1h')).toBeInTheDocument();
    screen.getByRole('button', { name: 'Clear range' }).click();
    expect(onClearRange).toHaveBeenCalledTimes(1);
    expect((instantQuery.mock.calls[0][1] as Date).getTime()).toBe(
      to.getTime()
    );
  });

  it('hides the clear button without onClearRange and ignores range when shared', () => {
    const { rerender } = renderView({ title: 'T', range: '1h', blocks: [] });
    expect(screen.getByText('Last 1h')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Clear range' })).toBeNull();

    rerender(
      <TestWrapper>
        <ViewRenderer
          view={{ title: 'T', range: '1h', blocks: [] }}
          window={window_}
          shared
        />
      </TestWrapper>
    );
    expect(screen.queryByText('Last 1h')).toBeNull();
  });

  it('hides the range chip with hideRange', () => {
    renderView(
      { title: 'T', range: '1h', blocks: [] },
      { hideRange: true, onClearRange: vi.fn() }
    );
    expect(screen.queryByText('Last 1h')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Clear range' })).toBeNull();
  });

  it('draws a view whose range the server would refuse over the page window', () => {
    expect(() =>
      renderView({ title: 'T', range: '1h30m', blocks: [all[2]] })
    ).not.toThrow();

    expect(screen.queryByText('Last 1h30m')).toBeNull();
    expect(rangeQueries.mock.calls[0][1]).toBe(window_);
  });
});

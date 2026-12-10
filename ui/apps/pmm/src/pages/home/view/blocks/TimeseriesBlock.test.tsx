import { render, screen } from '@testing-library/react';
import { TimeseriesBlock } from './TimeseriesBlock';

const chart = vi.fn();
const rangeQueries = vi.fn();
const instantQuery = vi.fn();

vi.mock('@percona/peak-ui', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@percona/peak-ui')>()),
  TimeSeriesChart: (props: unknown) => {
    chart(props);
    return null;
  },
}));
vi.mock('hooks/api/useMetrics', () => ({
  useRangeQueries: (...args: unknown[]) => rangeQueries(...args),
  useInstantQuery: (...args: unknown[]) => instantQuery(...args),
}));

const w = { from: new Date(0), to: new Date(60000) };
const points = [{ time: new Date(0), value: 1 }];

const result = (labels: Record<string, string>) => ({
  data: [{ labels, points }],
  isLoading: false,
  error: null,
});

const lastProps = () =>
  chart.mock.calls[chart.mock.calls.length - 1][0] as {
    series: { label: string }[];
    threshold?: { value: number; label: string };
  };

beforeEach(() => {
  vi.clearAllMocks();
  instantQuery.mockReturnValue({ data: undefined });
});

describe('TimeseriesBlock', () => {
  it('substitutes label placeholders in the legend', () => {
    rangeQueries.mockReturnValue([result({ service_name: 'pg-orders-02' })]);

    render(
      <TimeseriesBlock
        block={{
          id: 'b',
          type: 'timeseries',
          queries: [{ expr: 'conns', legend: '{{service_name}} conns' }],
        }}
        window={w}
      />
    );

    expect(lastProps().series.map((s) => s.label)).toEqual([
      'pg-orders-02 conns',
    ]);
  });

  it('joins the labels without a legend and falls back to the title', () => {
    rangeQueries.mockReturnValue([
      result({ instance: 'db1', job: 'mysql' }),
      result({}),
    ]);

    render(
      <TimeseriesBlock
        block={{
          id: 'b',
          type: 'timeseries',
          title: 'Rate',
          queries: [{ expr: 'up' }, { expr: 'rate(x[1m])' }],
        }}
        window={w}
      />
    );

    expect(lastProps().series.map((s) => s.label)).toEqual([
      'db1, mysql',
      'Rate',
    ]);
    expect(screen.queryByText('rate(x[1m])')).toBeNull();
  });

  it('passes a fixed threshold value', () => {
    rangeQueries.mockReturnValue([result({ a: 'b' })]);

    render(
      <TimeseriesBlock
        block={{
          id: 'b',
          type: 'timeseries',
          queries: [{ expr: 'up' }],
          threshold: { value: 100, label: 'max' },
        }}
        window={w}
      />
    );

    expect(lastProps().threshold).toEqual({ value: 100, label: 'max' });
  });

  it('takes the threshold from the first value of its instant query', () => {
    rangeQueries.mockReturnValue([result({ a: 'b' })]);
    instantQuery.mockReturnValue({
      data: [
        { labels: {}, value: 250 },
        { labels: {}, value: 999 },
      ],
    });

    render(
      <TimeseriesBlock
        block={{
          id: 'b',
          type: 'timeseries',
          queries: [{ expr: 'up' }],
          threshold: { expr: 'max_conns', label: 'limit' },
        }}
        window={w}
      />
    );

    expect(instantQuery).toHaveBeenCalledWith('max_conns', w.to, true);
    expect(lastProps().threshold).toEqual({ value: 250, label: 'limit' });
  });
});

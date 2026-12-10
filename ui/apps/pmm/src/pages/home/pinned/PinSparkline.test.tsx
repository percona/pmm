import { ReactNode } from 'react';
import { render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { TimeWindow, View } from 'types/home.types';
import { PinSparkline } from './PinSparkline';

const rangeQuery = vi.fn();

vi.mock('hooks/api/useMetrics', () => ({
  useRangeQuery: (...args: unknown[]) => rangeQuery(...args),
}));

const to = new Date('2026-01-01T12:00:00Z');
const window_: TimeWindow = { from: new Date(to.getTime() - 3600000), to };

const renderSparkline = (view: View, action?: ReactNode) =>
  render(
    <TestWrapper>
      <PinSparkline view={view} window={window_} action={action} />
    </TestWrapper>
  );

describe('PinSparkline', () => {
  beforeEach(() => {
    rangeQuery.mockReset().mockReturnValue({
      data: [
        {
          labels: {},
          points: [
            { time: new Date(to.getTime() - 60000), value: 0.2 },
            { time: to, value: 0.5 },
          ],
        },
      ],
      isLoading: false,
    });
  });

  it('draws the first timeseries with its title and last value', () => {
    renderSparkline({
      title: 'T',
      range: '15m',
      blocks: [
        { id: 'a', type: 'text', text: 'x' },
        {
          id: 'b',
          type: 'timeseries',
          title: 'CPU',
          unit: 'percentunit',
          queries: [{ expr: 'cpu', legend: '' }],
        },
      ],
    });

    expect(screen.getByText('CPU · 50%')).toBeInTheDocument();
    expect(rangeQuery).toHaveBeenCalledWith('cpu', {
      from: new Date(to.getTime() - 900000),
      to,
    });
  });

  it('draws a stat block too', () => {
    renderSparkline({
      title: 'T',
      blocks: [
        {
          id: 'b',
          type: 'stat',
          title: 'Connections',
          query: { expr: 'conns', legend: '' },
        },
      ],
    });

    expect(screen.getByText(/^Connections · /)).toBeInTheDocument();
    expect(rangeQuery).toHaveBeenCalledWith('conns', window_);
  });

  it('draws nothing when the query fails', () => {
    rangeQuery.mockReturnValue({
      data: undefined,
      isLoading: false,
      error: new Error('forbidden'),
    });
    const { container } = renderSparkline({
      title: 'T',
      blocks: [
        {
          id: 'b',
          type: 'stat',
          title: 'Connections',
          query: { expr: 'conns', legend: '' },
        },
      ],
    });

    expect(container).toBeEmptyDOMElement();
  });

  it('draws nothing when the query returns no points', () => {
    rangeQuery.mockReturnValue({
      data: [{ labels: {}, points: [] }],
      isLoading: false,
    });
    const { container } = renderSparkline({
      title: 'T',
      blocks: [
        {
          id: 'b',
          type: 'stat',
          title: 'Connections',
          query: { expr: 'conns', legend: '' },
        },
      ],
    });

    expect(container).toBeEmptyDOMElement();
  });

  it('puts the action under the chart, on the right of the caption', () => {
    renderSparkline(
      {
        title: 'T',
        blocks: [
          {
            id: 'b',
            type: 'stat',
            title: 'Connections',
            query: { expr: 'conns', legend: '' },
          },
        ],
      },
      <button>Open</button>
    );

    expect(screen.getByText('Connections · 0.5')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Open' })).toBeInTheDocument();
  });

  it('keeps the action when there is nothing to draw', () => {
    rangeQuery.mockReturnValue({ data: undefined, isLoading: false });
    renderSparkline(
      { title: 'T', blocks: [{ id: 'a', type: 'text', text: 'x' }] },
      <button>Open</button>
    );

    expect(screen.getByRole('button', { name: 'Open' })).toBeInTheDocument();
  });

  it('draws nothing without a timeseries or stat block', () => {
    const { container } = renderSparkline({
      title: 'T',
      blocks: [{ id: 'a', type: 'text', text: 'x' }],
    });

    expect(container).toBeEmptyDOMElement();
    expect(rangeQuery).not.toHaveBeenCalled();
  });
});

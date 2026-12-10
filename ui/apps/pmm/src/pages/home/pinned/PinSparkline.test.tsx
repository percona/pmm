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

const renderSparkline = (view: View) =>
  render(
    <TestWrapper>
      <PinSparkline view={view} window={window_} />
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

    expect(screen.getByText('CPU')).toBeInTheDocument();
    expect(screen.getByText('50%')).toBeInTheDocument();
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

    expect(screen.getByText('Connections')).toBeInTheDocument();
    expect(rangeQuery).toHaveBeenCalledWith('conns', window_);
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

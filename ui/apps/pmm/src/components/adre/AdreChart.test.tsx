import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import AdreChart from './AdreChart';

const { useChartSeriesCount } = vi.hoisted(() => ({
  useChartSeriesCount: vi.fn(() => ({ data: undefined as number | undefined })),
}));
vi.mock('hooks/api/useAdre', async (importOriginal) => ({
  ...(await importOriginal<typeof import('hooks/api/useAdre')>()),
  useChartSeriesCount,
}));

const spec = {
  ds: 'Metrics',
  title: 'Handlers by service',
  from: '2026-10-19T20:00:00Z',
  to: '2026-10-19T21:00:00Z',
  unit: 'ops',
  legend: '{{service_name}} · {{handler}}',
  query: 'sum by (service_name, handler) (rate(x[5m]))',
};

const renderChart = (s = spec) =>
  render(
    <TestWrapper>
      <AdreChart spec={s} />
    </TestWrapper>
  );

describe('AdreChart', () => {
  beforeEach(() => useChartSeriesCount.mockReturnValue({ data: undefined }));

  it('embeds the Assistant Chart panel over the fixed window', () => {
    renderChart();

    const figure = screen.getByRole('figure', { name: 'Handlers by service' });
    expect(figure).toHaveTextContent('2026-10-19 20:00–21:00 UTC · Metrics');
    const src = new URL(
      screen.getByTitle('Handlers by service').getAttribute('src') ?? '',
      'https://pmm.test'
    );
    expect(src.pathname).toBe(
      '/graph/d-solo/pmm-assistant-chart/assistant-chart'
    );
    expect(src.searchParams.get('var-query')).toBe(spec.query);
    expect(src.searchParams.get('from')).toBe(String(Date.parse(spec.from)));
    expect(
      screen.getByRole('link', { name: 'Open in Explore' })
    ).toHaveAttribute('href', expect.stringContaining('/graph/explore?'));
  });

  it('shows the query under the chart and copies it', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    renderChart();

    const figure = screen.getByRole('figure', { name: 'Handlers by service' });
    expect(figure).toHaveTextContent(spec.query);
    fireEvent.click(screen.getByRole('button', { name: 'Copy query' }));
    expect(writeText).toHaveBeenCalledWith(spec.query);
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Copied' })).toBeInTheDocument()
    );
  });

  it('warns when the query matched no series', () => {
    useChartSeriesCount.mockReturnValue({ data: 0 });
    renderChart();
    expect(screen.getByRole('note')).toHaveTextContent(
      'This query matched no series in this window'
    );
    expect(useChartSeriesCount).toHaveBeenCalledWith(spec, {
      from: Date.parse(spec.from),
      to: Date.parse(spec.to),
    });
  });

  it('shows no warning while the check runs or when it found series', () => {
    useChartSeriesCount.mockReturnValue({ data: undefined });
    const { unmount } = renderChart();
    expect(screen.queryByRole('note')).not.toBeInTheDocument();
    unmount();
    useChartSeriesCount.mockReturnValue({ data: 2 });
    renderChart();
    expect(screen.queryByRole('note')).not.toBeInTheDocument();
  });

  it('says when the window cannot be read and shows the query', () => {
    renderChart({ ...spec, from: 'yesterday' });
    expect(
      screen.getByText(
        "Can't read the time range yesterday – 2026-10-19T21:00:00Z"
      )
    ).toBeInTheDocument();
    expect(screen.getByText(spec.query)).toBeInTheDocument();
    expect(screen.queryByRole('figure')).toBeNull();
  });
});

import { render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { QanAiAside } from './QanAiAside';

const chart =
  '```chart ds="ClickHouse" title="Query time per minute" from="2026-12-10T17:40:00Z" to="2026-12-10T18:03:00Z" unit=s\n' +
  'SELECT $__timeInterval(period_start) AS t, SUM(m_query_time_sum) FROM pmm.metrics WHERE $__timeFilter(period_start) GROUP BY t ORDER BY t\n```\n';

vi.mock('../hooks/useQanPanelState', () => ({
  useQanPanelState: () => ({ queryId: 'q1', labels: {} }),
}));
vi.mock('../hooks/useQanServiceId', () => ({ useQanServiceId: () => 's1' }));
vi.mock('hooks/api/useAdre', () => ({
  useAdreSettings: () => ({
    data: { enabled: true, url: 'http://holmes:5050' },
  }),
}));
vi.mock('hooks/useAdreChat', () => ({
  formatTimestamp: () => '',
  useAdreChat: () => ({
    response: '',
    reasoning: '',
    loading: false,
    progressSteps: [],
    allMessages: [{ role: 'assistant', content: chart, timestamp: 1 }],
    chatError: null,
    handleSend: vi.fn(),
    resetEphemeralChat: vi.fn(),
  }),
}));
vi.mock('components/adre/AdreChart', () => ({
  default: ({ spec }: { spec: unknown }) => (
    <pre data-testid="chart-spec">{JSON.stringify(spec)}</pre>
  ),
}));

describe('QanAiAside', () => {
  beforeAll(() => {
    // jsdom has no layout, so no scrollIntoView.
    Element.prototype.scrollIntoView = vi.fn();
  });

  it('draws a chart with the attributes it was written with', async () => {
    render(
      <TestWrapper>
        <QanAiAside />
      </TestWrapper>
    );
    expect(
      JSON.parse((await screen.findByTestId('chart-spec')).textContent ?? '')
    ).toEqual({
      ds: 'ClickHouse',
      title: 'Query time per minute',
      from: '2026-12-10T17:40:00Z',
      to: '2026-12-10T18:03:00Z',
      unit: 's',
      query:
        'SELECT $__timeInterval(period_start) AS t, SUM(m_query_time_sum) FROM pmm.metrics WHERE $__timeFilter(period_start) GROUP BY t ORDER BY t',
    });
  });
});

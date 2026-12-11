import { render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { BlockMarkdown } from './BlockFrame';

vi.mock('components/adre/AdreChart', () => ({
  default: ({ spec }: { spec: unknown }) => (
    <pre data-testid="chart-spec">{JSON.stringify(spec)}</pre>
  ),
}));

describe('BlockMarkdown', () => {
  it('draws a report chart over the window and with the title it was written with', async () => {
    const text =
      '```chart ds="ClickHouse" title="Commits per minute" from="2026-12-10T17:40:00Z" to="2026-12-10T18:03:00Z" unit=short\n' +
      'SELECT $__timeInterval(period_start) AS t, SUM(num_queries) FROM pmm.metrics WHERE $__timeFilter(period_start) GROUP BY t ORDER BY t\n```\n';
    render(
      <TestWrapper>
        <BlockMarkdown text={text} />
      </TestWrapper>
    );

    expect(
      JSON.parse((await screen.findByTestId('chart-spec')).textContent ?? '')
    ).toEqual({
      ds: 'ClickHouse',
      title: 'Commits per minute',
      from: '2026-12-10T17:40:00Z',
      to: '2026-12-10T18:03:00Z',
      unit: 'short',
      query:
        'SELECT $__timeInterval(period_start) AS t, SUM(num_queries) FROM pmm.metrics WHERE $__timeFilter(period_start) GROUP BY t ORDER BY t',
    });
  });
});

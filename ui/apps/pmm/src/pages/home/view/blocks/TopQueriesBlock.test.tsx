import { render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { TimeWindow } from 'types/home.types';
import { qanServiceUrl } from '../../home.utils';
import { TopQueriesBlock } from './TopQueriesBlock';

const topQueries = vi.fn();

vi.mock('hooks/api/useQan', () => ({
  useTopQueries: (...args: unknown[]) => topQueries(...args),
}));

const w: TimeWindow = { from: new Date(0), to: new Date(3600000) };
const fingerprint = 'SELECT * FROM orders WHERE customer_id = ? AND x = ?';

beforeEach(() => {
  vi.clearAllMocks();
  topQueries.mockReturnValue({
    data: [
      {
        queryid: 'q1',
        fingerprint,
        database: 'd',
        load: 1.5,
        qps: 1,
        numQueries: 10,
        avgLatency: 0.2,
      },
    ],
    isLoading: false,
    error: null,
  });
});

const renderBlock = () =>
  render(
    <TestWrapper>
      <TopQueriesBlock
        block={{
          id: 'tq',
          type: 'top_queries',
          title: 'Top queries',
          serviceName: 'pg-orders-02',
        }}
        window={w}
      />
    </TestWrapper>
  );

describe('TopQueriesBlock', () => {
  it('shows the whole fingerprint in the title of the query cell', async () => {
    renderBlock();

    const cell = await screen.findByTitle(fingerprint);
    expect(cell).toHaveTextContent(fingerprint);
  });

  it('sets the query in the theme code font', async () => {
    renderBlock();

    const cell = await screen.findByTitle(fingerprint);
    const family = getComputedStyle(cell).fontFamily;
    expect(family).toMatch(/mono/i);
    expect(family).not.toBe('monospace');
  });

  it('links the header to the service in QAN', async () => {
    renderBlock();

    expect(
      await screen.findByRole('link', { name: 'Open in QAN' })
    ).toHaveAttribute('href', qanServiceUrl('pg-orders-02', w));
  });

  it('aligns the numeric columns to the right', async () => {
    renderBlock();

    await screen.findByTitle(fingerprint);
    for (const header of ['Load', 'Avg latency', 'Count']) {
      expect(
        screen.getByRole('columnheader', { name: new RegExp(header) })
      ).toHaveClass('MuiTableCell-alignRight');
    }
    for (const value of ['1.5', '200 ms', '10']) {
      expect(screen.getByText(value).closest('td')).toHaveClass(
        'MuiTableCell-alignRight'
      );
    }
  });
});

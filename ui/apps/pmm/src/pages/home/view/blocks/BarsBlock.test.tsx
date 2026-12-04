import { render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { BarsBlock } from './BarsBlock';

vi.mock('hooks/api/useMetrics', () => ({
  useInstantQuery: () => ({
    data: [
      { labels: { host: 'a' }, value: 1 },
      { labels: { host: 'c' }, value: 3 },
      { labels: { host: 'b' }, value: 2 },
    ],
    isLoading: false,
    error: null,
  }),
}));

const w = { from: new Date(0), to: new Date(1000) };

describe('BarsBlock', () => {
  it('sorts descending and cuts at limit', () => {
    render(
      <TestWrapper>
        <BarsBlock
          block={{
            id: 'x',
            type: 'bars',
            query: { expr: 'q' },
            labelName: 'host',
            limit: 2,
          }}
          window={w}
        />
      </TestWrapper>
    );

    const c = screen.getByText('c');
    const b = screen.getByText('b');
    expect(screen.queryByText('a')).toBeNull();
    expect(
      c.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
  });
});

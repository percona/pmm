import { render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { StatBlock } from './StatBlock';

vi.mock('hooks/api/useMetrics', () => ({
  useInstantQuery: () => ({
    data: [{ labels: {}, value: 42 }],
    isLoading: false,
    error: null,
  }),
  useRangeQuery: () => ({ data: [], isLoading: false, error: null }),
}));

const w = { from: new Date(0), to: new Date(1000) };

describe('StatBlock', () => {
  it('draws one outlined frame around the value', () => {
    render(
      <TestWrapper>
        <StatBlock
          block={{
            id: 's',
            type: 'stat',
            title: 'Connections',
            query: { expr: 'conns' },
          }}
          window={w}
        />
      </TestWrapper>
    );

    const frame = screen.getByText('Connections').closest('.MuiPaper-root');
    expect(frame).toHaveClass('MuiPaper-outlined');
    for (const inner of frame?.querySelectorAll('.MuiPaper-outlined') ?? []) {
      expect(getComputedStyle(inner).borderWidth).toBe('0px');
    }
    expect(screen.getByText('42')).toBeInTheDocument();
  });
});

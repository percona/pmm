import { act, render, screen } from '@testing-library/react';
import { AdreWorkingStatus } from './AdreWorkingStatus';

describe('AdreWorkingStatus', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-10T18:00:00Z'));
  });
  afterEach(() => vi.useRealTimers());

  it('counts the time since the answer started', () => {
    const startedAt = Date.now() - 5_000;
    render(<AdreWorkingStatus startedAt={startedAt} steps={0} />);
    expect(screen.getByRole('status')).toHaveTextContent('Thinking… 0:05');

    act(() => vi.advanceTimersByTime(61_000));
    expect(screen.getByRole('status')).toHaveTextContent('Thinking… 1:06');
  });

  it('shows the steps so far', () => {
    const { rerender } = render(
      <AdreWorkingStatus startedAt={Date.now()} steps={1} />
    );
    expect(screen.getByRole('status')).toHaveTextContent(
      'Working… 0:00 · 1 step'
    );
    rerender(<AdreWorkingStatus startedAt={Date.now()} steps={12} />);
    expect(screen.getByRole('status')).toHaveTextContent(
      'Working… 0:00 · 12 steps'
    );
  });
});

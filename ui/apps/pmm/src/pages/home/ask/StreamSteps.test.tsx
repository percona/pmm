import { render, screen } from '@testing-library/react';
import { StreamSteps } from './StreamSteps';

describe('StreamSteps', () => {
  it('shows the tool of each step with its result and summary', () => {
    render(
      <StreamSteps
        steps={[
          { tool: 'pmm_list_metrics', ok: true, summary: '{"metrics":[]}' },
          { tool: 'view_put_block', ok: false, summary: '' },
        ]}
        running={false}
        onStop={vi.fn()}
      />
    );

    expect(screen.getByText('pmm_list_metrics')).toBeInTheDocument();
    expect(screen.getByText('{"metrics":[]}')).toBeInTheDocument();
    expect(screen.getByText('view_put_block')).toBeInTheDocument();
    expect(screen.getByTitle('Succeeded')).toBeInTheDocument();
    expect(screen.getByTitle('Failed')).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Stop' })
    ).not.toBeInTheDocument();
  });
});

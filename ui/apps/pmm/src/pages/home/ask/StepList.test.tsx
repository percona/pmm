import { act, fireEvent, render, screen } from '@testing-library/react';
import { AssistantStep } from 'types/home.types';
import { StepList } from './StepList';

const step = (tool: string, ok = true, summary = ''): AssistantStep => ({
  tool,
  ok,
  summary,
});

const sixQueries = [
  ...Array.from({ length: 4 }, () => step('pmm_query_metrics', false)),
  step('pmm_query_metrics'),
  step('pmm_query_metrics'),
];

describe('StepList', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it('shows the current step, the count, the time and Stop while running', () => {
    vi.useFakeTimers();
    const onStop = vi.fn();
    render(<StepList steps={sixQueries} titles={{}} running onStop={onStop} />);
    act(() => {
      vi.advanceTimersByTime(3000);
    });

    expect(screen.getByText('Queried metrics')).toBeInTheDocument();
    expect(screen.getByText('6 steps · 3 s')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }));
    expect(onStop).toHaveBeenCalledTimes(1);
  });

  it('joins repeated steps in one line with the retries', () => {
    render(<StepList steps={sixQueries} titles={{}} running={false} />);

    expect(
      screen.getByText('Queried metrics ×6 · 4 retried')
    ).toBeInTheDocument();
  });

  it('shows only the last five groups until all steps are asked for', () => {
    const tools = [
      'pmm_inventory',
      'pmm_catalog',
      'pmm_list_metrics',
      'pmm_service_health',
      'pmm_problems',
      'pmm_top_queries',
    ];
    render(
      <StepList
        steps={tools.map((tool) => step(tool, true, `${tool} summary`))}
        titles={{}}
        running={false}
      />
    );

    expect(screen.queryByText('Listed the services')).not.toBeInTheDocument();
    expect(screen.getByText('Read Query Analytics')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Show all steps' }));

    expect(screen.getByText('Listed the services')).toBeInTheDocument();
    expect(screen.getByText('pmm_inventory summary')).toBeInTheDocument();
    expect(screen.getByText('pmm_top_queries summary')).toBeInTheDocument();
  });

  it('shows no Stop button and no progress bar when stopped', () => {
    render(<StepList steps={sixQueries} titles={{}} running={false} />);

    expect(
      screen.queryByRole('button', { name: 'Stop' })
    ).not.toBeInTheDocument();
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
  });
});

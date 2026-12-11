import { fireEvent, render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { SectionCard } from './SectionCard';

describe('SectionCard', () => {
  it('shows its step number, title and content', () => {
    render(
      <SectionCard step={2} title="Threshold" subtitle="When the alert fires">
        <div>content</div>
      </SectionCard>,
      { wrapper: TestWrapper }
    );

    expect(screen.getByText('2')).toBeInTheDocument();
    expect(screen.getByText('Threshold')).toBeInTheDocument();
    expect(screen.getByText('When the alert fires')).toBeInTheDocument();
    expect(screen.getByText('content')).toBeInTheDocument();
  });

  it('starts closed when collapsible and opens from its header', () => {
    render(
      <SectionCard step={6} title="Query and condition" collapsible>
        <div>queries</div>
      </SectionCard>,
      { wrapper: TestWrapper }
    );

    const header = screen.getByRole('button', { name: /query and condition/i });
    expect(header).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByText('queries')).toBeNull();

    fireEvent.click(header);
    expect(header).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByText('queries')).toBeInTheDocument();
  });
});

import { render, screen } from '@testing-library/react';
import { TextBlock } from './TextBlock';

describe('TextBlock', () => {
  it('does not create script or raw html elements', () => {
    const { container } = render(
      <TextBlock text="<script>alert(1)</script><b>x</b>" />
    );

    expect(container.querySelector('script')).toBeNull();
    expect(container.querySelector('b')).toBeNull();
  });

  it('does not render images, which would load from outside servers', () => {
    const { container } = render(
      <TextBlock text="Look ![x](https://example.com/?d=secret) here" />
    );

    expect(container.querySelector('img')).toBeNull();
    expect(container).toHaveTextContent('Look here');
  });

  it('renders markdown', () => {
    const { container } = render(<TextBlock text="**bold**" />);

    expect(container.querySelector('strong')).toHaveTextContent('bold');
  });

  it('draws the first paragraph as a lead when asked', () => {
    render(<TextBlock lead text={'**Likely cause:** x.\n\nMore.'} />);

    const lead = screen.getByTestId('text-lead');
    expect(lead).toHaveTextContent('Likely cause: x.');
    expect(lead).not.toHaveTextContent('More.');
    expect(screen.getByText('More.')).toBeInTheDocument();
  });

  it('has no lead by default', () => {
    render(<TextBlock text={'One.\n\nTwo.'} />);

    expect(screen.queryByTestId('text-lead')).toBeNull();
  });
});

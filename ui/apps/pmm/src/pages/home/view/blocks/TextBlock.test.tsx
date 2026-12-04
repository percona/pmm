import { render } from '@testing-library/react';
import { TextBlock } from './TextBlock';

describe('TextBlock', () => {
  it('does not create script or raw html elements', () => {
    const { container } = render(
      <TextBlock text="<script>alert(1)</script><b>x</b>" />
    );

    expect(container.querySelector('script')).toBeNull();
    expect(container.querySelector('b')).toBeNull();
  });

  it('renders markdown', () => {
    const { container } = render(<TextBlock text="**bold**" />);

    expect(container.querySelector('strong')).toHaveTextContent('bold');
  });
});

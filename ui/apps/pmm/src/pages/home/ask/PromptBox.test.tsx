import { fireEvent, render, screen } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { PromptBox } from './PromptBox';

const suggestions = ['First idea', 'Second idea'];

const renderBox = (props: Partial<Parameters<typeof PromptBox>[0]> = {}) => {
  const onSubmit = vi.fn();
  render(
    <TestWrapper>
      <PromptBox
        label="Ask PMM"
        buttonLabel="Ask"
        onSubmit={onSubmit}
        {...props}
      />
    </TestWrapper>
  );
  return onSubmit;
};

describe('PromptBox', () => {
  it('shows the placeholder before the box is focused', () => {
    renderBox({ placeholder: 'Ask about your databases…' });

    expect(screen.getByLabelText('Ask PMM')).toHaveAttribute(
      'placeholder',
      'Ask about your databases…'
    );
    expect(screen.getByText('Ask PMM', { selector: 'label' })).toHaveAttribute(
      'data-shrink',
      'true'
    );
  });

  it('shows one chip per suggestion while the box is empty', () => {
    renderBox({ suggestions });

    expect(screen.getByText('First idea')).toBeInTheDocument();
    expect(screen.getByText('Second idea')).toBeInTheDocument();
  });

  it('submits the suggestion when its chip is clicked', () => {
    const onSubmit = renderBox({ suggestions });

    fireEvent.click(screen.getByText('Second idea'));

    expect(onSubmit).toHaveBeenCalledTimes(1);
    expect(onSubmit).toHaveBeenCalledWith('Second idea');
  });

  it('hides the suggestions once something is typed', () => {
    renderBox({ suggestions });

    fireEvent.change(screen.getByLabelText('Ask PMM'), {
      target: { value: 'x' },
    });

    expect(screen.queryByText('First idea')).toBeNull();
  });

  it('hides the suggestions when disabled', () => {
    renderBox({ suggestions, disabled: true });

    expect(screen.queryByText('First idea')).toBeNull();
  });

  it('shows the placeholder', () => {
    renderBox({ placeholder: 'Ask about your databases…' });

    expect(
      screen.getByPlaceholderText('Ask about your databases…')
    ).toBeInTheDocument();
  });
});

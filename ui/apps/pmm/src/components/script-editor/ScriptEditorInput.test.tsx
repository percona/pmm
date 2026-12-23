import { render, screen } from '@testing-library/react';
import { describe, it, expect, vi } from 'vitest';
import { ScriptEditorInput } from './ScriptEditorInput';

// Vitest unwraps CJS default exports, a Vite 8 production build does not:
// reproduce the build's binding of the default import to `module.exports`
vi.mock('react-simple-code-editor', async (importOriginal) => {
  const actual =
    await importOriginal<typeof import('react-simple-code-editor')>();
  return { default: { __esModule: true, default: actual.default } };
});

describe('ScriptEditorInput', () => {
  it('renders when the default import is the whole CJS module', () => {
    render(<ScriptEditorInput value="print(1)" onChange={vi.fn()} />);

    expect(screen.getByRole('textbox')).toHaveValue('print(1)');
  });
});

describe('ScriptEditorInput line numbers', () => {
  it('numbers each line when asked', () => {
    const { container } = render(
      <ScriptEditorInput
        value={'a: 1\nb: 2'}
        onChange={vi.fn()}
        language="yaml"
        lineNumbers
      />
    );

    const numbers = Array.from(
      container.querySelectorAll('pre span[aria-hidden]')
    ).map((span) => span.textContent);
    expect(numbers).toEqual(['1', '2']);
  });

  it('shows no line numbers by default', () => {
    const { container } = render(
      <ScriptEditorInput value="print(1)" onChange={vi.fn()} />
    );

    expect(container.querySelectorAll('pre span[aria-hidden]')).toHaveLength(0);
  });
});

describe('ScriptEditorInput line marks', () => {
  it('tags marked lines when line numbers are on', () => {
    const { container } = render(
      <ScriptEditorInput
        value={'a: 1\nb: 2\nc: 3'}
        onChange={vi.fn()}
        language="yaml"
        lineNumbers
        lineMarks={{ 1: 'locked', 3: 'error' }}
      />
    );

    const marks = Array.from(container.querySelectorAll('pre > div')).map(
      (line) => line.getAttribute('data-line-mark')
    );
    expect(marks).toEqual(['locked', null, 'error']);
  });
});

import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { useStickToBottom } from './useStickToBottom';

const VIEWPORT = 100;
let height = 0;
let hidden = false;
let onResize = () => {};

const Chat = () => {
  const { scrollerRef, contentRef } = useStickToBottom();
  return (
    <div ref={scrollerRef} data-testid="scroller">
      <div ref={contentRef}>
        <button aria-expanded={false}>Steps</button>
        <button>Copy</button>
      </div>
    </div>
  );
};

const scrollTo = (top: number) => {
  const scroller = screen.getByTestId('scroller');
  scroller.scrollTop = top;
  fireEvent.scroll(scroller);
};

const grow = (by: number) => {
  height += by;
  onResize();
};

const distanceToEnd = () =>
  height - VIEWPORT - screen.getByTestId('scroller').scrollTop;

beforeEach(() => {
  height = 500;
  hidden = false;
  vi.stubGlobal(
    'ResizeObserver',
    class {
      constructor(callback: () => void) {
        onResize = callback;
      }
      observe() {}
      disconnect() {}
    }
  );
  render(<Chat />);

  const scroller = screen.getByTestId('scroller');
  let top = 0;
  Object.defineProperties(scroller, {
    scrollHeight: { get: () => (hidden ? 0 : height) },
    clientHeight: { get: () => (hidden ? 0 : VIEWPORT) },
    scrollTop: {
      get: () => top,
      set: (value: number) => {
        top = Math.max(0, Math.min(value, height - VIEWPORT));
      },
    },
  });
  onResize();
});

afterEach(() => vi.unstubAllGlobals());

it('stays at the end while the chat grows', () => {
  grow(400);

  expect(distanceToEnd()).toBe(0);
});

it('leaves a reader who moved up where they are', () => {
  scrollTo(350);
  grow(400);

  expect(screen.getByTestId('scroller').scrollTop).toBe(350);
});

it('follows again once the reader is back at the end', () => {
  scrollTo(100);
  scrollTo(400);
  grow(400);

  expect(distanceToEnd()).toBe(0);
});

it('keeps a disclosure that the reader opens in view', () => {
  fireEvent.click(screen.getByRole('button', { name: 'Steps' }));
  grow(400);

  expect(distanceToEnd()).toBe(400);
});

it('keeps following after a click that opens nothing', () => {
  fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
  grow(400);

  expect(distanceToEnd()).toBe(0);
});

it('leaves a reader in place while the panel is closed', () => {
  grow(0);
  scrollTo(100);

  hidden = true;
  onResize();
  hidden = false;
  grow(100);

  expect(screen.getByTestId('scroller').scrollTop).toBe(100);
});

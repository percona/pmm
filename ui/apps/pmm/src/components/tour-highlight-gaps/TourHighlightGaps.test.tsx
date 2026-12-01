import { render, screen, waitFor } from '@testing-library/react';
import { TourHighlightGaps } from './TourHighlightGaps';

const rects: Record<string, { top: number; bottom: number }> = {};

const renderGaps = (groups: string[][]) =>
  render(
    <>
      {['a', 'b', 'c'].map((id) => (
        <div key={id} data-testid={id} />
      ))}
      <TourHighlightGaps groups={groups} width={256} padding={10} radius={4} />
    </>
  );

describe('TourHighlightGaps', () => {
  beforeEach(() => {
    Object.assign(rects, {
      a: { top: 100, bottom: 140 },
      b: { top: 140, bottom: 180 },
      c: { top: 400, bottom: 440 },
    });
    vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(
      function (this: Element) {
        const { top, bottom } = rects[
          (this as HTMLElement).dataset.testid ?? ''
        ] ?? {
          top: 0,
          bottom: 0,
        };

        return { top, bottom, left: 0 } as DOMRect;
      }
    );
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('masks the space between two groups, rounded like the highlights', async () => {
    renderGaps([
      ['[data-testid="a"]', '[data-testid="b"]'],
      ['[data-testid="c"]'],
    ]);

    expect(await screen.findByTestId('tour-highlight-gap')).toHaveAttribute(
      'd',
      'M 0 186 A 4 4 0 0 0 4 190 L 252 190 A 4 4 0 0 0 256 186 ' +
        'L 256 394 A 4 4 0 0 0 252 390 L 4 390 A 4 4 0 0 0 0 394 Z'
    );
  });

  it('masks nothing when the groups touch', async () => {
    renderGaps([['[data-testid="a"]'], ['[data-testid="b"]']]);

    await new Promise((resolve) => requestAnimationFrame(resolve));

    expect(screen.queryByTestId('tour-highlight-gap')).not.toBeInTheDocument();
  });

  it('ignores a group that is not on the page', async () => {
    renderGaps([['[data-testid="a"]'], ['[data-testid="missing"]']]);

    await new Promise((resolve) => requestAnimationFrame(resolve));

    expect(screen.queryByTestId('tour-highlight-gap')).not.toBeInTheDocument();
  });

  it('follows the highlights when the menu moves, and makes reactour follow', async () => {
    const resize = vi.fn();
    window.addEventListener('resize', resize);
    renderGaps([['[data-testid="a"]'], ['[data-testid="c"]']]);
    await screen.findByTestId('tour-highlight-gap');
    expect(resize).not.toHaveBeenCalled();

    rects.c = { top: 300, bottom: 340 };

    await waitFor(() =>
      expect(
        screen.getByTestId('tour-highlight-gap').getAttribute('d')
      ).toContain('L 256 294')
    );
    expect(resize).toHaveBeenCalledTimes(1);
    window.removeEventListener('resize', resize);
  });
});

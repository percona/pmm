import Portal from '@mui/material/Portal';
import { type FC, useEffect, useState } from 'react';

interface Props {
  // Each group gets its own highlight; the space between groups stays masked.
  groups: string[][];
  // Must match the tour mask's cutout, so the gaps line up with it.
  width: number;
  padding: number;
  radius: number;
}

interface Gap {
  left: number;
  top: number;
  bottom: number;
}

type GroupRect = Gap;

// How long the highlights must stay put before measuring pauses until the
// menu changes again.
const STILL_FRAMES = 10;

const groupRect = (selectors: string[]): GroupRect | undefined => {
  let top = Infinity;
  let bottom = -Infinity;
  let left = Infinity;

  for (const selector of selectors) {
    const element = document.querySelector<HTMLElement>(selector);

    if (
      !element ||
      element.style.display === 'none' ||
      element.style.visibility === 'hidden'
    ) {
      continue;
    }

    const rect = element.getBoundingClientRect();
    top = Math.min(top, rect.top);
    bottom = Math.max(bottom, rect.bottom);
    left = Math.min(left, rect.left);
  }

  return top === Infinity ? undefined : { top, bottom, left };
};

const measureGroups = (groups: string[][]) =>
  groups
    .map(groupRect)
    .filter((rect) => rect !== undefined)
    .sort((a, b) => a.top - b.top);

const getGaps = (rects: GroupRect[], padding: number): Gap[] => {
  // Reactour clamps its cutout to the window, as here.
  const left = Math.max(
    0,
    Math.min(...rects.map((rect) => rect.left)) - padding
  );
  const gaps: Gap[] = [];

  for (let i = 1; i < rects.length; i++) {
    const top = rects[i - 1].bottom + padding;
    const bottom = rects[i].top - padding;

    if (bottom > top) {
      gaps.push({ left, top, bottom });
    }
  }

  return gaps;
};

// The gap, plus the corners the rounded highlights above and below leave
// uncovered.
const gapPath = ({ left, top, bottom }: Gap, width: number, r: number) => {
  const right = left + width;

  return [
    `M ${left} ${top - r}`,
    `A ${r} ${r} 0 0 0 ${left + r} ${top}`,
    `L ${right - r} ${top}`,
    `A ${r} ${r} 0 0 0 ${right} ${top - r}`,
    `L ${right} ${bottom + r}`,
    `A ${r} ${r} 0 0 0 ${right - r} ${bottom}`,
    `L ${left + r} ${bottom}`,
    `A ${r} ${r} 0 0 0 ${left} ${bottom + r}`,
    'Z',
  ].join(' ');
};

// Reactour cuts one hole around all highlighted elements, which lights up
// whatever sits between them. This masks those gaps again and blocks clicks.
export const TourHighlightGaps: FC<Props> = ({
  groups,
  width,
  padding,
  radius,
}) => {
  const [gaps, setGaps] = useState<Gap[]>([]);

  useEffect(() => {
    let frame = 0;
    let measured = '';
    let stillFrames = 0;

    const measure = () => {
      const rects = measureGroups(groups);
      const key = JSON.stringify(rects);

      if (key !== measured) {
        if (measured) {
          // Reactour re-measures its cutout only on a window resize.
          window.dispatchEvent(new Event('resize'));
        }

        measured = key;
        stillFrames = 0;
        setGaps(getGaps(rects, padding));
      } else {
        stillFrames++;
      }

      frame = stillFrames < STILL_FRAMES ? requestAnimationFrame(measure) : 0;
    };

    const follow = () => {
      stillFrames = 0;

      if (!frame) {
        frame = requestAnimationFrame(measure);
      }
    };

    // The highlights move only when the menu scrolls, gains or loses entries,
    // a group expands or collapses, or the window resizes.
    const listeners = [
      [document, 'scroll'],
      [document, 'transitionstart'],
      [document, 'transitionend'],
      [window, 'resize'],
    ] as const;
    const mutations = new MutationObserver(follow);

    follow();
    listeners.forEach(([target, type]) =>
      target.addEventListener(type, follow, true)
    );
    mutations.observe(document.body, { childList: true, subtree: true });

    return () => {
      cancelAnimationFrame(frame);
      listeners.forEach(([target, type]) =>
        target.removeEventListener(type, follow, true)
      );
      mutations.disconnect();
    };
  }, [groups, padding]);

  if (!gaps.length) {
    return null;
  }

  return (
    <Portal>
      <svg
        aria-hidden
        style={{
          position: 'fixed',
          inset: 0,
          width: '100%',
          height: '100%',
          // Just below the reactour mask, which leaves this area uncovered.
          zIndex: 99998,
          pointerEvents: 'none',
        }}
      >
        {gaps.map((gap) => (
          <path
            key={gap.top}
            data-testid="tour-highlight-gap"
            d={gapPath(gap, width, radius)}
            // Reactour's default mask.
            fill="#000"
            fillOpacity={0.7}
            pointerEvents="visiblePainted"
          />
        ))}
      </svg>
    </Portal>
  );
};

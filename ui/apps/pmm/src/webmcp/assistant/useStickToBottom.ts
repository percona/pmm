import { useEffect, useRef } from 'react';

const NEAR_BOTTOM_PX = 100;

// Keeps a chat at its end while what it shows grows, until the reader moves up or opens a disclosure.
export const useStickToBottom = () => {
  const scrollerRef = useRef<HTMLDivElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const scroller = scrollerRef.current;
    const content = contentRef.current;
    if (!scroller || !content) {
      return;
    }
    let stuck = true;
    let lastTop = scroller.scrollTop;

    const distanceToEnd = () =>
      scroller.scrollHeight - scroller.clientHeight - scroller.scrollTop;

    const onScroll = () => {
      const distance = distanceToEnd();
      // Growth never lowers scrollTop, and shrinking content leaves the chat at its end.
      if (scroller.scrollTop < lastTop && distance > 1) {
        stuck = false;
      } else if (distance < NEAR_BOTTOM_PX) {
        stuck = true;
      }
      lastTop = scroller.scrollTop;
    };
    // A disclosure grows the chat too, and its first line must stay in view.
    const onClick = ({ target }: MouseEvent) => {
      if (target instanceof Element && target.closest('[aria-expanded]')) {
        stuck = false;
      }
    };
    const observer = new ResizeObserver(() => {
      if (scroller.clientHeight === 0) {
        // The panel is closed; the chat opens again where the reader left it.
        return;
      }
      if (stuck) {
        scroller.scrollTop = scroller.scrollHeight;
        lastTop = scroller.scrollTop;
      } else if (distanceToEnd() <= 1) {
        // A short chat doesn't scroll, so no scroll event tells that it is at its end.
        stuck = true;
      }
    });

    scroller.addEventListener('scroll', onScroll, { passive: true });
    content.addEventListener('click', onClick);
    observer.observe(content);
    observer.observe(scroller);
    return () => {
      scroller.removeEventListener('scroll', onScroll);
      content.removeEventListener('click', onClick);
      observer.disconnect();
    };
  }, []);

  return { scrollerRef, contentRef };
};

import { useEffect, useRef, useState } from 'react';
import { flushSync } from 'react-dom';

// The charts measure their new width, then move their lines there for 300 ms.
const REDRAW_MS = 600;

// Whether the page shows as it goes on paper, and the function that prints it.
export const usePrint = () => {
  const [isPrinting, setIsPrinting] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);

  useEffect(() => {
    // Also comes from the browser's own menu, and the browser prints the page as it is when this returns.
    const start = () => flushSync(() => setIsPrinting(true));
    const end = () => setIsPrinting(false);
    window.addEventListener('beforeprint', start);
    window.addEventListener('afterprint', end);
    return () => {
      clearTimeout(timer.current);
      window.removeEventListener('beforeprint', start);
      window.removeEventListener('afterprint', end);
    };
  }, []);

  const print = () => {
    setIsPrinting(true);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => window.print(), REDRAW_MS);
  };

  return { isPrinting, print };
};

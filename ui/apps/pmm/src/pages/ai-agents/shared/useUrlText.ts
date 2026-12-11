import { useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';

const DELAY_MS = 250;

/**
 * Text typed into a filter box, kept in the URL. The box reads local state because router navigations
 * run as transitions: binding it to the URL straight away loses keys typed before the URL catches up.
 */
export const useUrlText = (key: string): [string, (value: string) => void] => {
  const [params, setParams] = useSearchParams();
  const fromUrl = params.get(key) ?? '';
  const [text, setText] = useState(fromUrl);
  const written = useRef(fromUrl);

  // A change made elsewhere, such as "Clear filters" or the back button, wins over the box.
  useEffect(() => {
    if (fromUrl !== written.current) {
      written.current = fromUrl;
      setText(fromUrl);
    }
  }, [fromUrl]);

  useEffect(() => {
    if (text === written.current) {
      return;
    }
    const timer = setTimeout(() => {
      written.current = text;
      setParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          if (text) {
            next.set(key, text);
          } else {
            next.delete(key);
          }
          return next;
        },
        { replace: true }
      );
    }, DELAY_MS);
    return () => clearTimeout(timer);
  }, [text, key, setParams]);

  return [text, setText];
};

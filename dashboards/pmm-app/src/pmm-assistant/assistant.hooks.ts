import { useEffect, useRef } from 'react';
import { getDashboardVersion } from './assistant.service';

const POLL_MS = 5000;

export const useDashboardVersionWatch = (uid: string, paused: boolean, onChange: () => void) => {
  const pausedRef = useRef(paused);
  const onChangeRef = useRef(onChange);

  pausedRef.current = paused;
  onChangeRef.current = onChange;

  useEffect(() => {
    if (!uid) {
      return undefined;
    }

    let reference: number | undefined;
    let stopped = false;
    let timer: ReturnType<typeof setInterval> | undefined;

    const poll = async () => {
      let version: number;

      try {
        version = await getDashboardVersion(uid);
      } catch (e) {
        return;
      }

      if (stopped) {
        return;
      }

      if (reference === undefined) {
        reference = version;

        return;
      }

      if (version !== reference && !pausedRef.current) {
        stopped = true;
        clearInterval(timer);
        onChangeRef.current();
      }
    };

    timer = setInterval(poll, POLL_MS);
    poll();

    return () => {
      stopped = true;
      clearInterval(timer);
    };
  }, [uid]);
};

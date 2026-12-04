import { useCallback, useEffect, useRef, useState } from 'react';
import { streamAssistant } from 'api/home.stream';
import { AssistantStep, StreamEvent, View } from 'types/home.types';
import { resolveWindow } from '../home.utils';

export type StreamStatus = 'idle' | 'running' | 'done' | 'error' | 'stopped';

interface Turn {
  prompt: string;
  message: string;
}

const MAX_TURNS = 6;

export function useAssistantStream(initial?: View) {
  const [status, setStatus] = useState<StreamStatus>('idle');
  const [steps, setSteps] = useState<AssistantStep[]>([]);
  const [view, setView] = useState<View | null>(initial ?? null);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  const viewRef = useRef<View | null>(initial ?? null);
  const turnsRef = useRef<Turn[]>([]);
  const controllerRef = useRef<AbortController | null>(null);

  const updateView = useCallback((next: View | null) => {
    viewRef.current = next;
    setView(next);
  }, []);

  const abort = useCallback(() => {
    controllerRef.current?.abort();
    controllerRef.current = null;
  }, []);

  useEffect(() => abort, [abort]);

  const ask = useCallback(
    (prompt: string, pageRange: string) => {
      abort();
      const controller = new AbortController();
      controllerRef.current = controller;
      const window = resolveWindow(pageRange, new Date());

      setStatus('running');
      setSteps([]);
      setMessage('');
      setError('');

      let latestMessage = '';
      const onEvent = (event: StreamEvent) => {
        if (controllerRef.current !== controller) {
          return;
        }
        switch (event.type) {
          case 'step':
            setSteps((prev) => [...prev, event.step]);
            break;
          case 'view':
            updateView(event.view);
            break;
          case 'message':
            latestMessage = event.text;
            setMessage(event.text);
            break;
          case 'done':
            if (event.view) {
              updateView(event.view);
            }
            turnsRef.current.push({ prompt, message: latestMessage });
            setStatus('done');
            break;
          case 'error':
            setError(event.error);
            setStatus('error');
            break;
        }
      };

      streamAssistant(
        {
          prompt,
          range: {
            expr: pageRange,
            from: window.from.toISOString(),
            to: window.to.toISOString(),
          },
          view: viewRef.current ?? undefined,
          turns: turnsRef.current.slice(-MAX_TURNS),
        },
        onEvent,
        controller.signal
      )
        .then(() => {
          if (controllerRef.current === controller) {
            setStatus((current) => (current === 'running' ? 'done' : current));
          }
        })
        .catch((e: unknown) => {
          if (
            controllerRef.current !== controller ||
            controller.signal.aborted
          ) {
            return;
          }
          setError(e instanceof Error ? e.message : String(e));
          setStatus('error');
        });
    },
    [abort, updateView]
  );

  const stop = useCallback(() => {
    abort();
    setStatus('stopped');
  }, [abort]);

  const reset = useCallback(
    (next?: View) => {
      abort();
      turnsRef.current = [];
      updateView(next ?? null);
      setStatus('idle');
      setSteps([]);
      setMessage('');
      setError('');
    },
    [abort, updateView]
  );

  const clearRange = useCallback(() => {
    if (viewRef.current) {
      updateView({ ...viewRef.current, range: undefined });
    }
  }, [updateView]);

  return { status, steps, view, message, error, ask, stop, reset, clearRange };
}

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
// The server refuses a turn whose message is longer.
const MAX_TURN_MESSAGE = 2000;

export const STOPPED_EARLY = 'The answer stopped before it finished.';

const truncate = (text: string, max: number) =>
  Array.from(text).slice(0, max).join('');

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

  // Asks over the window of pageRange that ends at `to`, the end of the window the Home draws the answer over.
  const ask = useCallback(
    (prompt: string, pageRange: string, to: Date) => {
      abort();
      const controller = new AbortController();
      controllerRef.current = controller;
      const window = resolveWindow(pageRange, to);
      const before = viewRef.current;

      setStatus('running');
      setSteps([]);
      setMessage('');
      setError('');

      let latestMessage = '';
      let finished = false;
      const fail = (text: string) => {
        finished = true;
        updateView(before);
        setError(text);
        setStatus('error');
      };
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
            finished = true;
            if (event.view) {
              updateView(event.view);
            }
            turnsRef.current.push({ prompt, message: latestMessage });
            setStatus('done');
            break;
          case 'error':
            fail(event.error);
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
          turns: turnsRef.current.slice(-MAX_TURNS).map((turn) => ({
            prompt: turn.prompt,
            message: truncate(turn.message, MAX_TURN_MESSAGE),
          })),
        },
        onEvent,
        controller.signal
      )
        .then(() => {
          if (controllerRef.current === controller && !finished) {
            fail(STOPPED_EARLY);
          }
        })
        .catch((e: unknown) => {
          if (
            controllerRef.current !== controller ||
            controller.signal.aborted
          ) {
            return;
          }
          fail(e instanceof Error ? e.message : String(e));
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

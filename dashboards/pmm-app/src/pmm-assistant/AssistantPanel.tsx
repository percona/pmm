import React, {
  FC, useCallback, useEffect, useRef, useState,
} from 'react';
import { css } from '@emotion/css';
import axios from 'axios';
import { GrafanaTheme2, PanelProps } from '@grafana/data';
import {
  Button, LoadingPlaceholder, Spinner, TextArea, useStyles2,
} from '@grafana/ui';
import { hasModel } from './assistant.service';
import { getPendingRequest, getStoredResult, startRequest } from './assistant.store';
import { useDashboardVersionWatch } from './assistant.hooks';
import { AssistantResponse } from './assistant.types';

export const NO_MODEL_TEXT = 'Configure a model, or connect your own agent to PMM\'s MCP endpoint to create panels from it';

const GENERIC_ERROR = 'Something went wrong. Try again.';
// eslint-disable-next-line no-template-curly-in-string
const DASHBOARD_UID_VARIABLE = '${__dashboard.uid}';
const RELOAD_DELAY_MS = 1500;
const MAX_PROMPT_LENGTH = 1000;

const getStyles = (theme: GrafanaTheme2) => {
  const { colors } = theme.v1;
  const secondaryText = colors.textWeak;
  const smallFont = '12px';
  const gap = '8px';

  return {
    root: css`
      display: flex;
      flex-direction: column;
      gap: ${gap};
      padding: ${gap};
      box-sizing: border-box;
      overflow-y: auto;
      /* Keeps the text box at its own or resized height; the panel scrolls instead. */
      & > * {
        flex-shrink: 0;
      }
    `,
    muted: css`
      color: ${secondaryText};
    `,
    actions: css`
      display: flex;
      align-items: center;
      gap: ${gap};
    `,
    steps: css`
      list-style: none;
      margin: 0;
      padding: 0;
      font-size: ${smallFont};
      color: ${secondaryText};
    `,
  };
};

const errorText = (e: unknown): string => {
  if (axios.isAxiosError(e)) {
    const text = (e.response?.data as { error?: string } | undefined)?.error;

    if (text) {
      return text;
    }
  }

  return GENERIC_ERROR;
};

export const AssistantPanel: FC<PanelProps> = ({ replaceVariables, height }) => {
  const styles = useStyles2(getStyles);
  // Null until the Home has said whether a model is configured.
  const [noModel, setNoModel] = useState<boolean | null>(null);
  const [prompt, setPrompt] = useState('');
  const uid = replaceVariables(DASHBOARD_UID_VARIABLE);
  const watchUid = uid === DASHBOARD_UID_VARIABLE ? '' : uid;
  const [working, setWorking] = useState(() => getPendingRequest(watchUid) !== undefined);
  const [result, setResult] = useState<AssistantResponse | null>(() => getStoredResult(watchUid));
  const [error, setError] = useState('');
  const reloadTimer = useRef<ReturnType<typeof setTimeout>>();
  const mounted = useRef(true);
  const reload = useCallback(() => window.location.reload(), []);

  const track = useCallback(async (request: Promise<AssistantResponse>) => {
    try {
      const response = await request;

      if (!mounted.current) {
        return;
      }

      setResult(response);

      if (response.panel) {
        reloadTimer.current = setTimeout(reload, RELOAD_DELAY_MS);
      }
    } catch (e) {
      if (mounted.current) {
        setError(errorText(e));
      }
    } finally {
      if (mounted.current) {
        setWorking(false);
      }
    }
  }, [reload]);

  useEffect(() => {
    let active = true;

    mounted.current = true;

    const request = getPendingRequest(watchUid);

    if (request) {
      track(request);
    } else {
      setWorking(false);
      setResult(getStoredResult(watchUid));
    }

    hasModel()
      .then((has) => {
        if (active) {
          setNoModel(!has);
        }
      })
      .catch(() => {
        if (active) {
          setNoModel(false);
        }
      });

    return () => {
      active = false;
      mounted.current = false;
      clearTimeout(reloadTimer.current);
    };
    // The panel mounts once per dashboard; track and watchUid are stable for its lifetime.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useDashboardVersionWatch(watchUid, working, reload);

  const submit = () => {
    setWorking(true);
    setError('');
    setResult(null);

    return track(startRequest(watchUid, prompt));
  };

  return (
    <div className={styles.root} style={{ height }}>
      {noModel === null && <LoadingPlaceholder text="Loading…" />}
      {noModel === true && <div className={styles.muted}>{NO_MODEL_TEXT}</div>}
      {noModel === false && (
        <>
          <TextArea
            value={prompt}
            maxLength={MAX_PROMPT_LENGTH}
            placeholder="Ask PMM for a panel"
            onChange={(e) => setPrompt(e.currentTarget.value)}
          />
          <div className={styles.actions}>
            <Button onClick={submit} disabled={working || prompt.trim() === ''}>
              Create panel
            </Button>
            {working && (
              <>
                <Spinner />
                <span>Working…</span>
              </>
            )}
          </div>
        </>
      )}
      {error && <div role="alert">{error}</div>}
      {result && (
        <>
          <div>{result.message}</div>
          {result.steps && result.steps.length > 0 && (
            <ul className={styles.steps}>
              {result.steps.map((step, i) => (
                <li key={i}>
                  <span aria-label={step.ok ? 'succeeded' : 'failed'}>{step.ok ? '✓' : '✗'}</span>
                  {' '}
                  <strong>{step.tool}</strong>
                  {' '}
                  <span>{step.summary}</span>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </div>
  );
};

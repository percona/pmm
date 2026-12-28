import { getTemplateSrv } from '@grafana/runtime';
import {
  ACTION_POLL_ATTEMPTS,
  ACTION_POLL_INITIAL_DELAY_MS,
  ACTIONS_URL,
  DEFAULT_VARIABLE_NAMES,
  SERVICE_ACTION_KEYS,
} from './PTSummary.constants';
import { Messages } from './PTSummary.messages';
import {
  type ActionResponse,
  type ActionResult,
  type ActionStarted,
  DatasourceType,
  type StartNodeActionRequest,
  type StartServiceActionRequest,
  type StartServiceActionResponse,
} from './PTSummary.types';

class HttpError extends Error {
  constructor(
    message: string,
    readonly status: number
  ) {
    super(message);
  }
}

// Absolute /v1 paths reach the PMM API; getBackendSrv() would resolve them under /graph/.
const request = async <T>(path: string, body?: unknown): Promise<T> => {
  const init: RequestInit =
    body === undefined
      ? { method: 'GET', credentials: 'same-origin' }
      : {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        };
  const response = await fetch(path, init);

  if (!response.ok) {
    const json = await response.json().catch(() => undefined);

    throw new HttpError(
      json?.message || response.statusText || `HTTP ${response.status}`,
      response.status
    );
  }

  return response.json();
};

const resolveVariable = (type: DatasourceType, variableName?: string) =>
  getTemplateSrv().replace(`$${variableName || DEFAULT_VARIABLE_NAMES[type]}`);

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

export const startPTSummaryAction = async (
  type: DatasourceType,
  variableName?: string
): Promise<string | undefined> => {
  const key = SERVICE_ACTION_KEYS[type];

  if (!key) {
    const body: StartNodeActionRequest = {
      node_id: resolveVariable(DatasourceType.node, variableName),
    };
    const response = await request<ActionStarted>(
      `${ACTIONS_URL}:startNodeAction`,
      body
    );

    return response.action_id;
  }

  const body: StartServiceActionRequest = {
    [key]: { service_id: resolveVariable(type, variableName) },
  };
  const response = await request<StartServiceActionResponse>(
    `${ACTIONS_URL}:startServiceAction`,
    body
  );

  return response[key]?.action_id;
};

export const getActionResult = async (
  actionId: string
): Promise<ActionResult> => {
  let delay = ACTION_POLL_INITIAL_DELAY_MS;
  let lastError = Messages.unknownError;

  for (let attempt = 1; attempt <= ACTION_POLL_ATTEMPTS; attempt++) {
    try {
      const result = await request<ActionResponse>(
        `${ACTIONS_URL}/${actionId}`
      );

      if (result.done || result.error) {
        return { value: result.output ?? '', error: result.error ?? '' };
      }

      lastError = Messages.unknownError;
    } catch (error) {
      // Retrying a 4xx, such as an expired session or an unknown action, gets the same answer.
      if (error instanceof HttpError && error.status < 500) {
        return { value: null, error: error.message };
      }

      lastError = error instanceof Error ? error.message : String(error);
    }

    if (attempt < ACTION_POLL_ATTEMPTS) {
      await sleep(delay);
      delay *= 2;
    }
  }

  return { value: null, error: lastError };
};

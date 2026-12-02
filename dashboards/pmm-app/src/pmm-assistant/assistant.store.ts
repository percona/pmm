import { askAssistant } from './assistant.service';
import { AssistantResponse } from './assistant.types';

const RESULT_KEY_PREFIX = 'pmm-assistant-result:';

const pending = new Map<string, Promise<AssistantResponse>>();

const resultKey = (uid: string) => `${RESULT_KEY_PREFIX}${uid}`;

export const getPendingRequest = (uid: string): Promise<AssistantResponse> | undefined => (
  uid ? pending.get(uid) : undefined
);

export const getStoredResult = (uid: string): AssistantResponse | null => {
  if (!uid) {
    return null;
  }

  try {
    const raw = window.sessionStorage.getItem(resultKey(uid));

    return raw ? (JSON.parse(raw) as AssistantResponse) : null;
  } catch (e) {
    return null;
  }
};

const storeResult = (uid: string, result: AssistantResponse | null) => {
  try {
    if (result) {
      window.sessionStorage.setItem(resultKey(uid), JSON.stringify(result));
    } else {
      window.sessionStorage.removeItem(resultKey(uid));
    }
  } catch (e) {
    // The panel works without storage.
  }
};

// Starts the request outside any panel instance, so it survives the panel being remounted.
export const startRequest = (uid: string, prompt: string): Promise<AssistantResponse> => {
  if (!uid) {
    return askAssistant(prompt);
  }

  storeResult(uid, null);

  const request = askAssistant(prompt)
    .then((response) => {
      storeResult(uid, response);

      return response;
    })
    .finally(() => {
      pending.delete(uid);
    });

  pending.set(uid, request);

  return request;
};

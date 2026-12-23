// Test-only storage: the provider API key lives in this browser's localStorage.
const STORAGE_KEY = 'pmm.assistant.config';

// An empty effort leaves reasoning_effort out of the request, so the provider's default applies.
export const ASSISTANT_EFFORTS = ['', 'low', 'medium', 'high'] as const;

export type AssistantEffort = (typeof ASSISTANT_EFFORTS)[number];

export interface AssistantConfig {
  // Root of an OpenAI-compatible API, the part before /chat/completions.
  baseUrl: string;
  apiKey: string;
  model: string;
  effort: AssistantEffort;
}

export const DEFAULT_ASSISTANT_CONFIG: AssistantConfig = {
  baseUrl: 'https://openrouter.ai/api/v1',
  apiKey: '',
  model: '',
  effort: '',
};

export const isValidBaseUrl = (value: string) => {
  try {
    const { protocol } = new URL(value);
    return protocol === 'https:' || protocol === 'http:';
  } catch {
    return false;
  }
};

export const isAssistantConfigured = (config: AssistantConfig) =>
  isValidBaseUrl(config.baseUrl) && config.model !== '';

const stringOr = (value: unknown, fallback: string) =>
  typeof value === 'string' ? value : fallback;

export const loadAssistantConfig = (): AssistantConfig => {
  try {
    const stored: Partial<Record<keyof AssistantConfig, unknown>> = JSON.parse(
      window.localStorage.getItem(STORAGE_KEY) ?? '{}'
    );
    return {
      baseUrl: stringOr(stored.baseUrl, DEFAULT_ASSISTANT_CONFIG.baseUrl),
      apiKey: stringOr(stored.apiKey, DEFAULT_ASSISTANT_CONFIG.apiKey),
      model: stringOr(stored.model, DEFAULT_ASSISTANT_CONFIG.model),
      effort: ASSISTANT_EFFORTS.includes(stored.effort as AssistantEffort)
        ? (stored.effort as AssistantEffort)
        : DEFAULT_ASSISTANT_CONFIG.effort,
    };
  } catch {
    return DEFAULT_ASSISTANT_CONFIG;
  }
};

export const saveAssistantConfig = (config: AssistantConfig) => {
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(config));
  } catch {
    // Storage can be blocked; the config then lasts until the page reloads.
  }
};

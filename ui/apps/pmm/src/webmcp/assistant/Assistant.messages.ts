export const Messages = {
  title: 'PMM Assistant',
  subtitle: 'Uses the PMM tools of this tab',
  open: 'Open PMM Assistant',
  close: 'Close',
  settings: 'Assistant settings',
  newChat: 'New conversation',
  setupTitle: 'Connect a model',
  setupBody:
    'The assistant calls a model from this browser through any OpenAI-compatible API, such as OpenRouter, OpenAI or a local Ollama. Its settings are stored in this browser only.',
  setupAction: 'Set up',
  notConfigured: 'Set a base URL and a model in the assistant settings.',
  noTools: 'PMM tools are not available in this page. Turn on MCP in Settings.',
  badApiKey: (status: number) =>
    `The provider rejected the API key (HTTP ${status}). Check it in the assistant settings.`,
  apiError: (status: number | undefined, message: string) =>
    `Model provider error${status ? ` ${status}` : ''}: ${message}`,
  unreachable: (baseUrl: string) =>
    `Could not reach ${baseUrl}. Check the base URL, and that the provider accepts requests from browsers (CORS).`,
  refused: 'The provider filtered this answer.',
  maxTokens: 'The answer hit the length limit and was cut off.',
  tooManySteps: (steps: number) =>
    `Stopped after ${steps} tool calls. Ask again to continue.`,
  suggestions: [
    'What am I looking at?',
    'Which queries ran most often in this time range?',
    'Is anything alerting right now?',
  ],
  dialog: {
    title: 'Assistant settings',
    warning:
      'Test feature: the API key is stored unencrypted in this browser and sent directly to the provider.',
    baseUrl: 'Base URL',
    baseUrlHelp:
      'OpenAI-compatible API root, without /chat/completions. For example https://openrouter.ai/api/v1, https://api.openai.com/v1 or http://localhost:11434/v1.',
    baseUrlInvalid: 'Enter an http or https URL.',
    apiKey: 'API key',
    apiKeyHelp: 'Sent as a bearer token. Leave empty for a local server.',
    model: 'Model',
    modelHelp:
      "The provider's model id, such as a vendor/model slug on OpenRouter. Pick one that supports tool calling.",
    effort: 'Reasoning effort',
    effortDefault: 'Provider default',
    cancel: 'Cancel',
    save: 'Save',
    clear: 'Remove key',
  },
};

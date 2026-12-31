export const Messages = {
  tokens: (tokens: string) => `${tokens} tokens`,
  input: (tokens: string) => `Input: ${tokens} tokens`,
  inputCached: (tokens: string, cached: string) =>
    `Input: ${tokens} tokens, ${cached} of them from the provider's cache`,
  output: (tokens: string) => `Output: ${tokens} tokens`,
  unfinished:
    'This answer did not finish, so its last request can be missing here.',
  overLimit: (used: string, limit: string) =>
    `You used ${used} tokens today (UTC). The daily limit is ${limit}, but you can go on.`,
  refused: (limit: string, localTime?: string) =>
    `You reached the daily limit of ${limit} tokens. PMM answers no more questions until 00:00 UTC${localTime ? ` (${localTime} in your time zone)` : ''}.`,
};

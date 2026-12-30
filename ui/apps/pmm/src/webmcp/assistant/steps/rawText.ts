const toJson = (value: unknown) => JSON.stringify(value, null, 2) ?? '';

// A tool's input or output as text. The text of a /mcp result comes first, since JSON escapes its line breaks.
export const rawText = (value: unknown): string => {
  if (typeof value === 'string') {
    return value;
  }
  if (typeof value === 'object' && value !== null && 'text' in value) {
    const { text, ...rest } = value;
    if (typeof text === 'string') {
      return `${text}\n\n${toJson(rest)}`;
    }
  }
  return toJson(value);
};

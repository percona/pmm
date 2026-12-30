import { expect, it } from 'vitest';
import { rawText } from './rawText';

it.each([
  ['an object', { a: 1 }, '{\n  "a": 1\n}'],
  ['a string', 'Error: x', 'Error: x'],
  ['nothing', undefined, ''],
  [
    'a /mcp result',
    { text: 'line 1\nline 2', structured: { a: 1 } },
    'line 1\nline 2\n\n{\n  "structured": {\n    "a": 1\n  }\n}',
  ],
])('writes %s as text', (_name, value, text) => {
  expect(rawText(value)).toBe(text);
});

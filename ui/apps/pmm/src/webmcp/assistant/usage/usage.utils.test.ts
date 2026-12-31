import { expect, it } from 'vitest';
import { formatCost, formatTokens } from './usage.utils';

it.each([
  [0, '0'],
  [999, '999'],
  [1234, '1.23k'],
  [37_512, '37.5k'],
  [999_950, '1M'],
  [12_345_678, '12.3M'],
])('writes %d tokens in three digits', (tokens, text) => {
  expect(formatTokens(tokens)).toBe(text);
});

it.each([
  [0, '$0.00'],
  [0.00001234, '$0.000012'],
  [0.0028, '$0.0028'],
  [0.03, '$0.030'],
  [0.0999, '$0.10'],
  [0.3, '$0.30'],
  [1234.567, '$1,234.57'],
])('writes a cost of %d', (usd, text) => {
  expect(formatCost(usd)).toBe(text);
});

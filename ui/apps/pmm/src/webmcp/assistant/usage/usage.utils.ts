import { formatValue } from '../blocks/blocks.utils';

// Three digits, such as 37.5k.
export const formatTokens = (tokens: number) =>
  formatValue(Number(tokens.toPrecision(3)));

export const formatCount = (count: number) => count.toLocaleString('en');

const currency = { style: 'currency', currency: 'USD' } as const;
const cents = new Intl.NumberFormat('en', currency);
const fractions = new Intl.NumberFormat('en', {
  ...currency,
  minimumSignificantDigits: 2,
  maximumSignificantDigits: 2,
});

// In cents, and with two digits when those would say almost nothing.
export const formatCost = (usd: number) =>
  (usd > 0 && usd < 0.1 ? fractions : cents).format(usd);

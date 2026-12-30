import type { PageRange } from 'webmcp/assistant/pages/pageContent';

export const RANGE_PARAM = 'range';
export const HOME_RANGES = [
  '15m',
  '1h',
  '6h',
  '24h',
] as const satisfies readonly PageRange[];
export type HomeRange = (typeof HOME_RANGES)[number];

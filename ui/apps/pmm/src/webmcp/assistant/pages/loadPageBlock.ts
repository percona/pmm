import type { BlockSnapshot } from '../blocks/blocks.types';
import { loadBlock } from '../blocks/loadBlock';
import { parseBlock } from '../blocks/parseBlock';
import { failureReason } from '../blocks/showBlockTool';
import { type PageBlock, type PageRange, toLoadInput } from './pageContent';

export const PAGE_BLOCK_QUERY_KEY = ['assistant:page-block'] as const;

// The place and the width of a block don't count, so changing them loads nothing.
export const pageBlockKey = (
  item: PageBlock,
  range: PageRange,
  until = 'now'
) => [...PAGE_BLOCK_QUERY_KEY, item.id, toLoadInput(item, range), until];

interface LoadOptions {
  signal: AbortSignal;
  // The end of the period in RFC 3339; now by default.
  until?: string;
  getDatasourceUid: () => Promise<string>;
}

// Reads the data of a block of a page, as the signed-in user.
export const loadPageBlock = async (
  item: PageBlock,
  range: PageRange,
  { signal, until, getDatasourceUid }: LoadOptions
): Promise<BlockSnapshot> => {
  const { block, period } = parseBlock(
    toLoadInput(item, range),
    until ? new Date(until) : new Date()
  );
  try {
    return await loadBlock(block, { period, signal, getDatasourceUid });
  } catch (err) {
    throw failureReason(err);
  }
};

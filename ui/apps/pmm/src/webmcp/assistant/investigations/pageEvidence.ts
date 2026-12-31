import type { ChatMessage } from '@mui/x-chat/headless';
import { getMetricsDatasourceUid } from 'api/metrics';
import { z } from 'zod';
import type { BlockSnapshot } from '../blocks/blocks.types';
import { givenFields } from '../blocks/parseBlock';
import { loadPageBlock } from '../pages/loadPageBlock';
import {
  PAGE_RANGES,
  type PageBlock,
  type PageRange,
} from '../pages/pageContent';
import { isPageTool } from '../pages/toolNames';

const block = z.record(z.string(), z.unknown());

// What the page tools take: the blocks of a new page, or those to put on the open one.
const inputSchema = z.object({
  blocks: z.array(block).default([]),
  put: z.array(z.object({ block })).default([]),
});

// Of what they answer: the blocks that worked say what they show.
const outputSchema = z.object({
  range: z.enum(PAGE_RANGES),
  blocks: z.array(
    z.object({
      type: z.string(),
      title: z.unknown().optional(),
      shows: z.array(z.string()).optional(),
    })
  ),
});

interface PageBlockCall {
  toolCallId: string;
  item: PageBlock;
  range: PageRange;
  // When the answer was written.
  until?: string;
}

// The blocks with data that the answers put on pages. A list of problems is left out: PMM only knows those of now.
export const findPageBlocks = (messages: ChatMessage[]): PageBlockCall[] =>
  messages.flatMap(({ parts, createdAt }) =>
    parts.flatMap((part) => {
      if (part.type !== 'tool' || !isPageTool(part.toolInvocation.toolName)) {
        return [];
      }
      const { toolCallId, input, output } = part.toolInvocation;
      const { data: given } = inputSchema.safeParse(input);
      const { data: result } = outputSchema.safeParse(output);
      if (!given || !result) {
        return [];
      }
      const { range } = result;
      return [...given.blocks, ...given.put.map(({ block }) => block)]
        .map(givenFields)
        .filter(
          ({ type, title }) =>
            type !== 'problems' &&
            result.blocks.some(
              (shown) =>
                shown.shows && shown.type === type && shown.title === title
            )
        )
        .map((fields) => ({
          toolCallId,
          item: { ...fields, id: 'b' } as PageBlock,
          range,
          until: createdAt,
        }));
    })
  );

// Reads the data again for the period that each block showed then, as the signed-in user.
export const loadPageBlocks = async (
  calls: PageBlockCall[],
  signal: AbortSignal
) => {
  let uid: Promise<string> | undefined;
  const getDatasourceUid = () => (uid ??= getMetricsDatasourceUid());
  const results = await Promise.allSettled(
    calls.map(({ item, range, until }) =>
      loadPageBlock(item, range, { signal, until, getDatasourceUid })
    )
  );
  signal.throwIfAborted();

  const blocks = new Map<string, BlockSnapshot[]>();
  results.forEach((result, i) => {
    if (result.status === 'fulfilled') {
      const { toolCallId } = calls[i];
      blocks.set(toolCallId, [...(blocks.get(toolCallId) ?? []), result.value]);
    }
  });
  return {
    blocks,
    failed: results.filter(({ status }) => status === 'rejected').length,
  };
};

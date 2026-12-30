import type { ChatMessage } from '@mui/x-chat/headless';
import type { BlockSnapshot } from '../blocks/blocks.types';
import { SHOW_BLOCK_TOOL } from '../blocks/showBlockTool';
import { toBlockInput } from '../blocks/toBlockInput';
import {
  DEFAULT_PAGE_RANGE,
  MAX_PAGE_BLOCKS,
  MAX_PAGE_TEXT,
  PAGE_RANGES,
  type PageBlock,
  type PageContent,
} from './pageContent';
import {
  coveringRange,
  livePeriodMs,
  newText,
  rangeMs,
  withoutPageRange,
} from './pageEdits';

type AnswerPart = { text: string } | { block: Record<string, unknown> };

const partsOf = ({ parts }: ChatMessage) => {
  const all: AnswerPart[] = [];
  for (const part of parts) {
    const last = all.at(-1);
    if (part.type === 'text' && part.text.trim()) {
      const text = part.text.trim();
      if (last && 'text' in last) {
        last.text += `\n\n${text}`;
      } else {
        all.push({ text });
      }
    } else if (
      part.type === 'tool' &&
      part.toolInvocation.toolName === SHOW_BLOCK_TOOL &&
      part.toolInvocation.output
    ) {
      all.push({
        block: toBlockInput(part.toolInvocation.output as BlockSnapshot),
      });
    }
  }
  return all;
};

// Pieces that fit in a text of a page, cut between paragraphs where there are any.
const splitText = (text: string): string[] => {
  if (text.length <= MAX_PAGE_TEXT) {
    return [text];
  }
  const cut = text.lastIndexOf('\n\n', MAX_PAGE_TEXT);
  const end = cut > 0 ? cut : MAX_PAGE_TEXT;
  return [text.slice(0, end), ...splitText(text.slice(end).trim())];
};

const mostCommon = (values: number[]) => {
  const count = (value: number) =>
    values.filter((other) => other === value).length;
  return values.reduce<number | undefined>(
    (best, value) =>
      best === undefined || count(value) > count(best) ? value : best,
    undefined
  );
};

const rangeOf = (blocks: Record<string, unknown>[]) => {
  const periods = blocks
    .filter(({ type }) => type !== 'problems')
    .flatMap((block) => livePeriodMs(block) ?? []);
  const lengths = PAGE_RANGES.map(rangeMs);
  const period =
    mostCommon(periods.filter((ms) => lengths.includes(ms))) ??
    mostCommon(periods);
  return period === undefined ? DEFAULT_PAGE_RANGE : coveringRange(period);
};

export const hasBlock = (message: ChatMessage) =>
  partsOf(message).some((part) => 'block' in part);

// The texts and the blocks of an answer as a page, without the model.
export const answerToPage = (
  message: ChatMessage
): { content: PageContent; isCut: boolean } => {
  const parts = partsOf(message).flatMap((part): AnswerPart[] =>
    'text' in part ? splitText(part.text).map((text) => ({ text })) : [part]
  );
  const range = rangeOf(
    parts.flatMap((part) => ('block' in part ? [part.block] : []))
  );
  const writtenAt = message.createdAt ?? new Date().toISOString();
  return {
    content: {
      range,
      blocks: parts.slice(0, MAX_PAGE_BLOCKS).map((part, i) => {
        const id = `b${i + 1}`;
        return 'text' in part
          ? newText({ id }, part.text, writtenAt)
          : ({ ...withoutPageRange(part.block, range), id } as PageBlock);
      }),
    },
    isCut: parts.length > MAX_PAGE_BLOCKS,
  };
};

import type { ChatMessage, ChatMessagePart } from '@mui/x-chat/headless';
import { describe, expect, it } from 'vitest';
import type { BlockSnapshot } from '../blocks/blocks.types';
import { problems, stat, topQueries } from '../blocks/testSnapshots';
import { answerToPage, hasBlock } from './answerToPage';
import { parsePageContent } from './pageContent';

const HOUR_MS = 3_600_000;
const END = Date.parse(stat.to);

const text = (text: string): ChatMessagePart => ({ type: 'text', text });
const tool = (toolName: string, output?: unknown): ChatMessagePart => ({
  type: 'tool',
  toolInvocation: {
    toolCallId: crypto.randomUUID(),
    toolName,
    state: 'output-available',
    output,
  },
});
const block = (snapshot: BlockSnapshot) => tool('pmm_ui_show_block', snapshot);
const lasting = (hours: number) =>
  block({ ...stat, from: new Date(END - hours * HOUR_MS).toISOString() });

const answer = (...parts: ChatMessagePart[]): ChatMessage => ({
  id: 'a1',
  role: 'assistant',
  createdAt: '2026-12-30T14:06:00Z',
  parts,
});

const pageOf = (...parts: ChatMessagePart[]) => {
  const { content, isCut } = answerToPage(answer(...parts));
  // What the page view reads.
  return { ...parsePageContent(JSON.stringify(content)), isCut };
};

describe('answerToPage', () => {
  it('keeps the texts and the blocks in their order, and leaves out the steps', () => {
    const { blocks } = pageOf(
      text('First.'),
      tool('pmm_top_queries', { rows: [] }),
      text('Second.'),
      block(stat),
      text(' '),
      block(topQueries),
      text('Last.')
    );

    expect(blocks).toMatchObject([
      {
        id: 'b1',
        type: 'text',
        text: 'First.\n\nSecond.',
        written_at: '2026-12-30T14:06:00Z',
      },
      { id: 'b2', type: 'stat', title: stat.title, query: 'up' },
      { id: 'b3', type: 'top_queries' },
      { id: 'b4', type: 'text', text: 'Last.' },
    ]);
  });

  it('takes the most common live period as the range, and other blocks keep theirs', () => {
    const { range, blocks } = pageOf(
      lasting(1),
      lasting(6),
      lasting(6),
      // More common, but not a range of a page.
      lasting(2),
      lasting(2),
      lasting(2)
    );

    expect(range).toBe('6h');
    expect(blocks).toMatchObject(
      [
        'now-3600s',
        undefined,
        undefined,
        'now-7200s',
        'now-7200s',
        'now-7200s',
      ].map((from) => (from ? { period_from: from } : {}))
    );
    expect(blocks[1]).not.toHaveProperty('period_from');
    expect(blocks[1]).not.toHaveProperty('period_to');
  });

  it.each([
    ['the next longer range', [lasting(2)], '6h'],
    ['the longest range', [lasting(24 * 30)], '7d'],
    ['one hour without a live period', [block(problems)], '1h'],
  ])('takes %s when no block has the period of one', (_, parts, range) => {
    expect(pageOf(...parts).range).toBe(range);
  });

  it('keeps both ends of a period that is over', () => {
    const past = { ...stat, fetchedAt: '2026-12-31T14:05:00Z' };

    expect(pageOf(block(past)).blocks[0]).toMatchObject({
      period_from: stat.from,
      period_to: stat.to,
    });
  });

  it('gives problems no period', () => {
    const now = problems.fetchedAt;
    const [item] = pageOf(
      block({ ...problems, from: now, to: now } as BlockSnapshot)
    ).blocks;

    expect(item).toMatchObject({ type: 'problems' });
    expect(item).not.toHaveProperty('period_from');
    expect(item).not.toHaveProperty('period_to');
  });

  it('cuts a long text between paragraphs, and a long answer at the end', () => {
    const paragraph = 'x'.repeat(3000);
    const { blocks, isCut } = pageOf(
      text(`${paragraph}\n\n${paragraph}`),
      ...Array.from({ length: 11 }, () => block(stat))
    );

    expect(blocks.slice(0, 3)).toMatchObject([
      { text: paragraph },
      { text: paragraph },
      { type: 'stat' },
    ]);
    expect(blocks).toHaveLength(12);
    expect(isCut).toBe(true);
  });
});

it('finds only blocks that were drawn', () => {
  expect(hasBlock(answer(text('No.'), tool('pmm_ui_show_block')))).toBe(false);
  expect(hasBlock(answer(block(stat)))).toBe(true);
});

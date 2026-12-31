import type { ChatMessage, ChatMessagePart } from '@mui/x-chat/headless';
import { queryInstant, queryRange } from 'api/metrics';
import { beforeEach, expect, it, vi } from 'vitest';
import { CREATE_PAGE_TOOL, EDIT_PAGE_TOOL } from '../pages/toolNames';
import { findPageBlocks, loadPageBlocks } from './pageEvidence';

vi.mock('api/metrics', () => ({
  getMetricsDatasourceUid: vi.fn(async () => 'uid1'),
  queryInstant: vi.fn(),
  queryRange: vi.fn(),
}));

const AT = '2026-12-30T14:06:00.000Z';
const uptime = { type: 'stat', title: 'Uptime', query: 'up' };
const load = { type: 'stat', title: 'Load', query: 'node_load1' };
const { signal } = new AbortController();

const answer = (
  toolName: string,
  input: object,
  output: object
): ChatMessage => ({
  id: 'a1',
  role: 'assistant',
  createdAt: AT,
  parts: [
    {
      type: 'tool',
      toolInvocation: {
        toolCallId: 't1',
        toolName,
        state: 'output-available',
        input,
        output,
      },
    } as ChatMessagePart,
  ],
});

const shown = ({ type, title }: typeof uptime) => ({
  id: 'b1',
  type,
  title,
  shows: ['42'],
});

beforeEach(() => {
  vi.mocked(queryInstant)
    .mockReset()
    .mockResolvedValue([{ labels: {}, value: 42 }]);
  vi.mocked(queryRange).mockReset().mockResolvedValue([]);
});

it('finds the blocks of a new page that showed data', () => {
  const calls = findPageBlocks([
    answer(
      CREATE_PAGE_TOOL,
      {
        range: '6h',
        blocks: [
          { type: 'text', text: 'Why it is slow' },
          { ...uptime, unit: '', width: 'half' },
          load,
          { type: 'problems', title: 'Problems' },
        ],
      },
      {
        range: '6h',
        blocks: [
          { id: 'b1', type: 'text' },
          shown(uptime),
          // It has no data, so it shows nothing.
          { id: 'b3', type: 'stat', title: 'Load' },
          { ...shown(uptime), type: 'problems', title: 'Problems' },
        ],
      }
    ),
  ]);

  expect(calls).toEqual([
    {
      toolCallId: 't1',
      item: { ...uptime, width: 'half', id: 'b' },
      range: '6h',
      until: AT,
    },
  ]);
});

it('finds only what an edit put on the page', () => {
  const calls = findPageBlocks([
    answer(
      EDIT_PAGE_TOOL,
      { put: [{ block: load }], remove: ['b4'] },
      { range: '1h', blocks: [shown(uptime), shown(load)] }
    ),
  ]);

  expect(calls.map(({ item }) => item.title)).toEqual(['Load']);
});

it.each([
  ['another tool', 'pmm_ui_show_block', { range: '1h', blocks: [] }],
  ['a page tool without a page', CREATE_PAGE_TOOL, { error: 'failed' }],
])('finds nothing in %s', (_, tool, output) => {
  expect(findPageBlocks([answer(tool, { blocks: [uptime] }, output)])).toEqual(
    []
  );
});

it('loads the blocks for the time of the answer, and counts what fails', async () => {
  const call = {
    toolCallId: 't1',
    range: '6h',
    until: AT,
  } as const;

  const { blocks, failed } = await loadPageBlocks(
    [
      { ...call, item: { ...uptime, id: 'b' } },
      { ...call, item: { type: 'stat', title: 'No query', id: 'b' } },
    ],
    signal
  );

  expect(blocks.get('t1')).toMatchObject([
    {
      type: 'stat',
      title: 'Uptime',
      from: '2026-12-30T08:06:00.000Z',
      to: AT,
      data: { value: 42 },
    },
  ]);
  expect(failed).toBe(1);
});

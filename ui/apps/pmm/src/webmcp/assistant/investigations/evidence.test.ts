import type { ChatMessage, ChatMessagePart } from '@mui/x-chat/headless';
import { describe, expect, it } from 'vitest';
import { problems, stat, topQueries } from '../blocks/testSnapshots';
import {
  evidenceForUpdate,
  type EvidenceItem,
  type EvidenceStep,
  evidenceFromMessages,
  parseEvidence,
  toEvidenceJson,
} from './evidence';

const AT = '2026-12-30T14:06:00.000Z';

let calls = 0;
const call = (toolName: string, outcome: object, input: object = {}) =>
  ({
    type: 'tool',
    toolInvocation: { toolCallId: `c${calls++}`, toolName, input, ...outcome },
  }) as ChatMessagePart;

const done = (output: unknown) => ({ state: 'output-available', output });

const answer = (...parts: ChatMessagePart[]): ChatMessage => ({
  id: 'a1',
  role: 'assistant',
  createdAt: AT,
  parts,
});

const topQueriesCall = call(
  'pmm_top_queries',
  done({ text: 'text', structured: { rows: [{ query: 'SELECT 1' }] } }),
  { service_name: 'db1', period_from: 'now-6h' }
);

const step = {
  type: 'step',
  at: AT,
  label: 'Read metrics',
  state: 'done',
  code: 'up',
  input: '{}',
  output: '[]',
};

describe('evidenceFromMessages', () => {
  it('keeps the blocks and the calls that read data, in their order', () => {
    const evidence = evidenceFromMessages([
      { id: 'u1', role: 'user', parts: [{ type: 'text', text: 'Why?' }] },
      answer(
        topQueriesCall,
        call('pmm_ui_show_block', done(topQueries)),
        call('pmm_ui_navigate', done({ ok: true })),
        call('pmm_ui_find_investigations', done({ investigations: [] })),
        call('pmm_query_metrics', { state: 'output-error', errorText: 'no' }),
        call('pmm_ui_show_block', { state: 'output-error', errorText: 'no' }),
        { type: 'text', text: 'Because.' }
      ),
    ]);

    expect(evidence).toEqual([
      expect.objectContaining({
        type: 'step',
        at: AT,
        label: 'Looked up the top queries of db1',
        state: 'done',
        input: expect.stringContaining('"service_name": "db1"'),
        output: expect.stringContaining('SELECT 1'),
      }),
      { type: 'block', snapshot: topQueries },
    ]);
  });

  it('cuts a long output', () => {
    const [item] = evidenceFromMessages([
      answer(
        call('pmm_query_metrics', done({ text: 'x'.repeat(50_000) }), {
          query: 'up',
        })
      ),
    ]);

    expect(item).toMatchObject({ type: 'step' });
    expect(JSON.stringify(item).length).toBeLessThan(11_000);
  });

  it('puts the blocks of a page where the page was made', () => {
    const page = call('pmm_ui_create_page', done({ page_id: 'p1' }));
    const { toolCallId } = (
      page as ChatMessagePart & { toolInvocation: { toolCallId: string } }
    ).toolInvocation;

    expect(
      evidenceFromMessages(
        [answer(page, call('pmm_ui_show_block', done(problems)))],
        { pageBlocks: new Map([[toolCallId, [stat, topQueries]]]) }
      )
    ).toEqual(
      [stat, topQueries, problems].map((snapshot) => ({
        type: 'block',
        snapshot,
      }))
    );
  });

  it('reads back what it wrote', () => {
    const evidence = evidenceFromMessages([
      answer(
        topQueriesCall,
        call('pmm_ui_show_block', done(stat)),
        call('pmm_ui_show_block', done(problems))
      ),
    ]);

    // toEqual ignores the keys that JSON leaves out for being undefined.
    expect(parseEvidence(toEvidenceJson(evidence, 2))).toEqual({
      items: evidence,
      answers: 2,
      unreadable: [],
    });
    expect(evidence).toHaveLength(3);
  });
});

describe('evidenceForUpdate', () => {
  const block = (snapshot: typeof stat): EvidenceItem => ({
    type: 'block',
    snapshot,
  });
  const stepOf = (label: string, output = '[]') =>
    ({ ...step, label, output }) as EvidenceItem;

  it('takes what is saved and the newer blocks, and leaves the rest to choose', () => {
    const savedStep = stepOf('A', 'then');
    const savedBlock = block(stat);
    const elsewhere = stepOf('Of no answer');
    const leftOut = stepOf('B');
    const newBlock = { type: 'block', snapshot: problems } as EvidenceItem;
    const newStep = stepOf('C');

    const { items, chosen } = evidenceForUpdate(
      [savedStep, savedBlock, elsewhere],
      [
        leftOut,
        stepOf('A', 'read again'),
        // The same chart, with the data of another time.
        block({
          ...stat,
          from: '2026-12-29T08:05:00.000Z',
          to: '2026-12-29T14:05:00.000Z',
        }),
      ],
      [newStep, newBlock]
    );

    expect(items).toEqual([
      elsewhere,
      leftOut,
      savedStep,
      savedBlock,
      newStep,
      newBlock,
    ]);
    expect(chosen).toEqual([savedStep, savedBlock, elsewhere, newBlock]);
  });
});

describe('parseEvidence', () => {
  it('knows no answers of an investigation that does not say', () => {
    expect(parseEvidence(JSON.stringify([step]))).toEqual({
      items: [step],
      answers: 0,
      unreadable: [],
    });
  });

  it('leaves out what it does not know, and counts it', () => {
    const { items, unreadable } = parseEvidence(
      JSON.stringify([
        step,
        { type: 'video' },
        { type: 'block', snapshot: { ...stat, data: { value: '<b>' } } },
        { ...step, state: 'running' },
        { ...step, output: { html: '<b>' } },
        { type: 'block', snapshot: stat },
      ])
    );

    expect(items).toEqual([step, { type: 'block', snapshot: stat }]);
    expect(unreadable).toHaveLength(4);
  });

  it.each([
    'javascript:alert(1)',
    'https://evil.example/x',
    '//evil.example/x',
    '/.//evil.example/x',
    'data:text/html,x',
  ])('drops a link to %s, and keeps the step', (path) => {
    const { items, unreadable } = parseEvidence(
      JSON.stringify([{ ...step, page: { label: 'Open', path } }])
    );

    const [item] = items as EvidenceStep[];
    const page = item.page && 'path' in item.page ? item.page.path : '/';
    // Of a link to another host, only the path stays, on this PMM.
    expect(page).toMatch(/^\/(?!\/)/);
    expect(page).not.toContain('evil');
    expect(unreadable).toEqual([]);
  });

  it('keeps a link to a page of PMM', () => {
    const page = { label: 'Open', path: '/graph/d/x?from=1' };

    expect(
      parseEvidence(JSON.stringify([{ ...step, page }])).items
    ).toMatchObject([{ page }]);
  });
});

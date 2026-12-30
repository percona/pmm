import type { ChatMessage, ChatMessagePart } from '@mui/x-chat/headless';
import { describe, expect, it } from 'vitest';
import { problems, stat, topQueries } from '../blocks/testSnapshots';
import {
  type EvidenceStep,
  evidenceFromMessages,
  parseEvidence,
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

  it('reads back what it wrote', () => {
    const evidence = evidenceFromMessages([
      answer(
        topQueriesCall,
        call('pmm_ui_show_block', done(stat)),
        call('pmm_ui_show_block', done(problems))
      ),
    ]);

    // toEqual ignores the keys that JSON leaves out for being undefined.
    expect(parseEvidence(JSON.stringify(evidence))).toEqual({
      items: evidence,
      unreadable: 0,
    });
    expect(evidence).toHaveLength(3);
  });
});

describe('parseEvidence', () => {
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
    expect(unreadable).toBe(4);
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
    expect(unreadable).toBe(0);
  });

  it('keeps a link to a page of PMM', () => {
    const page = { label: 'Open', path: '/graph/d/x?from=1' };

    expect(
      parseEvidence(JSON.stringify([{ ...step, page }])).items
    ).toMatchObject([{ page }]);
  });
});

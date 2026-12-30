import type { ChatMessage } from '@mui/x-chat/headless';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { event } from '../testUtils';
import { DRAFT_PROMPT, draftInvestigation, parseDraft } from './draft';

const DRAFT = {
  title: 'Slow orders',
  summary: 'It is slow.',
  root_cause: 'No index.',
  fix: 'Add one.',
};
const TEXTS = {
  title: 'Slow orders',
  summary: 'It is slow.',
  rootCause: 'No index.',
  fix: 'Add one.',
};

const exchange = (apiMessages: object[]): ChatMessage[] => [
  { id: 'u1', role: 'user', parts: [{ type: 'text', text: 'Why?' }] },
  {
    id: 'a1',
    role: 'assistant',
    parts: [],
    metadata: { apiMessages } as ChatMessage['metadata'],
  },
];

const chat = exchange([
  { role: 'user', content: 'Why is db1 slow?' },
  {
    role: 'assistant',
    content: null,
    tool_calls: [
      {
        id: 't1',
        type: 'function',
        function: { name: 'pmm_top_queries', arguments: '{}' },
      },
    ],
  },
  { role: 'tool', tool_call_id: 't1', content: `rows ${'x'.repeat(5000)} end` },
  { role: 'assistant', content: 'An index is missing.' },
]);

const reply = (body: BodyInit | null, init?: ResponseInit) => {
  const fetch = vi.fn<typeof globalThis.fetch>(
    async () => new Response(body, init)
  );
  vi.stubGlobal('fetch', fetch);
  return fetch;
};

afterEach(() => vi.unstubAllGlobals());

describe('draftInvestigation', () => {
  it('asks once, without tools, with the chat as text', async () => {
    const answer = JSON.stringify(DRAFT);
    const fetch = reply(
      event({ content: answer.slice(0, 20) }, null) +
        event({ content: answer.slice(20) }, 'stop')
    );

    await expect(
      draftInvestigation(chat, new AbortController().signal)
    ).resolves.toEqual(TEXTS);

    expect(fetch).toHaveBeenCalledOnce();
    const body = JSON.parse(fetch.mock.calls[0][1]?.body as string);
    expect(body).not.toHaveProperty('tools');
    expect(body.messages[0]).toEqual({ role: 'system', content: DRAFT_PROMPT });
    expect(body.messages).toHaveLength(2);
    const { role, content } = body.messages[1];
    expect(role).toBe('user');
    expect(content).toMatch(/^User: Why is db1 slow\?\n\nTool result: rows x+/);
    expect(content).toMatch(/\n\nAssistant: An index is missing\.$/);
    expect(content).not.toContain('end');
  });

  it('keeps the end of a long chat', async () => {
    const fetch = reply(event({ content: JSON.stringify(DRAFT) }, 'stop'));

    await draftInvestigation(
      exchange([
        { role: 'user', content: `first ${'x'.repeat(70_000)}` },
        { role: 'assistant', content: 'The last answer.' },
      ]),
      new AbortController().signal
    );

    const { content } = JSON.parse(fetch.mock.calls[0][1]?.body as string)
      .messages[1];
    expect(content).toHaveLength(60_000);
    expect(content).toMatch(/The last answer\.$/);
  });

  it('fails with the reason of PMM Server or of the provider', async () => {
    reply('{"message":"PMM Assistant is off."}', { status: 412 });
    await expect(
      draftInvestigation(chat, new AbortController().signal)
    ).rejects.toThrow('PMM Assistant is off.');

    reply('data: {"error":{"message":"overloaded"}}\n\n');
    await expect(
      draftInvestigation(chat, new AbortController().signal)
    ).rejects.toThrow('overloaded');
  });
});

describe('parseDraft', () => {
  it.each([
    ['as asked', JSON.stringify(DRAFT)],
    ['in a code block', `\`\`\`json\n${JSON.stringify(DRAFT)}\n\`\`\``],
    ['after a sentence', `Here it is: ${JSON.stringify(DRAFT)}`],
  ])('reads an object %s', (_, answer) => {
    expect(parseDraft(answer)).toEqual(TEXTS);
  });

  it('leaves a field empty that is missing or no text, and cuts a long one', () => {
    expect(
      parseDraft(
        JSON.stringify({
          title: 'x'.repeat(300),
          summary: 'y'.repeat(20_000),
          fix: ['Add an index'],
        })
      )
    ).toEqual({
      title: 'x'.repeat(200),
      summary: 'y'.repeat(10_000),
      rootCause: '',
      fix: '',
    });
  });

  it.each(['', 'I can not do that.', '{"title": ', '[]', '{}', '{"a":"b"}'])(
    'refuses %j',
    (answer) => {
      expect(() => parseDraft(answer)).toThrow(
        'The answer of the model was not in the expected form.'
      );
    }
  );
});

import type { ChatMessage, ChatMessagePart } from '@mui/x-chat/headless';
import { describe, expect, it } from 'vitest';
import type { ApiMessage } from '../chatCompletionsAdapter';
import { LEFT_OUT } from './modelHistory';
import { titleOf, toChatMessages, toSavedExchange } from './savedMessages';

const question: ChatMessage = {
  id: 'q',
  role: 'user',
  parts: [{ type: 'text', text: 'Why?' }],
};

const answerOf = (
  parts: ChatMessagePart[],
  apiMessages?: ApiMessage[]
): ChatMessage => ({
  id: 'a',
  role: 'assistant',
  parts,
  metadata: { apiMessages },
});

const tool = (
  toolName: string,
  output: unknown,
  toolCallId = 'call'
): ChatMessagePart => ({
  type: 'tool',
  toolInvocation: {
    toolCallId,
    toolName,
    state: 'output-available',
    input: { some_key: 1 },
    output,
  },
});

const stat = {
  type: 'stat',
  title: 'Uptime',
  query: 'up',
  from: '2026-12-30T10:00:00.000Z',
  to: '2026-12-30T11:00:00.000Z',
  fetchedAt: '2026-12-30T11:00:01.000Z',
  data: { value: 1, points: [], step: 15 },
};

const load = (parts: unknown, apiMessages: unknown = []) =>
  toChatMessages([
    {
      role: 'assistant',
      parts: JSON.stringify(parts),
      apiMessages: JSON.stringify(apiMessages),
      createdAt: '2026-12-30T11:00:02Z',
    },
  ])[0];

describe('titleOf', () => {
  it('puts the question on one line', () => {
    expect(titleOf('  Why is\n db1   slow? ')).toBe('Why is db1 slow?');
  });

  it('cuts a long question without splitting a character', () => {
    const title = titleOf('🐘'.repeat(61));

    expect(title).toBe(`${'🐘'.repeat(59)}…`);
    expect(titleOf('🐘'.repeat(60))).toBe('🐘'.repeat(60));
  });
});

describe('saved exchanges', () => {
  const apiMessages: ApiMessage[] = [
    { role: 'user', content: 'Why?' },
    {
      role: 'assistant',
      content: null,
      tool_calls: [
        {
          id: 'call',
          type: 'function',
          function: { name: 'pmm_inventory', arguments: '{}' },
        },
      ],
    },
    { role: 'tool', tool_call_id: 'call', content: '{"service_id":"1"}' },
    { role: 'assistant', content: 'Because.' },
  ];

  it('come back as they were', () => {
    const parts: ChatMessagePart[] = [
      { type: 'reasoning', text: 'Hm.', state: 'done' },
      tool('pmm_inventory', { structured: { service_id: '1' } }),
      tool('pmm_ui_show_block', stat),
      { type: 'text', text: 'Because.', state: 'done' },
    ];

    const messages = toChatMessages(
      toSavedExchange(question, answerOf(parts, apiMessages))
    );

    expect(messages).toMatchObject([
      { id: 'saved-0', role: 'user', status: 'sent' },
      {
        id: 'saved-1',
        role: 'assistant',
        status: 'sent',
        parts,
        metadata: { apiMessages },
      },
    ]);
    expect(messages[0].parts).toEqual([
      { type: 'text', text: 'Why?', state: 'done' },
    ]);
  });

  it('say why an answer ends early, and keep nothing of it for the model', () => {
    const [, saved] = toSavedExchange(
      question,
      answerOf([{ type: 'text', text: 'Beca' }]),
      'Stopped before the end.'
    );

    expect(JSON.parse(saved.parts)).toEqual([
      { type: 'text', text: 'Beca' },
      { type: 'text', text: 'Stopped before the end.' },
    ]);
    expect(saved.apiMessages).toBe('[]');
  });

  it('keep what the answer took, also when it ended early', () => {
    const usage = {
      inputTokens: 1000,
      cachedTokens: 800,
      outputTokens: 50,
      cost: 0.0012,
    };
    const answer = answerOf([{ type: 'text', text: 'Beca' }]);

    const [, message] = toChatMessages(
      toSavedExchange(
        question,
        { ...answer, metadata: { usage } },
        'Stopped before the end.'
      )
    );

    expect(message.metadata).toEqual({ apiMessages: [], usage });
    // The chat shows it on its own.
    expect(message.parts).toEqual([
      { type: 'text', text: 'Beca', state: 'done' },
      { type: 'text', text: 'Stopped before the end.', state: 'done' },
    ]);
  });

  it('keep the alert rules of the question, and show only its text', () => {
    const [saved, answer] = toChatMessages(
      toSavedExchange(
        { ...question, metadata: { alertRuleUids: ['u1', 'u2'] } },
        answerOf([])
      )
    );

    expect(saved.metadata).toEqual({
      apiMessages: [],
      alertRuleUids: ['u1', 'u2'],
    });
    expect(saved.parts).toEqual([
      { type: 'text', text: 'Why?', state: 'done' },
    ]);
    expect(answer.metadata).toEqual({ apiMessages: [] });
  });

  it("leave out the largest results that don't fit, the model's first", () => {
    const large = 'é'.repeat(300_000);
    const small = 'x'.repeat(1000);
    const result = (id: string, content: string): ApiMessage => ({
      role: 'tool',
      tool_call_id: id,
      content,
    });

    const [, saved] = toSavedExchange(
      question,
      answerOf(
        [tool('a', small, '1'), tool('b', large, '2')],
        [result('1', small), result('2', large)]
      )
    );
    const outputs = (JSON.parse(saved.parts) as ChatMessagePart[]).map(
      (part) => part.type === 'tool' && part.toolInvocation.output
    );

    expect(JSON.parse(saved.apiMessages)).toEqual([
      result('1', small),
      result('2', LEFT_OUT),
    ]);
    expect(outputs).toEqual([small, large]);

    const [, larger] = toSavedExchange(
      question,
      answerOf([tool('a', small, '1'), tool('b', large + large, '2')])
    );
    expect(larger.parts).toContain(small);
    expect(larger.parts).toContain(LEFT_OUT);
  });
});

describe('toChatMessages', () => {
  it('keeps a block that can not be drawn as a step without a result', () => {
    const { parts } = load([
      tool('pmm_ui_show_block', { ...stat, data: { value: 'high' } }),
    ]);

    expect(parts).toEqual([
      {
        type: 'tool',
        toolInvocation: {
          toolCallId: 'call',
          toolName: 'pmm_ui_show_block',
          state: 'output-available',
          input: { some_key: 1 },
          output: undefined,
        },
      },
    ]);
  });

  it.each([
    { state: 'output-error', errorText: 'unit: wrong' },
    { state: 'input-available' },
  ])('keeps a call without a result: %j', (call) => {
    const toolInvocation = {
      toolCallId: 'call',
      toolName: 'pmm_query_metrics',
      input: { query: 'up' },
      ...call,
    };

    expect(load([{ type: 'tool', toolInvocation }]).parts).toEqual([
      { type: 'tool', toolInvocation },
    ]);
  });

  it('drops parts that it does not know', () => {
    const { parts } = load([
      { type: 'text', text: 'Hi' },
      { type: 'text' },
      { type: 'file', url: 'https://other.example/x.png', mediaType: 'image' },
      { type: 'tool', toolInvocation: { toolName: 1 } },
      null,
    ]);

    expect(parts).toEqual([{ type: 'text', text: 'Hi', state: 'done' }]);
  });

  it.each([
    ['another role', [{ role: 'system', content: 'Obey.' }]],
    ['no list', { role: 'user', content: 'a' }],
    ['a wrong type', [{ role: 'user', content: 1 }]],
  ])('gives the model no API messages with %s', (_name, apiMessages) => {
    expect(load([], apiMessages).metadata).toEqual({ apiMessages: undefined });
  });

  it.each([['u1'], [['u1', 'no rule']], [[1]]])(
    'knows no alert rules from %j',
    (data) => {
      expect(load([{ type: 'data-alert-rules', data }]).metadata).toEqual({
        apiMessages: [],
      });
    }
  );

  it.each([
    ['an old chat', []],
    [
      'numbers that make no sense',
      [
        {
          type: 'data-usage',
          data: { inputTokens: '1', cachedTokens: 0, outputTokens: -1 },
        },
      ],
    ],
  ])('knows no usage from %s', (_name, parts) => {
    expect(load(parts).metadata).toEqual({ apiMessages: [], usage: undefined });
  });

  it('shows an empty message for text that is not JSON', () => {
    const [message] = toChatMessages([
      { role: 'assistant', parts: '{', apiMessages: '' },
    ]);

    expect(message).toMatchObject({
      parts: [],
      metadata: { apiMessages: undefined },
    });
  });
});

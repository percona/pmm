import type { ChatMessage } from '@mui/x-chat/headless';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { event } from '../testUtils';
import {
  DRAFT_PROMPT,
  draftInvestigation,
  parseDraft,
  type SavedRecord,
  UPDATE_PROMPT,
} from './draft';
import { INVESTIGATION } from './testInvestigation';

const DRAFT = {
  title: 'Slow orders',
  summary: 'It is slow.',
  timeline: [{ time: '2026-12-30T14:05:00Z', text: 'The index was dropped.' }],
  root_cause: 'No index.',
  confidence: 'high',
  confidence_reason: 'The plan shows it.',
  fix: 'Add one.',
};
const CONTENT = {
  title: 'Slow orders',
  summary: 'It is slow.',
  timeline: [
    { time: '2026-12-30T14:05:00.000Z', text: 'The index was dropped.' },
  ],
  rootCause: 'No index.',
  confidence: 'high',
  confidenceReason: 'The plan shows it.',
  fix: 'Add one.',
};

const exchange = (
  apiMessages: object[],
  createdAt = '2026-12-30T14:10:00Z'
): ChatMessage[] => [
  { id: 'u1', role: 'user', parts: [{ type: 'text', text: 'Why?' }] },
  {
    id: 'a1',
    role: 'assistant',
    createdAt,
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

const options = () => ({
  timezone: 'America/New_York',
  signal: new AbortController().signal,
});

// What the model got, in the first request.
const sent = (fetch: ReturnType<typeof reply>) =>
  JSON.parse(fetch.mock.calls[0][1]?.body as string).messages.map(
    ({ content }: { content: string }) => content
  ) as [string, string];

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-12-30T15:00:00Z') });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('draftInvestigation', () => {
  it('asks once, without tools, with the chat as text', async () => {
    const answer = JSON.stringify(DRAFT);
    const fetch = reply(
      event({ content: answer.slice(0, 20) }, null) +
        event({ content: answer.slice(20) }, 'stop')
    );

    await expect(draftInvestigation(chat, options())).resolves.toEqual(CONTENT);

    expect(fetch).toHaveBeenCalledOnce();
    const body = JSON.parse(fetch.mock.calls[0][1]?.body as string);
    expect(body).not.toHaveProperty('tools');
    expect(body.messages[0]).toEqual({ role: 'system', content: DRAFT_PROMPT });
    expect(body.messages).toHaveLength(2);
    const { role, content } = body.messages[1];
    expect(role).toBe('user');
    expect(content).toMatch(
      /^It is 2026-12-30T10:00:00-05:00 in the time zone of the user, America\/New_York\.\n\nQuestion of 2026-12-30T09:10:00-05:00\n\nUser: Why is db1 slow\?\n\nTool result: rows x+/
    );
    expect(content).toMatch(/\n\nAssistant: An index is missing\.$/);
    expect(content).not.toContain('end');
  });

  it('gives the model the times of the chat in the time zone of the user', async () => {
    const fetch = reply(event({ content: JSON.stringify(DRAFT) }, 'stop'));

    await draftInvestigation(
      exchange([
        {
          role: 'tool',
          tool_call_id: 't1',
          content: 'at 2026-12-30T14:05:00Z',
        },
      ]),
      options()
    );

    expect(sent(fetch)[1]).toContain(
      'Tool result: at 2026-12-30T09:05:00-05:00'
    );
  });

  it('keeps the end of a long chat', async () => {
    const fetch = reply(event({ content: JSON.stringify(DRAFT) }, 'stop'));

    await draftInvestigation(
      exchange([
        { role: 'user', content: `first ${'x'.repeat(70_000)}` },
        { role: 'assistant', content: 'The last answer.' },
      ]),
      options()
    );

    const [now, transcript] = sent(fetch)[1].split(/(?<=New_York\.)\n\n/);
    expect(now).toMatch(/^It is 2026-12-30T10:00:00-05:00/);
    expect(transcript).toHaveLength(60_000);
    expect(transcript).toMatch(/The last answer\.$/);
  });

  it('fails with the reason of PMM Server or of the provider', async () => {
    reply('{"message":"PMM Assistant is off."}', { status: 412 });
    await expect(draftInvestigation(chat, options())).rejects.toThrow(
      'PMM Assistant is off.'
    );

    reply('data: {"error":{"message":"overloaded"}}\n\n');
    await expect(draftInvestigation(chat, options())).rejects.toThrow(
      'overloaded'
    );
  });
});

describe('draftInvestigation for an update', () => {
  const newer = exchange(
    [
      { role: 'user', content: 'And now?' },
      { role: 'assistant', content: 'It is fast again.' },
    ],
    '2026-12-30T14:50:00Z'
  );
  const investigation = {
    ...INVESTIGATION,
    timeline: [{ time: '2026-12-30T13:00:00Z', text: 'It got slow.' }],
    confidence: 'low' as const,
    confidenceReason: 'Only a guess.',
  };
  const saved: SavedRecord = { investigation, answers: 1 };

  it('starts from what is saved, and marks the newer answers', async () => {
    const fetch = reply(event({ content: JSON.stringify(DRAFT) }, 'stop'));

    await expect(
      draftInvestigation([...chat, ...newer], { ...options(), saved })
    ).resolves.toEqual(CONTENT);

    const [system, content] = sent(fetch);
    expect(system).toBe(UPDATE_PROMPT);
    const [, record, older, last] =
      /\n\nRecord: (.*)\n\nQuestion of 2026-12-30T09:10:00-05:00\n\n(.*)\n\n--- Newer answers ---\n\n(.*)$/s.exec(
        content
      ) ?? [];
    expect(JSON.parse(record)).toEqual({
      title: INVESTIGATION.title,
      summary: INVESTIGATION.summary,
      timeline: investigation.timeline,
      root_cause: INVESTIGATION.rootCause,
      confidence: 'low',
      confidence_reason: 'Only a guess.',
      fix: INVESTIGATION.fix,
    });
    expect(older).toMatch(/An index is missing\.$/);
    expect(last).toBe(
      'Question of 2026-12-30T09:50:00-05:00\n\nUser: And now?\n\nAssistant: It is fast again.'
    );
  });

  it('keeps what is saved where the model has nothing', async () => {
    reply(event({ content: '{"summary":"It was slow."}' }, 'stop'));

    await expect(
      draftInvestigation([...chat, ...newer], { ...options(), saved })
    ).resolves.toEqual({
      title: INVESTIGATION.title,
      summary: 'It was slow.',
      timeline: investigation.timeline,
      rootCause: INVESTIGATION.rootCause,
      confidence: 'low',
      confidenceReason: 'Only a guess.',
      fix: INVESTIGATION.fix,
    });
  });

  it('keeps no saved confidence for another root cause', async () => {
    reply(
      event(
        { content: '{"root_cause":"The disk is full.","confidence":"sure"}' },
        'stop'
      )
    );

    await expect(
      draftInvestigation([...chat, ...newer], { ...options(), saved })
    ).resolves.toMatchObject({
      rootCause: 'The disk is full.',
      confidence: '',
      confidenceReason: '',
    });
  });

  it('gives the model no texts that the user may not read any more', async () => {
    const fetch = reply(event({ content: JSON.stringify(DRAFT) }, 'stop'));

    await draftInvestigation([...chat, ...newer], {
      ...options(),
      saved: {
        ...saved,
        investigation: { ...investigation, beyondAccess: true },
      },
    });

    const [system, content] = sent(fetch);
    expect(system).toBe(DRAFT_PROMPT);
    expect(content).not.toMatch(/Record|orders|Newer answers/);
    expect(content).toContain('Assistant: It is fast again.');
  });
});

describe('parseDraft', () => {
  it.each([
    ['as asked', JSON.stringify(DRAFT)],
    ['in a code block', `\`\`\`json\n${JSON.stringify(DRAFT)}\n\`\`\``],
    ['after a sentence', `Here it is: ${JSON.stringify(DRAFT)}`],
  ])('reads an object %s', (_, answer) => {
    expect(parseDraft(answer)).toEqual(CONTENT);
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
      timeline: [],
      rootCause: '',
      confidence: '',
      confidenceReason: '',
      fix: '',
    });
  });

  it('drops bad events, and puts the others in the order of their times', () => {
    const { timeline } = parseDraft(
      JSON.stringify({
        ...DRAFT,
        timeline: [
          { time: '2026-12-30T14:05:00+02:00', text: ' Second\n one ' },
          { time: '2 hours ago', text: 'No time' },
          { time: '2026-12-30T14:05:00', text: 'No offset' },
          { time: '2026-12-30T12:00:00Z', text: ' ' },
          { time: '2026-12-30T12:00:00Z' },
          'an event',
          { time: '2026-12-30T11:00:00Z', text: 'x'.repeat(600) },
        ],
      })
    );

    expect(timeline).toEqual([
      { time: '2026-12-30T11:00:00.000Z', text: 'x'.repeat(500) },
      { time: '2026-12-30T12:05:00.000Z', text: 'Second one' },
    ]);
  });

  it('keeps 30 events at most', () => {
    const { timeline } = parseDraft(
      JSON.stringify({ ...DRAFT, timeline: Array(31).fill(DRAFT.timeline[0]) })
    );

    expect(timeline).toHaveLength(30);
  });

  it.each([
    ['High', 'high'],
    ['very high', ''],
    [3, ''],
  ])('reads the confidence %j as %j', (confidence, expected) => {
    const draft = parseDraft(JSON.stringify({ ...DRAFT, confidence }));

    expect(draft.confidence).toBe(expected);
    expect(draft.title).toBe('Slow orders');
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

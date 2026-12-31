import type { ChatMessage, ChatMessageChunk } from '@mui/x-chat/headless';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  AS_PAGE_NOTE,
  createChatCompletionsAdapter,
  type PanelTool,
  readEvents,
  SYSTEM_PROMPT,
  toOpenAiTool,
} from './chatCompletionsAdapter';
import type { AnswerData } from './history/modelHistory';

const pageTool = (name: string, inputSchema: object | null = null) =>
  ({
    name,
    title: name,
    description: `${name} description`,
    inputSchema,
    outputSchema: null,
    source: null,
    origin: 'https://pmm.test',
    annotations: null,
  }) as WebMCP.Tool;

const TIMEZONE = 'America/Montevideo';
const NOW = new Date('2026-12-31T01:31:00Z');
const asked = (question: string) =>
  `${question}\n\n(Asked at 2026-12-30T22:31:00-03:00, America/Montevideo.)`;

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

const userMessage = (text: string): ChatMessage => ({
  id: 'u1',
  role: 'user',
  parts: [{ type: 'text', text }],
});

const sse = (lines: string[]) =>
  new ReadableStream<Uint8Array>({
    start(controller) {
      const bytes = new TextEncoder().encode(lines.join(''));
      // Splits mid-line to exercise the line buffer.
      controller.enqueue(bytes.slice(0, 7));
      controller.enqueue(bytes.slice(7));
      controller.close();
    },
  });

const event = (data: object) => `data: ${JSON.stringify(data)}\n\n`;
const delta = (d: object, finish: string | null = null) =>
  event({ choices: [{ index: 0, delta: d, finish_reason: finish }] });

// One scripted model turn as a streamed response.
const reply = (...events: string[]) =>
  new Response(sse([...events, 'data: [DONE]\n\n']), { status: 200 });

const textReply = (text: string) =>
  reply(
    ': OPENROUTER PROCESSING\n\n',
    delta({ role: 'assistant', content: text.slice(0, 3) }),
    delta({ content: text.slice(3) }, 'stop')
  );

const toolReply = (id: string, name: string, args: string) =>
  reply(
    delta({
      reasoning_details: [
        { type: 'reasoning.text', index: 0, text: 'Check ', format: 'f' },
      ],
    }),
    delta({
      reasoning_details: [
        { type: 'reasoning.text', index: 0, text: 'view.', signature: 's' },
      ],
    }),
    delta({
      tool_calls: [
        {
          index: 0,
          id,
          type: 'function',
          function: { name, arguments: args.slice(0, 2) },
        },
      ],
    }),
    delta(
      { tool_calls: [{ index: 0, function: { arguments: args.slice(2) } }] },
      'tool_calls'
    )
  );

const readAll = async (stream: ReadableStream<unknown>) => {
  const chunks: ChatMessageChunk[] = [];
  const reader = stream.getReader();
  for (;;) {
    const { done, value } = await reader.read();
    if (done) {
      return chunks;
    }
    chunks.push(value as ChatMessageChunk);
  }
};

const setup = (
  responses: (Response | Error)[],
  tools = [pageTool('pmm_ui_current_view')],
  createPanelTools?: () => PanelTool[]
) => {
  const requests: {
    url: string;
    init: RequestInit;
    body: { messages: unknown[] } & Record<string, unknown>;
  }[] = [];
  const fetch = vi.fn(async (url: string, init: RequestInit) => {
    requests.push({ url, init, body: JSON.parse(init.body as string) });
    const next = responses.shift();
    if (!next) {
      throw new Error('no scripted response left');
    }
    if (next instanceof Error) {
      throw next;
    }
    return next;
  });
  const context = {
    getTools: vi.fn(async () => tools),
    executeTool: vi.fn(async () => '{"page":"qan"}'),
  };
  const adapter = createChatCompletionsAdapter({
    timezone: TIMEZONE,
    getModelContext: () => context,
    createPanelTools,
    fetch,
  });
  return { adapter, context, requests };
};

const send = (
  adapter: ReturnType<typeof setup>['adapter'],
  text: string,
  signal = new AbortController().signal
) =>
  adapter.sendMessage({
    conversationId: 'c1',
    message: userMessage(text),
    messages: [],
    signal,
  });

describe('toOpenAiTool', () => {
  it('keeps the page tool schema and defaults to an empty object', () => {
    expect(
      toOpenAiTool(
        pageTool('a', { type: 'object', properties: { q: { type: 'string' } } })
      )
    ).toEqual({
      type: 'function',
      function: {
        name: 'a',
        description: 'a description',
        parameters: { type: 'object', properties: { q: { type: 'string' } } },
      },
    });
    expect(toOpenAiTool(pageTool('b')).function.parameters).toEqual({
      type: 'object',
      properties: {},
    });
  });
});

describe('readEvents', () => {
  it('parses data lines, skips comments and stops at [DONE]', async () => {
    const events = [];
    for await (const e of readEvents(
      sse([': ping\n\n', 'data: {"a":1}\n\n', 'data: [DONE]\n\n', 'data: x\n'])
    )) {
      events.push(e);
    }
    expect(events).toEqual([{ a: 1 }]);
  });
});

describe('createChatCompletionsAdapter', () => {
  it('runs a page tool and answers with its result', async () => {
    const { adapter, context, requests } = setup([
      toolReply('call-1', 'pmm_ui_current_view', '{"x":1}'),
      textReply('You are on QAN.'),
    ]);

    const chunks = await readAll(await send(adapter, 'What am I looking at?'));

    expect(context.executeTool).toHaveBeenCalledOnce();
    expect(context.executeTool).toHaveBeenCalledWith(
      expect.objectContaining({ name: 'pmm_ui_current_view' }),
      { x: 1 },
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    );
    expect(chunks.map((c) => c.type)).toEqual([
      'start',
      'message-metadata',
      'reasoning-start',
      'reasoning-delta',
      'reasoning-delta',
      'reasoning-end',
      'tool-input-available',
      'tool-output-available',
      'text-start',
      'text-delta',
      'text-delta',
      'text-end',
      'message-metadata',
      'finish',
    ]);
    expect(chunks[1]).toMatchObject({ metadata: { questionId: 'u1' } });
    expect(chunks[6]).toMatchObject({
      toolCallId: 'call-1',
      toolName: 'pmm_ui_current_view',
      input: { x: 1 },
    });
    expect(chunks[7]).toMatchObject({
      toolCallId: 'call-1',
      output: { page: 'qan' },
    });
    // The exchange as later questions send it: without the reasoning.
    expect(chunks.at(-2)).toEqual({
      type: 'message-metadata',
      metadata: {
        apiMessages: [
          { role: 'user', content: asked('What am I looking at?') },
          {
            role: 'assistant',
            content: null,
            tool_calls: [
              {
                id: 'call-1',
                type: 'function',
                function: {
                  name: 'pmm_ui_current_view',
                  arguments: '{"x":1}',
                },
              },
            ],
          },
          { role: 'tool', tool_call_id: 'call-1', content: '{"page":"qan"}' },
          { role: 'assistant', content: 'You are on QAN.' },
        ],
      },
    });

    expect(requests).toHaveLength(2);
    expect(requests[0].url).toBe('/v1/assistant/chat/completions');
    expect(requests[0].init.headers).toEqual({
      'Content-Type': 'application/json',
    });
    // PMM Server sets the model and the other provider settings.
    expect(Object.keys(requests[0].body)).toEqual(['messages', 'tools']);
    expect(requests[0].body).toMatchObject({
      messages: [
        { role: 'system', content: SYSTEM_PROMPT },
        { role: 'user', content: asked('What am I looking at?') },
      ],
      tools: [{ type: 'function', function: { name: 'pmm_ui_current_view' } }],
    });
    expect(requests[1].body.messages.slice(1)).toEqual([
      { role: 'user', content: asked('What am I looking at?') },
      {
        role: 'assistant',
        content: null,
        tool_calls: [
          {
            id: 'call-1',
            type: 'function',
            function: { name: 'pmm_ui_current_view', arguments: '{"x":1}' },
          },
        ],
        reasoning_details: [
          {
            type: 'reasoning.text',
            index: 0,
            text: 'Check view.',
            format: 'f',
            signature: 's',
          },
        ],
      },
      { role: 'tool', tool_call_id: 'call-1', content: '{"page":"qan"}' },
    ]);
  });

  it('gives the model the times of a result in the time zone of the user, and the chat as they came', async () => {
    const { adapter, context, requests } = setup([
      toolReply('call-1', 'pmm_ui_current_view', '{}'),
      textReply('It began at 22:10.'),
    ]);
    context.executeTool.mockResolvedValueOnce('{"at":"2026-12-31T01:10:00Z"}');

    const chunks = await readAll(await send(adapter, 'Since when?'));

    expect(requests[1].body.messages.at(-1)).toEqual({
      role: 'tool',
      tool_call_id: 'call-1',
      content: '{"at":"2026-12-30T22:10:00-03:00"}',
    });
    expect(chunks).toContainEqual({
      type: 'tool-output-available',
      toolCallId: 'call-1',
      output: { at: '2026-12-31T01:10:00Z' },
    });
  });

  it('gives the output of a panel tool to the chat and its text to the model', async () => {
    const output = { points: [1, 2, 3] };
    const execute = vi.fn<PanelTool['execute']>(async () => ({
      output,
      forModel: 'Drew it.',
    }));
    const { adapter, context, requests } = setup(
      [
        toolReply('call-1', 'pmm_ui_draw', '{"x":1}'),
        textReply('There you go.'),
      ],
      undefined,
      () => [
        {
          name: 'pmm_ui_draw',
          description: 'Draws',
          inputSchema: { type: 'object', properties: { x: {} } },
          execute,
        },
      ]
    );

    const chunks = await readAll(await send(adapter, 'draw'));

    expect(requests[0].body.tools).toEqual([
      expect.objectContaining({
        function: expect.objectContaining({ name: 'pmm_ui_current_view' }),
      }),
      {
        type: 'function',
        function: {
          name: 'pmm_ui_draw',
          description: 'Draws',
          parameters: { type: 'object', properties: { x: {} } },
        },
      },
    ]);
    expect(execute).toHaveBeenCalledExactlyOnceWith(
      { x: 1 },
      { signal: expect.any(AbortSignal) }
    );
    expect(context.executeTool).not.toHaveBeenCalled();
    expect(chunks).toContainEqual({
      type: 'tool-output-available',
      toolCallId: 'call-1',
      output,
    });
    expect(requests[1].body.messages.at(-1)).toEqual({
      role: 'tool',
      tool_call_id: 'call-1',
      content: 'Drew it.',
    });
  });

  it('reports a failed panel tool to the chat and the model', async () => {
    const { adapter, requests } = setup(
      [toolReply('call-1', 'pmm_ui_draw', '{}'), textReply('Sorry.')],
      undefined,
      () => [
        {
          name: 'pmm_ui_draw',
          description: 'Draws',
          inputSchema: {},
          execute: async () => {
            throw new Error('no data');
          },
        },
      ]
    );

    const chunks = await readAll(await send(adapter, 'draw'));

    expect(chunks).toContainEqual({
      type: 'tool-output-error',
      toolCallId: 'call-1',
      errorText: 'Error: no data',
    });
    expect(requests[1].body.messages.at(-1)).toEqual({
      role: 'tool',
      tool_call_id: 'call-1',
      content: 'Error: no data',
    });
  });

  it('tells the model to stop calling a tool that keeps failing', async () => {
    const outcomes = ['bad', 'good', 'bad', 'bad', 'bad'];
    const { adapter, requests } = setup(
      [
        ...outcomes.map((_, i) => toolReply(`call-${i}`, 'pmm_ui_draw', '{}')),
        textReply('Sorry.'),
      ],
      undefined,
      () => {
        const left = [...outcomes];
        return [
          {
            name: 'pmm_ui_draw',
            description: 'Draws',
            inputSchema: {},
            execute: async () => {
              if (left.shift() === 'bad') {
                throw new Error('no data');
              }
              return { output: {}, forModel: 'drawn' };
            },
          },
        ];
      }
    );

    const chunks = await readAll(await send(adapter, 'draw'));

    const messages = requests.at(-1)?.body.messages as {
      role: string;
      content: string;
    }[];
    expect(
      messages.filter(({ role }) => role === 'tool').map((m) => m.content)
    ).toEqual([
      'Error: no data',
      'drawn',
      'Error: no data',
      'Error: no data',
      "Error: no data\npmm_ui_draw failed 3 times in a row. Don't call it again in this answer: go on with what you have, and tell the user what is missing.",
    ]);
    // The user sees only the reason.
    expect(chunks).toContainEqual({
      type: 'tool-output-error',
      toolCallId: 'call-4',
      errorText: 'Error: no data',
    });
  });

  it('sends a tool of the page only once when the panel has its own version', async () => {
    const execute = vi.fn(async () => ({ output: {}, forModel: 'Made it.' }));
    const { adapter, context, requests } = setup(
      [toolReply('call-1', 'pmm_ui_create_page', '{}'), textReply('Done.')],
      [pageTool('pmm_ui_create_page'), pageTool('pmm_ui_current_view')],
      () => [
        {
          name: 'pmm_ui_create_page',
          description: 'Of the panel',
          inputSchema: {},
          execute,
        },
      ]
    );

    await readAll(await send(adapter, 'make a page'));

    expect(requests[0].body.tools).toMatchObject([
      { function: { name: 'pmm_ui_current_view' } },
      { function: { description: 'Of the panel' } },
    ]);
    expect(execute).toHaveBeenCalledOnce();
    expect(context.executeTool).not.toHaveBeenCalled();
  });

  it('asks the model for a page, and keeps that with the answer for later turns', async () => {
    const { adapter, requests } = setup([textReply('Done.')]);

    const chunks = await readAll(
      await adapter.sendMessage({
        conversationId: 'c1',
        message: { ...userMessage('How is db1?'), metadata: { asPage: true } },
        messages: [],
        signal: new AbortController().signal,
      })
    );

    const content = `${asked('How is db1?')}\n\n${AS_PAGE_NOTE}`;
    expect(requests[0].body.messages.at(-1)).toEqual({ role: 'user', content });
    expect(chunks).toContainEqual({
      type: 'message-metadata',
      metadata: {
        apiMessages: [
          { role: 'user', content },
          { role: 'assistant', content: 'Done.' },
        ],
      },
    });
  });

  it('creates the panel tools once per answer', async () => {
    const createPanelTools = vi.fn(() => []);
    const { adapter } = setup(
      [
        toolReply('call-1', 'pmm_ui_current_view', '{}'),
        textReply('one'),
        textReply('two'),
      ],
      undefined,
      createPanelTools
    );

    await readAll(await send(adapter, 'first'));
    expect(createPanelTools).toHaveBeenCalledTimes(1);

    await readAll(await send(adapter, 'second'));
    expect(createPanelTools).toHaveBeenCalledTimes(2);
  });

  it('leaves out the tools when the page has none', async () => {
    const { adapter, requests } = setup([textReply('hi')], []);

    await readAll(await send(adapter, 'hi'));

    expect(requests[0].body).not.toHaveProperty('tools');
  });

  it('reports a missing tool and bad arguments as tool errors', async () => {
    const { adapter, context, requests } = setup([
      reply(
        delta(
          {
            tool_calls: [
              {
                index: 0,
                id: 'a',
                function: { name: 'pmm_missing', arguments: '{}' },
              },
              {
                index: 1,
                id: 'b',
                function: { name: 'pmm_ui_current_view', arguments: '[1]' },
              },
            ],
          },
          'tool_calls'
        )
      ),
      textReply('Sorry.'),
    ]);

    const chunks = await readAll(await send(adapter, 'hi'));

    expect(context.executeTool).not.toHaveBeenCalled();
    expect(chunks).toContainEqual({
      type: 'tool-output-error',
      toolCallId: 'a',
      errorText: 'Error: pmm_missing is not available in this page.',
    });
    expect(requests[1].body.messages.slice(-2)).toEqual([
      {
        role: 'tool',
        tool_call_id: 'a',
        content: 'Error: pmm_missing is not available in this page.',
      },
      {
        role: 'tool',
        tool_call_id: 'b',
        content: 'Error: Tool arguments must be a JSON object.',
      },
    ]);
  });

  it('reads plain reasoning deltas and notes a cut-off answer', async () => {
    const { adapter } = setup([
      reply(
        delta({ reasoning_content: 'hmm' }),
        delta({ content: 'Part' }, 'length')
      ),
    ]);

    const chunks = await readAll(await send(adapter, 'hi'));

    expect(chunks).toContainEqual(
      expect.objectContaining({ type: 'reasoning-delta', delta: 'hmm' })
    );
    expect(chunks).toContainEqual(
      expect.objectContaining({
        type: 'text-delta',
        delta: 'The answer hit the length limit and was cut off.',
      })
    );
  });

  it('sends the finished exchanges of the chat before the question', async () => {
    const { adapter, requests } = setup([textReply('ok')]);
    const apiMessages = [
      { role: 'user', content: asked('first') },
      { role: 'assistant', content: 'one' },
    ];
    const question = userMessage('second');

    await readAll(
      await adapter.sendMessage({
        message: question,
        messages: [
          { id: 'a', role: 'user', parts: [] },
          { id: 'b', role: 'assistant', parts: [], metadata: { apiMessages } },
          question,
        ] as ChatMessage[],
        signal: new AbortController().signal,
      })
    );

    expect(requests[0].body.messages.slice(1)).toEqual([
      ...apiMessages,
      { role: 'user', content: asked('second') },
    ]);
  });

  it('keeps nothing of a failed answer for the model', async () => {
    const { adapter } = setup([
      reply(event({ error: { message: 'Provider disconnected' } })),
    ]);
    const chunks: ChatMessageChunk[] = [];
    const reader = (
      (await send(adapter, 'first')) as ReadableStream<ChatMessageChunk>
    ).getReader();

    await expect(async () => {
      for (;;) {
        const { value } = await reader.read();
        chunks.push(value as ChatMessageChunk);
      }
    }).rejects.toThrow('Model provider error: Provider disconnected');

    expect(chunks.filter(({ type }) => type === 'message-metadata')).toEqual([
      { type: 'message-metadata', metadata: { questionId: 'u1' } },
    ]);
  });

  it('leaves out the tool calls of an answer that was cut off', async () => {
    const { adapter, context } = setup([
      reply(
        delta({ content: 'Part' }),
        delta(
          {
            tool_calls: [
              {
                index: 0,
                id: 'a',
                function: { name: 'pmm_ui_current_view', arguments: '{"x"' },
              },
            ],
          },
          'length'
        )
      ),
    ]);

    const chunks = await readAll(await send(adapter, 'hi'));

    expect(context.executeTool).not.toHaveBeenCalled();
    expect(chunks.at(-2)).toEqual({
      type: 'message-metadata',
      metadata: {
        apiMessages: [
          { role: 'user', content: asked('hi') },
          { role: 'assistant', content: 'Part' },
        ],
      },
    });
  });

  it.each([
    [
      'the message of the relay',
      new Response(
        '{"error":{"message":"The model provider refused the key."}}',
        { status: 502 }
      ),
      'The model provider refused the key.',
    ],
    [
      "PMM's own access error",
      new Response(
        '{"code":7,"error":"Access denied","message":"Access denied"}',
        { status: 403 }
      ),
      'Access denied',
    ],
    [
      'the token limit',
      new Response(
        '{"error":{"message":"You reached the limit of 200000 tokens per day. The count restarts on 2026-12-31 at 00:00 UTC."}}',
        { status: 429, headers: { 'Retry-After': '3600' } }
      ),
      'You reached the limit of 200000 tokens per day. The count restarts on 2026-12-31 at 00:00 UTC.',
    ],
    [
      'an ended session',
      new Response('{"message":"Unauthorized"}', { status: 401 }),
      'Your PMM session has ended. Reload the page to sign in again.',
    ],
    [
      'an error page',
      new Response('<html>Bad Gateway</html>', { status: 502 }),
      'PMM Server answered with an error (HTTP 502). Try again.',
    ],
    [
      'a failed connection',
      new TypeError('Failed to fetch'),
      'Could not reach PMM Server. Check your connection and try again.',
    ],
  ])('shows %s', async (_name, response, message) => {
    const { adapter } = setup([response]);

    await expect(readAll(await send(adapter, 'a'))).rejects.toThrow(
      new Error(message)
    );
  });

  it('ends with an abort chunk when the user stops it', async () => {
    const controller = new AbortController();
    const { adapter } = setup([]);
    const abortError = new DOMException('aborted', 'AbortError');
    const stream = await adapter.sendMessage({
      conversationId: 'c1',
      message: userMessage('hi'),
      messages: [],
      signal: controller.signal,
    });
    controller.abort(abortError);

    const chunks = await readAll(stream);

    expect(chunks.at(-1)).toMatchObject({ type: 'abort' });
  });

  it('is quiet after the chat has cancelled the stream', async () => {
    const unhandled = vi.fn();
    process.on('unhandledRejection', unhandled);
    const controller = new AbortController();
    const { adapter } = setup([]);
    const stream = await adapter.sendMessage({
      conversationId: 'c1',
      message: userMessage('hi'),
      messages: [],
      signal: controller.signal,
    });

    // As the chat does on Stop.
    controller.abort();
    await stream.cancel();
    await new Promise((resolve) => setTimeout(resolve, 20));

    process.off('unhandledRejection', unhandled);
    expect(unhandled).not.toHaveBeenCalled();
  });

  describe('usage', () => {
    // As providers send it: a last chunk without choices.
    const withUsage = (response: string[], usage: object) =>
      reply(...response, event({ choices: [], usage }));
    const call = [
      delta(
        {
          tool_calls: [
            {
              index: 0,
              id: 'a',
              function: { name: 'pmm_ui_current_view', arguments: '{}' },
            },
          ],
        },
        'tool_calls'
      ),
    ];
    const text = [delta({ content: 'Done.' }, 'stop')];
    const usageOf = (input: number, output: number, cost?: number) => ({
      prompt_tokens: input,
      completion_tokens: output,
      prompt_tokens_details: { cached_tokens: input / 2 },
      cost,
    });
    const keptUsage = (chunks: ChatMessageChunk[]) =>
      chunks.flatMap((chunk) =>
        chunk.type === 'message-metadata'
          ? [(chunk.metadata as AnswerData).usage]
          : []
      );

    it('is added up over the requests of an answer', async () => {
      const { adapter } = setup([
        withUsage(call, usageOf(1000, 20, 0.001)),
        withUsage(text, usageOf(1200, 80, 0.002)),
      ]);

      const chunks = await readAll(await send(adapter, 'hi'));

      expect(chunks).toContainEqual(
        expect.objectContaining({ type: 'text-delta', delta: 'Done.' })
      );
      const first = {
        inputTokens: 1000,
        cachedTokens: 500,
        outputTokens: 20,
        cost: 0.001,
      };
      const both = {
        inputTokens: 2200,
        cachedTokens: 1100,
        outputTokens: 100,
        cost: 0.003,
      };
      expect(keptUsage(chunks)).toEqual([undefined, first, both, both]);
    });

    it('counts only the last one of a response', async () => {
      const { adapter } = setup([
        reply(
          event({ choices: [], usage: usageOf(10, 1) }),
          ...text,
          event({ choices: [], usage: usageOf(10, 7) }),
          event({ choices: [], usage: null })
        ),
      ]);

      const chunks = await readAll(await send(adapter, 'hi'));

      expect(keptUsage(chunks).at(-1)).toEqual({
        inputTokens: 10,
        cachedTokens: 5,
        outputTokens: 7,
      });
    });

    it('has no cost when a response came without', async () => {
      const { adapter } = setup([
        withUsage(call, usageOf(1000, 20, 0.001)),
        reply(...text),
      ]);

      const chunks = await readAll(await send(adapter, 'hi'));

      expect(keptUsage(chunks).at(-1)).toEqual({
        inputTokens: 1000,
        cachedTokens: 500,
        outputTokens: 20,
      });
    });

    it('stays unknown when the provider sends none', async () => {
      const { adapter } = setup([reply(...text)]);

      const chunks = await readAll(await send(adapter, 'hi'));

      expect(keptUsage(chunks)).toEqual([undefined, undefined]);
    });
  });

  it('needs the tools of the page', async () => {
    const adapter = createChatCompletionsAdapter({
      timezone: TIMEZONE,
      getModelContext: () => undefined,
    });

    await expect(send(adapter, 'hi')).rejects.toThrow(
      'PMM tools are not available in this page. Turn on MCP in Settings.'
    );
  });
});

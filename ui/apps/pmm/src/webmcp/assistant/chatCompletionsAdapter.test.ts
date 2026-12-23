import type { ChatMessage, ChatMessageChunk } from '@mui/x-chat/headless';
import { describe, expect, it, vi } from 'vitest';
import type { AssistantConfig } from './assistantConfig';
import {
  createChatCompletionsAdapter,
  readEvents,
  SYSTEM_PROMPT,
  toOpenAiTool,
} from './chatCompletionsAdapter';

const config: AssistantConfig = {
  baseUrl: 'https://llm.test/v1/',
  apiKey: 'test-key',
  model: 'vendor/model',
  effort: 'medium',
};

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
  cfg = config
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
    getConfig: () => cfg,
    getModelContext: () => context,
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
      'finish',
    ]);
    expect(chunks[5]).toMatchObject({
      toolCallId: 'call-1',
      toolName: 'pmm_ui_current_view',
      input: { x: 1 },
    });
    expect(chunks[6]).toMatchObject({
      toolCallId: 'call-1',
      output: { page: 'qan' },
    });

    expect(requests).toHaveLength(2);
    expect(requests[0].url).toBe('https://llm.test/v1/chat/completions');
    expect(requests[0].init.headers).toEqual({
      'Content-Type': 'application/json',
      Authorization: 'Bearer test-key',
    });
    expect(requests[0].body).toMatchObject({
      model: 'vendor/model',
      stream: true,
      reasoning_effort: 'medium',
      messages: [
        { role: 'system', content: SYSTEM_PROMPT },
        { role: 'user', content: 'What am I looking at?' },
      ],
      tools: [{ type: 'function', function: { name: 'pmm_ui_current_view' } }],
    });
    expect(requests[1].body.messages.slice(1)).toEqual([
      { role: 'user', content: 'What am I looking at?' },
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

  it('leaves out the key and effort when they are not set', async () => {
    const { adapter, requests } = setup([textReply('hi')], [], {
      ...config,
      apiKey: '',
      effort: '',
    });

    await readAll(await send(adapter, 'hi'));

    expect(requests[0].init.headers).toEqual({
      'Content-Type': 'application/json',
    });
    expect(requests[0].body).not.toHaveProperty('reasoning_effort');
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

  it('drops a failed turn from the history', async () => {
    const { adapter, requests } = setup([
      reply(event({ error: { message: 'Provider disconnected' } })),
      textReply('ok'),
    ]);

    await expect(readAll(await send(adapter, 'first'))).rejects.toThrow(
      'Model provider error: Provider disconnected'
    );
    await readAll(await send(adapter, 'second'));

    expect(requests[1].body.messages.slice(1)).toEqual([
      { role: 'user', content: 'second' },
    ]);
  });

  it('explains rejected keys, API errors and unreachable providers', async () => {
    const { adapter } = setup([
      new Response('{"error":{"message":"No auth"}}', { status: 401 }),
      new Response('{"error":{"message":"slow down"}}', { status: 429 }),
      new Response('Bad Gateway', { status: 502 }),
      new TypeError('Failed to fetch'),
    ]);

    await expect(readAll(await send(adapter, 'a'))).rejects.toThrow(
      'The provider rejected the API key (HTTP 401).'
    );
    await expect(readAll(await send(adapter, 'b'))).rejects.toThrow(
      'Model provider error 429: slow down'
    );
    await expect(readAll(await send(adapter, 'c'))).rejects.toThrow(
      'Model provider error 502: Bad Gateway'
    );
    await expect(readAll(await send(adapter, 'd'))).rejects.toThrow(
      'Could not reach https://llm.test/v1/.'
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

  it('requires a model', async () => {
    const adapter = createChatCompletionsAdapter({
      getConfig: () => ({ ...config, model: '' }),
      getModelContext: () => undefined,
    });

    await expect(send(adapter, 'hi')).rejects.toThrow(
      'Set a base URL and a model in the assistant settings.'
    );
  });
});

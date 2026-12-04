import { afterEach, describe, expect, it, vi } from 'vitest';
import { StreamEvent } from 'types/home.types';
import { createEventParser, streamAssistant } from './home.stream';

describe('createEventParser', () => {
  it('delivers an event split across two chunks whole', () => {
    const events: StreamEvent[] = [];
    const feed = createEventParser((e) => events.push(e));

    feed('event: step\ndata: {"tool":"query_range","ok":tr');
    expect(events).toEqual([]);
    feed('ue,"summary":"done"}\n\n');

    expect(events).toEqual([
      {
        type: 'step',
        step: { tool: 'query_range', ok: true, summary: 'done' },
      },
    ]);
  });

  it('converts snake_case keys to camelCase and keeps values', () => {
    const events: StreamEvent[] = [];
    const feed = createEventParser((e) => events.push(e));

    feed(
      'event: view\ndata: {"title":"T","written_at":"2026-01-01T00:00:00Z","blocks":[{"id":"a","type":"top_queries","order_by":"load"}]}\n\n'
    );

    expect(events).toEqual([
      {
        type: 'view',
        view: {
          title: 'T',
          writtenAt: '2026-01-01T00:00:00Z',
          blocks: [{ id: 'a', type: 'top_queries', orderBy: 'load' }],
        },
      },
    ]);
  });

  it('ignores an unknown event', () => {
    const events: StreamEvent[] = [];
    const feed = createEventParser((e) => events.push(e));

    feed('event: ping\ndata: {}\n\nevent: message\ndata: {"text":"hi"}\n\n');

    expect(events).toEqual([{ type: 'message', text: 'hi' }]);
  });

  it('delivers message and error in order', () => {
    const events: StreamEvent[] = [];
    const feed = createEventParser((e) => events.push(e));

    feed(
      'event: message\ndata: {"text":"no block"}\n\nevent: error\ndata: {"error":"nothing built"}\n\n'
    );

    expect(events).toEqual([
      { type: 'message', text: 'no block' },
      { type: 'error', error: 'nothing built' },
    ]);
  });

  it('handles CRLF line endings and done with a null view', () => {
    const events: StreamEvent[] = [];
    const feed = createEventParser((e) => events.push(e));

    feed('event: done\r\ndata: {"view":null}\r\n\r\n');

    expect(events).toEqual([{ type: 'done', view: null }]);
  });
});

describe('streamAssistant', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  const body = {
    prompt: 'p',
    range: { expr: '1h', from: 'a', to: 'b' },
  };

  it('throws the server message on 501', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: 'assistant not configured' }), {
          status: 501,
          headers: { 'Content-Type': 'application/json' },
        })
      )
    );

    await expect(
      streamAssistant(body, vi.fn(), new AbortController().signal)
    ).rejects.toThrow('assistant not configured');
  });

  it('sends a snake_case body and streams events', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response('event: message\ndata: {"text":"ok"}\n\n', {
        status: 200,
        headers: { 'Content-Type': 'text/event-stream' },
      })
    );
    vi.stubGlobal('fetch', fetchMock);
    const events: StreamEvent[] = [];

    await streamAssistant(
      { ...body, view: { title: 'T', writtenAt: 'x', blocks: [] } },
      (e) => events.push(e),
      new AbortController().signal
    );

    expect(events).toEqual([{ type: 'message', text: 'ok' }]);
    const init = fetchMock.mock.calls[0][1];
    expect(JSON.parse(init.body).view.written_at).toBe('x');
  });
});

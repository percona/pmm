import type { InternalAxiosRequestConfig } from 'axios';
import { afterEach, describe, expect, it } from 'vitest';
import { callMcpTool, listMcpTools, mcpApi, parseJsonRpcBody } from './mcp';

const originalAdapter = mcpApi.defaults.adapter;

const respond = (body: string, contentType: string, status = 200) => {
  const calls: InternalAxiosRequestConfig[] = [];
  mcpApi.defaults.adapter = async (config) => {
    calls.push(config);
    if (status >= 400) {
      const error = new Error(`Request failed with status code ${status}`);
      return Promise.reject(error);
    }
    return {
      data: body,
      status,
      statusText: 'OK',
      headers: { 'content-type': contentType },
      config,
    };
  };
  return calls;
};

const sse = (message: object) =>
  `event: message\ndata: ${JSON.stringify(message)}\n\n`;

afterEach(() => {
  mcpApi.defaults.adapter = originalAdapter;
});

describe('parseJsonRpcBody', () => {
  it('reads a plain JSON body', () => {
    expect(
      parseJsonRpcBody(
        '{"jsonrpc":"2.0","id":1,"result":{"a":1}}',
        'application/json'
      )
    ).toEqual({ jsonrpc: '2.0', id: 1, result: { a: 1 } });
  });

  it('reads the last data message of an event stream', () => {
    const body = `${sse({ id: 1, result: { a: 1 } })}${sse({ id: 1, result: { a: 2 } })}`;
    expect(parseJsonRpcBody(body, 'text/event-stream')).toEqual({
      id: 1,
      result: { a: 2 },
    });
  });

  it('joins a message split across data lines', () => {
    const body = 'event: message\ndata: {"id":1,\ndata: "result":{}}\n\n';
    expect(parseJsonRpcBody(body, 'text/event-stream')).toEqual({
      id: 1,
      result: {},
    });
  });

  it('refuses an empty event stream', () => {
    expect(() => parseJsonRpcBody(': ping\n\n', 'text/event-stream')).toThrow(
      'empty event stream'
    );
  });
});

describe('listMcpTools', () => {
  it('posts tools/list to /mcp and returns the tools', async () => {
    const calls = respond(
      sse({
        jsonrpc: '2.0',
        id: 1,
        result: { tools: [{ name: 'pmm_version' }] },
      }),
      'text/event-stream'
    );

    await expect(listMcpTools()).resolves.toEqual([{ name: 'pmm_version' }]);
    expect(calls[0].url).toBe('mcp');
    expect(JSON.parse(calls[0].data as string)).toMatchObject({
      jsonrpc: '2.0',
      method: 'tools/list',
    });
  });
});

describe('callMcpTool', () => {
  it('returns the text and the structured content of a result', async () => {
    const calls = respond(
      sse({
        id: 1,
        result: {
          content: [{ type: 'text', text: 'PMM 3.11.0' }],
          structuredContent: { version: '3.11.0' },
        },
      }),
      'text/event-stream'
    );

    await expect(
      callMcpTool('pmm_version', { service_id: 'x' })
    ).resolves.toEqual({
      text: 'PMM 3.11.0',
      structured: { version: '3.11.0' },
    });
    expect(JSON.parse(calls[0].data as string).params).toEqual({
      name: 'pmm_version',
      arguments: { service_id: 'x' },
    });
  });

  it("returns PMM's error envelope as a value", async () => {
    respond(
      JSON.stringify({
        id: 1,
        result: {
          isError: true,
          content: [{ type: 'text', text: 'error: rate_limited\nwait 3s' }],
          _meta: {
            'com.percona/error': { code: 'rate_limited', retryable: true },
          },
        },
      }),
      'application/json'
    );

    await expect(callMcpTool('pmm_inventory', {})).resolves.toEqual({
      error: 'rate_limited',
      retryable: true,
      message: 'error: rate_limited\nwait 3s',
    });
  });

  it('turns a failed request into a retryable pmm_unavailable value', async () => {
    respond('', 'text/plain', 403);

    await expect(callMcpTool('pmm_inventory', {})).resolves.toMatchObject({
      error: 'pmm_unavailable',
      retryable: true,
    });
  });

  it('turns a JSON-RPC error into a value', async () => {
    respond(
      JSON.stringify({
        id: 1,
        error: { code: -32602, message: 'unknown tool' },
      }),
      'application/json'
    );

    await expect(callMcpTool('nope', {})).resolves.toEqual({
      error: 'pmm_unavailable',
      retryable: true,
      message: '/mcp tools/call: unknown tool',
    });
  });
});

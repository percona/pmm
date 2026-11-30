import axios from 'axios';
import type {
  CallToolResult,
  JsonRpcResponse,
  McpToolDescriptor,
  McpToolOutcome,
} from 'types/mcp.types';

// No case conversion: tool arguments and structured results keep their snake_case keys.
export const mcpApi = axios.create({ baseURL: '/' });

let nextId = 1;

// The Streamable HTTP transport answers JSON or an SSE stream whose data lines hold the response.
export const parseJsonRpcBody = <T>(
  body: string,
  contentType: string | undefined
): JsonRpcResponse<T> => {
  if (!contentType?.includes('text/event-stream')) {
    return JSON.parse(body) as JsonRpcResponse<T>;
  }

  const messages = body
    .split(/\r?\n\r?\n/)
    .map((event) =>
      event
        .split(/\r?\n/)
        .filter((line) => line.startsWith('data:'))
        .map((line) => line.slice(5).trimStart())
        .join('\n')
    )
    .filter(Boolean);

  if (!messages.length) {
    throw new Error('/mcp answered an empty event stream');
  }

  return JSON.parse(messages[messages.length - 1]) as JsonRpcResponse<T>;
};

const rpc = async <T>(
  method: string,
  params: object,
  signal?: AbortSignal
): Promise<T> => {
  const res = await mcpApi.post<string>(
    'mcp',
    { jsonrpc: '2.0', id: nextId++, method, params },
    {
      headers: { Accept: 'application/json, text/event-stream' },
      responseType: 'text',
      transformResponse: (data: string) => data,
      signal,
    }
  );

  const response = parseJsonRpcBody<T>(
    res.data,
    res.headers['content-type'] as string | undefined
  );

  if (response.error) {
    throw new Error(`/mcp ${method}: ${response.error.message}`);
  }

  return response.result as T;
};

export const listMcpTools = async (): Promise<McpToolDescriptor[]> => {
  const result = await rpc<{ tools: McpToolDescriptor[] }>('tools/list', {});
  return result.tools;
};

// WebMCP hides a thrown error from the agent, so PMM's error envelope is returned as a value.
export const callMcpTool = async (
  name: string,
  args: object,
  signal?: AbortSignal
): Promise<McpToolOutcome> => {
  let result: CallToolResult;
  try {
    result = await rpc<CallToolResult>(
      'tools/call',
      { name, arguments: args },
      signal
    );
  } catch (err) {
    return {
      error: 'pmm_unavailable',
      retryable: true,
      message: err instanceof Error ? err.message : String(err),
    };
  }

  const text = (result.content ?? []).map((part) => part.text ?? '').join('\n');

  if (result.isError) {
    const meta = result._meta?.['com.percona/error'];
    return {
      error: meta?.code ?? 'tool_error',
      retryable: meta?.retryable ?? false,
      message: text,
    };
  }

  return { text, structured: result.structuredContent };
};

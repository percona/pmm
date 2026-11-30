export interface McpToolDescriptor {
  name: string;
  title?: string;
  description?: string;
  inputSchema?: object;
  outputSchema?: object;
  annotations?: { readOnlyHint?: boolean };
}

export interface McpToolError {
  error: string;
  retryable: boolean;
  message: string;
}

export interface McpToolSuccess {
  text: string;
  structured?: unknown;
}

export type McpToolOutcome = McpToolSuccess | McpToolError;

export interface JsonRpcResponse<T> {
  result?: T;
  error?: { code: number; message: string };
}

export interface CallToolResult {
  content?: { type: string; text?: string }[];
  structuredContent?: unknown;
  isError?: boolean;
  _meta?: Record<string, { code?: string; retryable?: boolean } | undefined>;
}

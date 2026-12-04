import { AssistantRequest, StreamEvent } from 'types/home.types';

const ASSISTANT_URL = '/v1/home/assistant';

const EVENT_NAMES = ['step', 'view', 'message', 'done', 'error'];

const camelCase = (key: string) =>
  key.replace(/_([a-z0-9])/g, (_, c: string) => c.toUpperCase());

const snakeCase = (key: string) =>
  key.replace(/[A-Z]/g, (c) => `_${c.toLowerCase()}`);

// Converts object keys only; values (such as block types) keep their case.
const convertKeys = (
  value: unknown,
  convert: (key: string) => string
): unknown => {
  if (Array.isArray(value)) {
    return value.map((item) => convertKeys(item, convert));
  }
  if (value !== null && typeof value === 'object') {
    return Object.fromEntries(
      Object.entries(value).map(([key, item]) => [
        convert(key),
        convertKeys(item, convert),
      ])
    );
  }
  return value;
};

const toStreamEvent = (name: string, data: unknown): StreamEvent | null => {
  const d = data as Record<string, unknown>;
  switch (name) {
    case 'step':
      return { type: 'step', step: d as never };
    case 'view':
      return { type: 'view', view: d as never };
    case 'message':
      return { type: 'message', text: String(d.text ?? '') };
    case 'done':
      return { type: 'done', view: (d.view ?? null) as never };
    case 'error':
      return { type: 'error', error: String(d.error ?? '') };
    default:
      return null;
  }
};

export function createEventParser(
  onEvent: (e: StreamEvent) => void
): (chunk: string) => void {
  let buffer = '';

  const dispatch = (frame: string) => {
    let name = '';
    const data: string[] = [];
    for (const line of frame.split('\n')) {
      if (line.startsWith('event:')) {
        name = line.slice(6).trim();
      } else if (line.startsWith('data:')) {
        data.push(line.slice(5).trimStart());
      }
    }
    if (!EVENT_NAMES.includes(name) || data.length === 0) {
      return;
    }
    let parsed: unknown;
    try {
      parsed = JSON.parse(data.join('\n'));
    } catch {
      return;
    }
    const event = toStreamEvent(name, convertKeys(parsed, camelCase));
    if (event) {
      onEvent(event);
    }
  };

  return (chunk) => {
    buffer += chunk.replace(/\r\n/g, '\n');
    let end = buffer.indexOf('\n\n');
    while (end !== -1) {
      dispatch(buffer.slice(0, end));
      buffer = buffer.slice(end + 2);
      end = buffer.indexOf('\n\n');
    }
  };
}

export async function streamAssistant(
  body: AssistantRequest,
  onEvent: (e: StreamEvent) => void,
  signal: AbortSignal
): Promise<void> {
  const response = await fetch(ASSISTANT_URL, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'text/event-stream',
    },
    body: JSON.stringify(convertKeys(body, snakeCase)),
    signal,
  });

  if (!response.ok) {
    let message = response.statusText || `HTTP ${response.status}`;
    try {
      const json = await response.json();
      if (typeof json?.error === 'string' && json.error) {
        message = json.error;
      }
    } catch {
      // keep the status text
    }
    throw new Error(message);
  }

  if (!response.body) {
    throw new Error('The assistant sent no stream');
  }

  const feed = createEventParser(onEvent);
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
  for (;;) {
    const { done, value } = await reader.read();
    if (done) {
      return;
    }
    feed(value);
  }
}

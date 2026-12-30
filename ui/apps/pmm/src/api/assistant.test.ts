import type { AxiosAdapter } from 'axios';
import { afterEach, expect, it, vi } from 'vitest';
import { api } from './api';
import { appendMessages, getConversation } from './assistant';

const { adapter } = api.defaults;

afterEach(() => {
  api.defaults.adapter = adapter;
});

const answer = (data: object) => {
  const send = vi.fn<AxiosAdapter>(async (config) => ({
    config,
    data: JSON.stringify(data),
    status: 200,
    statusText: 'OK',
    headers: {},
  }));
  api.defaults.adapter = send;
  return send;
};

// The names in the messages belong to the model's API and to the databases.
const parts = '[{"type":"tool","toolInvocation":{"input":{"service_id":1}}}]';
const apiMessages = '[{"role":"tool","tool_call_id":"a","someKey":"b_c"}]';

it('sends the messages as they are', async () => {
  const send = answer({});

  await appendMessages(
    'c1',
    {
      position: 2,
      messages: [{ role: 'assistant', exchangeId: 'e1', parts, apiMessages }],
    },
    new AbortController().signal
  );

  const [config] = send.mock.calls[0];
  expect(config.url).toBe('/assistant/conversations/c1/messages');
  expect(JSON.parse(config.data)).toEqual({
    position: 2,
    messages: [
      {
        role: 'assistant',
        exchange_id: 'e1',
        parts,
        api_messages: apiMessages,
      },
    ],
  });
});

it('reads the messages as they are', async () => {
  answer({
    conversation: { conversation_id: 'c1', title: 'a_b' },
    messages: [{ role: 'assistant', parts, api_messages: apiMessages }],
  });

  await expect(
    getConversation('c1', new AbortController().signal)
  ).resolves.toEqual({
    conversation: { conversationId: 'c1', title: 'a_b' },
    messages: [{ role: 'assistant', parts, apiMessages }],
  });
});

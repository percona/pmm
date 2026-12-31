import type { AxiosAdapter } from 'axios';
import { afterEach, expect, it, vi } from 'vitest';
import { api } from './api';
import {
  appendMessages,
  changeAssistantSettings,
  getAssistantSettings,
  getConversation,
  getMyUsage,
  getUsage,
  listSimilarInvestigations,
  updateInvestigation,
} from './assistant';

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

it.each([
  ['read', () => getAssistantSettings()],
  ['change', () => changeAssistantSettings({ dailyTokenLimit: 200000 })],
])('has the token limit as a number after a %s', async (_, request) => {
  answer({ settings: { enabled: true, daily_token_limit: '200000' } });

  await expect(request()).resolves.toEqual({
    enabled: true,
    dailyTokenLimit: 200000,
  });
});

it('has the own usage as numbers', async () => {
  const send = answer({
    tokens_today: '215000',
    daily_token_limit: '200000',
    enforced: true,
  });

  await expect(getMyUsage(new AbortController().signal)).resolves.toEqual({
    tokensToday: 215000,
    dailyTokenLimit: 200000,
    enforced: true,
  });
  expect(send.mock.calls[0][0].url).toBe('/assistant/usage/me');
});

it('has the usage of all users as numbers, and no cost where there is none', async () => {
  const counts = {
    requests: '3',
    requests_without_cost: '1',
    input_tokens: '1000',
    cached_tokens: '800',
    output_tokens: '50',
  };
  const usage = {
    requests: 3,
    requestsWithoutCost: 1,
    inputTokens: 1000,
    cachedTokens: 800,
    outputTokens: 50,
  };
  const send = answer({
    total: { ...counts, cost: 0.25 },
    by_user: [{ user_id: 2, login: 'jane_doe', usage: counts }],
    by_model: [{ model: 'vendor/some_model', usage: counts }],
    by_day: [{ day: '2026-12-30', usage: counts }],
  });
  const period = { from: '2026-12-01', to: '2026-12-30' };

  await expect(getUsage(period, new AbortController().signal)).resolves.toEqual(
    {
      total: { ...usage, cost: 0.25 },
      byUser: [{ userId: 2, login: 'jane_doe', usage }],
      byModel: [{ model: 'vendor/some_model', usage }],
      byDay: [{ day: '2026-12-30', usage }],
    }
  );
  expect(send.mock.calls[0][0]).toMatchObject({
    url: '/assistant/usage',
    params: period,
  });
});

it.each([
  [
    'replaces the timeline',
    { timeline: [{ time: '2026-12-30T14:00:00Z', text: 'It got slow.' }] },
    {
      timeline: {
        events: [{ time: '2026-12-30T14:00:00Z', text: 'It got slow.' }],
      },
    },
  ],
  ['clears the timeline', { timeline: [] }, { timeline: { events: [] } }],
  ['leaves the timeline as it is', { title: 'x' }, { title: 'x' }],
])('%s of an investigation', async (_, changes, expected) => {
  const send = answer({ investigation: { investigation_id: 'i1' } });

  await updateInvestigation({ investigationId: 'i1', ...changes });

  const [config] = send.mock.calls[0];
  expect(config.url).toBe('/assistant/investigations/i1');
  expect(JSON.parse(config.data)).toEqual(expected);
});

it('reads the similar investigations, and leaves a failure to the page', async () => {
  const send = answer({ investigations: [{ investigation_id: 'i2' }] });

  await expect(
    listSimilarInvestigations('i1', new AbortController().signal)
  ).resolves.toEqual([{ investigationId: 'i2' }]);
  expect(send.mock.calls[0][0]).toMatchObject({
    url: '/assistant/investigations/i1/similar',
    disableNotifications: true,
  });
});

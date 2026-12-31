import type { AxiosAdapter } from 'axios';
import { afterEach, expect, it, vi } from 'vitest';
import { getAlertRule, getAlertStateChanges } from './alerting';
import { grafanaApi } from './api';

const { adapter } = grafanaApi.defaults;

afterEach(() => {
  grafanaApi.defaults.adapter = adapter;
});

const answer = (data: unknown) => {
  const send = vi.fn<AxiosAdapter>(async (config) => ({
    config,
    data: JSON.stringify(data),
    status: 200,
    statusText: 'OK',
    headers: {},
  }));
  grafanaApi.defaults.adapter = send;
  return send;
};

const rulesOf = (...uids: string[]) => ({
  data: { groups: uids.map((uid) => ({ rules: [{ uid, name: uid }] })) },
});

it('reads one rule', async () => {
  const send = answer(rulesOf('u1', 'u2'));

  await expect(getAlertRule('u2')).resolves.toEqual({ uid: 'u2', name: 'u2' });
  expect(send).toHaveBeenCalledOnce();
  expect(grafanaApi.getUri(send.mock.calls[0][0])).toBe(
    '/graph/api/prometheus/grafana/api/v1/rules?rule_uid=u2'
  );
});

it.each([rulesOf(), rulesOf('u1')])('finds no rule in %j', async (response) => {
  answer(response);

  await expect(getAlertRule('u2')).resolves.toBeNull();
});

it("reads the state changes of a rule's alerts", async () => {
  const send = answer([]);

  await expect(getAlertStateChanges('u1')).resolves.toEqual([]);
  expect(grafanaApi.getUri(send.mock.calls[0][0])).toBe(
    '/graph/api/annotations?alertUID=u1&limit=100'
  );
});

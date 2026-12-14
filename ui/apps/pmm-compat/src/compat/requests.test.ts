import { watchRequests } from './requests';

const SAVES = { methods: ['post', 'PUT'], paths: [/\/api\/things\/[^/]+$/] };

describe('watchRequests', () => {
  const originalFetch = window.fetch;
  let ok: boolean;

  beforeEach(() => {
    ok = true;
    window.fetch = jest.fn(async () => ({ ok }) as Response);
  });

  afterEach(() => {
    window.fetch = originalFetch;
  });

  it('calls back after each matching request that succeeds, by address or request, in any case', async () => {
    const onSuccess = jest.fn();
    watchRequests(SAVES, onSuccess);

    await window.fetch('/graph/api/things/a', { method: 'POST' });
    await window.fetch(new URL('/graph/api/things/b', window.location.origin), {
      method: 'put',
    });
    await window.fetch({
      url: '/graph/api/things/c',
      method: 'PUT',
    } as Request);

    expect(onSuccess).toHaveBeenCalledTimes(3);
  });

  it('ignores other methods, other paths and failed requests', async () => {
    const onSuccess = jest.fn();
    watchRequests(SAVES, onSuccess);

    await window.fetch('/graph/api/things/a');
    await window.fetch('/graph/api/things/a', { method: 'DELETE' });
    await window.fetch('/graph/api/other/a', { method: 'POST' });
    ok = false;
    await window.fetch('/graph/api/things/a', { method: 'POST' });

    expect(onSuccess).not.toHaveBeenCalled();
  });

  it('keeps the watchers set up before', async () => {
    const first = jest.fn();
    const second = jest.fn();
    watchRequests(SAVES, first);
    watchRequests({ methods: ['DELETE'], paths: SAVES.paths }, second);

    await window.fetch('/graph/api/things/a', { method: 'POST' });
    await window.fetch('/graph/api/things/a', { method: 'DELETE' });

    expect(first).toHaveBeenCalledTimes(1);
    expect(second).toHaveBeenCalledTimes(1);
  });

  it('hands back the response it got', async () => {
    watchRequests(SAVES, jest.fn());

    const response = await window.fetch('/graph/api/search');

    expect(response).toEqual({ ok: true });
  });
});

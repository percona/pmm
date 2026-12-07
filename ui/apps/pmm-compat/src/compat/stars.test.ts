import { watchDashboardStars } from './stars';

describe('watchDashboardStars', () => {
  const originalFetch = window.fetch;
  let ok: boolean;

  beforeEach(() => {
    ok = true;
    window.fetch = jest.fn(async () => ({ ok }) as Response);
  });

  afterEach(() => {
    window.fetch = originalFetch;
  });

  it('reports a dashboard starred or unstarred through the user stars API', async () => {
    const onChange = jest.fn();
    watchDashboardStars(onChange);

    await window.fetch('/graph/api/user/stars/dashboard/uid/abc', {
      method: 'POST',
    });
    await window.fetch('/graph/api/user/stars/dashboard/uid/abc', {
      method: 'delete',
    });
    await window.fetch('/graph/api/user/stars/dashboard/42', {
      method: 'POST',
    });

    expect(onChange).toHaveBeenCalledTimes(3);
  });

  it('reports a star saved through the collections API', async () => {
    const onChange = jest.fn();
    watchDashboardStars(onChange);

    await window.fetch(
      new URL(
        '/graph/apis/collections.grafana.app/v1alpha1/namespaces/default/stars/user-1/update/dashboard.grafana.app/Dashboard/abc',
        window.location.origin
      ),
      { method: 'PUT' }
    );

    expect(onChange).toHaveBeenCalledTimes(1);
  });

  it('ignores reading the stars, other requests and failed saves', async () => {
    const onChange = jest.fn();
    watchDashboardStars(onChange);

    await window.fetch('/graph/api/user/stars');
    await window.fetch('/graph/api/dashboards/uid/abc', { method: 'POST' });
    ok = false;
    await window.fetch('/graph/api/user/stars/dashboard/uid/abc', {
      method: 'POST',
    });

    expect(onChange).not.toHaveBeenCalled();
  });

  it('hands back the response it got', async () => {
    watchDashboardStars(jest.fn());

    const response = await window.fetch('/graph/api/search');

    expect(response).toEqual({ ok: true });
  });
});

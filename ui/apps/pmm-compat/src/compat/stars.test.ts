import { watchRequests } from './requests';
import { DASHBOARD_STAR_REQUESTS } from './stars';

describe('DASHBOARD_STAR_REQUESTS', () => {
  const originalFetch = window.fetch;
  let onChange: jest.Mock;

  beforeEach(() => {
    window.fetch = jest.fn(async () => ({ ok: true }) as Response);
    onChange = jest.fn();
    watchRequests(DASHBOARD_STAR_REQUESTS, onChange);
  });

  afterEach(() => {
    window.fetch = originalFetch;
  });

  it('matches a dashboard starred or unstarred through the user stars API', async () => {
    await window.fetch('/graph/api/user/stars/dashboard/uid/abc', {
      method: 'POST',
    });
    await window.fetch('/graph/api/user/stars/dashboard/uid/abc', {
      method: 'DELETE',
    });
    await window.fetch('/graph/api/user/stars/dashboard/42', {
      method: 'POST',
    });

    expect(onChange).toHaveBeenCalledTimes(3);
  });

  it('matches a star saved through the collections API', async () => {
    await window.fetch(
      new URL(
        '/graph/apis/collections.grafana.app/v1alpha1/namespaces/default/stars/user-1/update/dashboard.grafana.app/Dashboard/abc',
        window.location.origin
      ),
      { method: 'PUT' }
    );

    expect(onChange).toHaveBeenCalledTimes(1);
  });

  it('ignores reading the stars and other requests', async () => {
    await window.fetch('/graph/api/user/stars');
    await window.fetch('/graph/api/dashboards/uid/abc', { method: 'POST' });

    expect(onChange).not.toHaveBeenCalled();
  });
});

import type { InternalAxiosRequestConfig } from 'axios';
import { grafanaApi } from './api';
import { getStarredDashboards, unstarDashboard } from './dashboards';

describe('starred dashboards API', () => {
  const originalAdapter = grafanaApi.defaults.adapter;
  let calls: InternalAxiosRequestConfig[];

  beforeEach(() => {
    calls = [];
    grafanaApi.defaults.adapter = async (config) => {
      calls.push(config);
      return { data: [], status: 200, statusText: 'OK', headers: {}, config };
    };
  });

  afterEach(() => {
    grafanaApi.defaults.adapter = originalAdapter;
  });

  it("lists the stars of PMM's organization, whichever one the user has switched to", async () => {
    await getStarredDashboards();

    expect(calls).toHaveLength(1);
    expect(calls[0].url).toBe('/search');
    expect(calls[0].params).toEqual({ starred: true, type: 'dash-db' });
    expect(calls[0].headers.get('X-Grafana-Org-Id')).toBe('1');
  });

  it("unstars in PMM's organization", async () => {
    await unstarDashboard('abc');

    expect(calls).toHaveLength(1);
    expect(calls[0].method).toBe('delete');
    expect(calls[0].url).toBe('/user/stars/dashboard/uid/abc');
    expect(calls[0].headers.get('X-Grafana-Org-Id')).toBe('1');
  });
});

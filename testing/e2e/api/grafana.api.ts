import { APIRequestContext, expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';
import apiEndpoints from '@helpers/apiEndpoints';
import GrafanaHelper from '@helpers/grafana.helper';
import { GrafanaDashboard, GrafanaQueryResponse, GrafanaSearchHit } from '@interfaces/grafana';
import { ScrapeTarget } from '@interfaces/prometheus';

export default class GrafanaApi {
  constructor(private request: APIRequestContext) {}

  changePassword = async (currentPassword: string, newPassword: string) => {
    const headers = { Authorization: `Basic ${GrafanaHelper.getToken('admin', currentPassword)}` };
    const response = await this.request.put('graph/api/user/password', {
      data: { confirmNew: newPassword, newPassword, oldPassword: currentPassword },
      headers,
    });

    expect(
      response.status(),
      `Change user account password API call returned status code: ${response.status()} with error message: ${response.statusText()}`,
    ).toEqual(200);
  };

  createDashboard = async (
    title: string,
    panelTitle: string,
    panel: Record<string, unknown> = { type: 'timeseries' },
  ): Promise<GrafanaDashboard> => {
    const response = await this.request.post(apiEndpoints.grafana.dashboards, {
      data: {
        dashboard: {
          panels: [{ gridPos: { h: 8, w: 12, x: 0, y: 0 }, title: panelTitle, ...panel }],
          schemaVersion: 39,
          title,
        },
        overwrite: false,
      },
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status(), await response.text()).toEqual(200);

    return (await response.json()) as GrafanaDashboard;
  };

  createFolder = async (title: string): Promise<string> => {
    const response = await this.request.post(apiEndpoints.grafana.folders, {
      data: { title },
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status(), await response.text()).toEqual(200);

    return (await response.json()).uid as string;
  };

  createServiceAccountToken = async (name: string, role: 'Editor' | 'Viewer') => {
    const headers = GrafanaHelper.getAuthHeader();
    const account = await this.request.post(apiEndpoints.grafana.serviceAccounts, {
      data: { name, role },
      headers,
    });

    expect(account.status(), await account.text()).toEqual(201);

    const { id } = (await account.json()) as { id: number };
    const token = await this.request.post(`${apiEndpoints.grafana.serviceAccounts}/${id}/tokens`, {
      data: { name },
      headers,
    });

    if (token.status() !== 200) await this.deleteServiceAccount(id);

    expect(token.status(), await token.text()).toEqual(200);

    return { id, key: ((await token.json()) as { key: string }).key };
  };

  deleteDashboard = async (uid: string): Promise<void> => {
    await expect(async () => {
      const response = await this.request.delete(`${apiEndpoints.grafana.dashboardByUid}/${uid}`, {
        headers: GrafanaHelper.getAuthHeader(),
      });

      expect(response.status()).toEqual(200);
    }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TWO_MINUTES });
  };

  deleteDataSource = async (uid: string): Promise<void> => {
    await expect(async () => {
      const response = await this.request.delete(`${apiEndpoints.grafana.datasourceByUid}/${uid}`, {
        headers: GrafanaHelper.getAuthHeader(),
      });

      expect(response.status()).toEqual(200);
    }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TWO_MINUTES });
  };

  deleteFolder = async (uid: string): Promise<void> => {
    await expect(async () => {
      const response = await this.request.delete(`${apiEndpoints.grafana.folders}/${uid}`, {
        headers: GrafanaHelper.getAuthHeader(),
        params: { forceDeleteRules: true },
      });

      expect(response.status()).toEqual(200);
    }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TWO_MINUTES });
  };

  deleteServiceAccount = async (id: number) => {
    const response = await this.request.delete(`${apiEndpoints.grafana.serviceAccounts}/${id}`, {
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status(), await response.text()).toEqual(200);
  };

  enableServiceAccount = async (name: string): Promise<void> => {
    const headers = GrafanaHelper.getAuthHeader();
    const search = await this.request.get(apiEndpoints.grafana.serviceAccountsSearch, {
      headers,
      params: { query: name },
    });

    expect(search.status(), await search.text()).toEqual(200);

    const account = (
      (await search.json()) as { serviceAccounts: { id: number; isDisabled: boolean; name: string }[] }
    ).serviceAccounts.find((serviceAccount) => serviceAccount.name === name);

    expect(account, `Service account ${name} must exist`).toBeDefined();

    if (!account?.isDisabled) return;

    const response = await this.request.patch(`${apiEndpoints.grafana.serviceAccounts}/${account.id}`, {
      data: { isDisabled: false },
      headers,
    });

    expect(response.status(), await response.text()).toEqual(200);
  };

  getActiveTargetByExternalGroup = async (externalGroup: string) =>
    (await this.getActiveTargets()).find(({ labels }) => labels.external_group === externalGroup);

  getActiveTargets = async (): Promise<ScrapeTarget[]> => {
    const headers = { Authorization: `Basic ${GrafanaHelper.getToken()}` };
    const response = await this.request.get('prometheus/api/v1/targets', { headers });

    expect(
      response.status(),
      `Get active targets API call returned status code: ${response.status()} with error message: ${response.statusText()}`,
    ).toEqual(200);

    return (await response.json()).data.activeTargets;
  };

  getAdminSettings = async (): Promise<Record<string, Record<string, string>>> => {
    const response = await this.request.get(apiEndpoints.grafana.adminSettings, {
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status(), await response.text()).toEqual(200);

    return response.json();
  };

  getDataSourceByName = async (name = 'Metrics') => {
    const dataSources = await this.request.get(apiEndpoints.grafana.datasources, {
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(
      dataSources.status(),
      `Get datasource by name API call returned status code: ${dataSources.status()} with error message: ${dataSources.statusText()}`,
    ).toEqual(200);

    return (await dataSources.json()).find((d: { name: string }) => d.name === name);
  };

  getFolders = async (): Promise<{ title: string; uid: string }[]> => {
    const response = await this.request.get(apiEndpoints.grafana.folders, {
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status(), await response.text()).toEqual(200);

    return (await response.json()) as { title: string; uid: string }[];
  };

  getFolderUid = async (title: string): Promise<string> => {
    const uid = (await this.getFolders()).find((folder) => folder.title === title)?.uid;

    expect(uid, `Folder "${title}" must exist`).toBeDefined();

    return uid as string;
  };

  getMetric = async (metricName: string, from = 'now-1m') => {
    const headers = { Authorization: `Basic ${GrafanaHelper.getToken()}` };
    const datasource = await this.getDataSourceByName();
    const requestBody = {
      from,
      queries: [
        {
          datasource: { type: 'prometheus', uid: datasource.uid },
          datasourceId: datasource.uid,
          expr: metricName,
          intervalMs: 1_000,
          maxDataPoints: 100,
        },
      ],
      to: 'now',
    };
    const metric = await this.request.post(apiEndpoints.grafana.dsQuery, { data: requestBody, headers });

    expect(
      metric.status(),
      `Get datasource by name API call returned status code: ${metric.status()} with error message: ${metric.statusText()}`,
    ).toEqual(200);

    return await metric.json();
  };

  /** Runs `rawSql` through `/api/ds/query`, the same route Explore uses, and returns the first frame's columns. */
  queryDataSource = async (uid: string, rawSql: string, type = 'grafana-postgresql-datasource') => {
    const response = await this.request.post(apiEndpoints.grafana.dsQuery, {
      data: {
        from: 'now-5m',
        queries: [{ datasource: { type, uid }, format: 'table', rawQuery: true, rawSql, refId: 'A' }],
        to: 'now',
      },
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status(), await response.text()).toEqual(200);

    const result = ((await response.json()) as GrafanaQueryResponse).results.A;

    expect(result.error, `Query "${rawSql}" failed on data source "${uid}"`).toBeUndefined();

    return result.frames[0]?.data.values ?? [];
  };

  searchDashboards = async (folderUid: string): Promise<GrafanaSearchHit[]> => {
    const response = await this.request.get(apiEndpoints.grafana.search, {
      headers: GrafanaHelper.getAuthHeader(),
      params: { folderUIDs: folderUid, type: 'dash-db' },
    });

    expect(response.status(), await response.text()).toEqual(200);

    return (await response.json()) as GrafanaSearchHit[];
  };

  waitForHealth = async (timeout: Timeouts = Timeouts.TWO_MINUTES) => {
    await expect
      .poll(async () => (await this.request.get(apiEndpoints.grafana.health)).status(), {
        message: 'Timed out waiting for Grafana to report healthy',
        timeout,
      })
      .toBe(200);
  };

  waitForMetric = async (metricName: string, timeout: Timeouts = Timeouts.ONE_MINUTE, from = 'now-1m') => {
    await expect
      .poll(async () => (await this.getMetric(metricName, from)).results.A.frames[0].data.values.length, {
        message: `Timed out waiting for metric data for metric: ${metricName}`,
        timeout,
      })
      .not.toBe(0);
  };

  waitForMetricAbsent = async (metricName: string, from: string, timeout: Timeouts = Timeouts.ONE_MINUTE) => {
    await expect
      .poll(async () => (await this.getMetric(metricName, from)).results.A.frames[0].data.values.length, {
        message: `Metric ${metricName} must have no data since ${from}`,
        timeout,
      })
      .toBe(0);
  };
}

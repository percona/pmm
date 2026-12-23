import { expect, Page } from '@playwright/test';
import { GrafanaFolder, GrafanaUser, GrafanaUserSearchResponse } from '@interfaces/grafana';
import customDashboard from '@testdata/customDashboard.json';

const durationUnits: Record<string, number> = {
  day: 86_400,
  hour: 3_600,
  minute: 60,
  second: 1,
  week: 604_800,
};

// A value as Grafana prints it in a stat, legend or polystat ("1.83K io/s", "961.87 µs", "111.75 KiB", "60.9%"),
// in base units: seconds, bytes, bytes/s, operations/s, or a fraction for a percentage.
export const grafanaValuePattern =
  /^(-?\d+(?:\.\d+)?)(K|M|B|T)?(?: (K|Mil|Bil|Tri))?(?: ?(%|ns|µs|ms|s|B|KiB|MiB|GiB|TiB|B\/s|kB\/s|MB\/s|GB\/s|io\/s|ops\/s))?$/;

const valuePrefixes: Record<string, number> = {
  B: 1e9,
  Bil: 1e9,
  K: 1e3,
  M: 1e6,
  Mil: 1e6,
  T: 1e12,
  Tri: 1e12,
};
const valueUnits: Record<string, number> = {
  '%': 0.01,
  B: 1,
  'B/s': 1,
  'GB/s': 1e9,
  GiB: 1_024 ** 3,
  'io/s': 1,
  'kB/s': 1e3,
  KiB: 1_024,
  'MB/s': 1e6,
  MiB: 1_024 ** 2,
  ms: 1e-3,
  ns: 1e-9,
  'ops/s': 1,
  s: 1,
  TiB: 1_024 ** 4,
  µs: 1e-6,
};

export const parseGrafanaValue = (text: string) => {
  const [, value, prefix, spacedPrefix, unit] = grafanaValuePattern.exec(text.trim()) ?? [];

  if (value === undefined) return NaN;

  return Number(value) * (valuePrefixes[prefix ?? spacedPrefix ?? ''] ?? 1) * (valueUnits[unit ?? ''] ?? 1);
};

export default class GrafanaHelper {
  constructor(private page: Page) {}

  authorize = async (username = 'admin', password = process.env.ADMIN_PASSWORD || 'admin', baseUrl = '') => {
    const authToken = GrafanaHelper.getToken(username, password);

    await this.page.setExtraHTTPHeaders({ Authorization: `Basic ${authToken}` });
    await this.page.request.post(`${baseUrl}graph/login`, {
      data: { password, user: username },
      ignoreHTTPSErrors: true,
    });

    return this.page;
  };

  changePassword = async (oldPassword: string, newPassword: string) => {
    const response = await this.page.request.put('graph/api/user/password', {
      data: { confirmNew: newPassword, newPassword, oldPassword },
      headers: { Authorization: `Basic ${GrafanaHelper.getToken('admin', oldPassword)}` },
      ignoreHTTPSErrors: true,
    });

    expect(
      response.status(),
      `Failed to change user account password! Response message is ${response.statusText()}`,
    ).toEqual(200);
  };

  createCustomDashboard = async (name: string, folderId: number, tags: string[] = ['pmm-qa']) => {
    const response = await this.page.request.post('graph/api/dashboards/db/', {
      data: { dashboard: { ...customDashboard, tags, title: name }, folderId },
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status()).toEqual(200);

    return response;
  };

  createUser = async (username: string, password: string) => {
    const authToken = GrafanaHelper.getToken();
    const response = await this.page.request.post('graph/api/admin/users', {
      data: {
        login: username,
        name: username,
        OrgId: 1,
        password: password,
      },
      headers: { Authorization: `Basic ${authToken}` },
    });

    expect(response.status(), `Create user ${username}`).toEqual(200);

    return (await response.json()).id as number;
  };

  deleteUser = async (userId: number) => {
    const authToken = GrafanaHelper.getToken();
    const response = await this.page.request.delete(`graph/api/admin/users/${userId}`, {
      headers: { Authorization: `Basic ${authToken}` },
    });

    return response;
  };

  findOrCreateUser = async (username: string, password: string) => {
    const existingUser = (await this.listUsers()).users.find((user) => user.login === username);

    if (!existingUser) return { created: true, id: await this.createUser(username, password) };

    // A user left by an earlier run keeps the password it was created with.
    const response = await this.page.request.put(`graph/api/admin/users/${existingUser.id}/password`, {
      data: { password },
      headers: { Authorization: `Basic ${GrafanaHelper.getToken()}` },
    });

    expect(response.status(), `Reset password of user ${username}`).toEqual(200);

    return { created: false, id: existingUser.id };
  };

  findUserByUsername = async (username: string): Promise<GrafanaUser> => {
    const users = await this.listUsers();
    const user = users.users.find((user) => user.login === username);

    if (!user) {
      throw new Error(`User ${username} was not found`);
    }

    return user;
  };

  static getAuthHeader = (username = 'admin', password = process.env.ADMIN_PASSWORD || 'admin') => ({
    Authorization: `Basic ${this.getToken(username, password)}`,
  });

  getDashboard = async (uid: string) => {
    const response = await this.page.request.get(`graph/api/dashboards/uid/${uid}`, {
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(
      response.status(),
      `Get Dashboard api call for dashboard: ${uid} fails with error: ${response.statusText()}`,
    ).toEqual(200);

    return await response.json();
  };

  // NaN for "N/A" or "> 24h", so no comparison on an unavailable duration passes.
  static getDurationSeconds = (text: string): number => {
    const parts = [...text.matchAll(/(\d+)\s+(second|minute|hour|day|week)s?/g)];

    return parts.length
      ? parts.reduce((sum, [, value, unit]) => sum + Number(value) * durationUnits[unit], 0)
      : NaN;
  };

  getFolderDetailsByName = async (folderName: string): Promise<GrafanaFolder> => {
    const response = await this.page.request.get('graph/api/folders', {
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status()).toEqual(200);

    const responseBody = ((await response.json()) as GrafanaFolder[]).find(
      (folder) => folder.title === folderName,
    );

    if (!responseBody) {
      throw new Error(`Failed to get a folder with name ${folderName}`);
    }

    return responseBody;
  };

  static getToken = (username = 'admin', password = process.env.ADMIN_PASSWORD || 'admin') =>
    Buffer.from(`${username}:${password}`).toString('base64');

  listUsers = async () => {
    const response = await this.page.request.get('graph/api/users/search', {
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status()).toEqual(200);

    return (await response.json()) as GrafanaUserSearchResponse;
  };

  setHomeDashboard = async (uid: string) => {
    const authToken = GrafanaHelper.getToken();
    const response = await this.page.request.put('graph/api/user/preferences', {
      data: { homeDashboardUID: uid },
      headers: { Authorization: `Basic ${authToken}` },
    });

    expect(
      response.status(),
      `Failed to set home dashboard: "${uid}" dashboard. Response message is ${response.statusText()}`,
    ).toEqual(200);

    return (await response.json()).id as number;
  };

  setRole = async (userId: number, role: 'Editor' | 'Viewer') => {
    const response = await this.page.request.patch(`graph/api/org/users/${userId}`, {
      data: { role },
      headers: GrafanaHelper.getAuthHeader(),
    });

    expect(response.status(), `Set the role of user ${userId} to ${role}`).toEqual(200);
  };

  signInAs = async (username: string, password: string): Promise<GrafanaUser> => {
    await this.unAuthorize();
    await this.authorize(username, password);

    const response = await this.page.request.get('graph/api/user', {
      headers: GrafanaHelper.getAuthHeader(username, password),
    });

    expect(response.status(), `Sign in as "${username}"`).toEqual(200);

    const user = (await response.json()) as GrafanaUser;

    expect(user.login, `The session must belong to "${username}"`).toEqual(username);

    return user;
  };

  starDashboard = async (uid: string) => {
    const authToken = GrafanaHelper.getToken();
    const response = await this.page.request.post(`graph/api/user/stars/dashboard/uid/${uid}`, {
      headers: { Authorization: `Basic ${authToken}` },
    });

    expect(
      response.status(),
      `Failed to star "${uid}" dashboard. Response message is ${response.statusText()}`,
    ).toEqual(200);

    return (await response.json()).id as number;
  };

  unAuthorize = async () => {
    await this.page.setExtraHTTPHeaders({});
    await this.page.context().clearCookies();
    await this.page.goto('about:blank');
  };
}

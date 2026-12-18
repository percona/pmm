import { PMM_ORG_ID } from 'lib/constants';
import type { StarredDashboard } from 'types/dashboards.types';
import { grafanaApi } from './api';

// The saved order is one list per user: pinning the org keeps another org's
// stars out of it.
const PMM_ORG = { 'X-Grafana-Org-Id': String(PMM_ORG_ID) };

export const getStarredDashboards = async () => {
  const res = await grafanaApi.get<StarredDashboard[]>('/search', {
    params: { starred: true, type: 'dash-db' },
    headers: PMM_ORG,
  });
  return res.data;
};

export const unstarDashboard = async (uid: string) => {
  await grafanaApi.delete(`/user/stars/dashboard/uid/${uid}`, {
    headers: PMM_ORG,
  });
};

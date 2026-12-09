import type { StarredDashboard } from 'types/dashboards.types';
import { grafanaApi } from './api';

export const getStarredDashboards = async () => {
  const res = await grafanaApi.get<StarredDashboard[]>('/search', {
    params: { starred: true, type: 'dash-db' },
  });
  return res.data;
};

export const unstarDashboard = async (uid: string) => {
  await grafanaApi.delete(`/user/stars/dashboard/uid/${uid}`);
};

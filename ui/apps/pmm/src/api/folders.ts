import {
  CreateFolderPayload,
  DashboardFolder,
  FolderSearchHit,
  GetFoldersResponse,
} from 'types/folders.types';
import { grafanaApi } from './api';

export const getDashboardFolders = async () => {
  const res = await grafanaApi.get<GetFoldersResponse>('/folders');
  return res.data;
};

export const searchFolders = async () => {
  const res = await grafanaApi.get<FolderSearchHit[]>('/search', {
    params: { type: 'dash-folder', permission: 'View', limit: 5000 },
  });
  return res.data;
};

export const createDashboardFolder = async (payload: CreateFolderPayload) => {
  const res = await grafanaApi.post<DashboardFolder>('/folders', payload);
  return res.data;
};

import {
  GetPreferenceResponse,
  GetUserResponse,
  UpdatePreferencesBody,
  UpdateUserInfoPayload,
  UserInfo,
  UserOrg,
} from 'types/user.types';
import type { AxiosRequestConfig } from 'axios';
import { api, grafanaApi } from './api';

export const getCurrentUser = async (config?: AxiosRequestConfig) => {
  const res = await grafanaApi.get<GetUserResponse>('/user', config);
  return res.data;
};

export const getCurrentUserOrgs = async () => {
  const res = await grafanaApi.get<UserOrg[]>('/user/orgs');
  return res.data;
};

export const getUserPreferences = async () => {
  const res = await grafanaApi.get<GetPreferenceResponse>('/user/preferences');
  return res.data;
};

export const updatePreferences = async (
  preferences: Partial<UpdatePreferencesBody>
) => {
  const res = await grafanaApi.patch('/user/preferences', preferences);
  return res.data;
};

export const getUserInfo = async () => {
  const res = await api.get<UserInfo>('/users/me');
  return res.data;
};

export const updateUserInfo = async (payload: UpdateUserInfoPayload) => {
  const res = await api.put<UserInfo>('/users/me', payload);
  return res.data;
};

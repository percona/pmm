import { api } from './api';
import {
  PinsResponse,
  PinViewResponse,
  ProblemsResponse,
  Share,
  ShareResponse,
  TimeWindow,
  View,
} from 'types/home.types';

export interface EnsureHomeResponse {
  uid: string;
  url: string;
}

export const ensureHome = async (): Promise<EnsureHomeResponse> => {
  const response = await api.post<EnsureHomeResponse>(
    '/home/ensure',
    undefined,
    { disableNotifications: true }
  );
  return response.data;
};

export const getProblems = async (): Promise<ProblemsResponse> => {
  const response = await api.get<ProblemsResponse>('/home/problems', {
    disableNotifications: true,
  });
  return response.data;
};

export const getAssistantStatus = async (): Promise<boolean> => {
  const response = await api.get('/home/assistant', {
    disableNotifications: true,
    validateStatus: (status) => status === 204 || status === 501,
  });
  return response.status === 204;
};

export const listPins = async (): Promise<PinsResponse> => {
  const response = await api.get<PinsResponse>('/home/views', {
    disableNotifications: true,
  });
  return response.data;
};

export const pinView = async (spec: View): Promise<PinViewResponse> => {
  const response = await api.post<PinViewResponse>('/home/views', {
    spec,
    checkData: false,
  });
  return response.data;
};

export const updatePin = async (id: string, spec: View): Promise<void> => {
  await api.put(`/home/views/${encodeURIComponent(id)}`, { spec });
};

export const deleteView = async (id: string): Promise<void> => {
  await api.delete(`/home/views/${encodeURIComponent(id)}`);
};

export const createShare = async (
  spec: View,
  w: TimeWindow
): Promise<ShareResponse> => {
  const response = await api.post<ShareResponse>('/home/shares', {
    spec,
    from: w.from.toISOString(),
    to: w.to.toISOString(),
  });
  return response.data;
};

export const getShare = async (id: string): Promise<Share> => {
  const response = await api.get<Share>(
    `/home/shares/${encodeURIComponent(id)}`,
    { disableNotifications: true }
  );
  return response.data;
};

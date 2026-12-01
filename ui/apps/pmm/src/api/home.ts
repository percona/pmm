import { api } from './api';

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

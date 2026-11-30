import { grafanaApi } from './api';
import type {
  CreateServiceAccountTokenResponse,
  ServiceAccount,
} from 'types/serviceAccounts.types';

export const createServiceAccount = async (
  name: string,
  role: 'Viewer' | 'Editor' | 'Admin'
): Promise<ServiceAccount> => {
  const res = await grafanaApi.post<ServiceAccount>('serviceaccounts', {
    name,
    role,
  });
  return res.data;
};

export const createServiceAccountToken = async (
  serviceAccountId: number,
  name: string,
  secondsToLive: number
): Promise<CreateServiceAccountTokenResponse> => {
  const res = await grafanaApi.post<CreateServiceAccountTokenResponse>(
    `serviceaccounts/${serviceAccountId}/tokens`,
    { name, secondsToLive }
  );
  return res.data;
};

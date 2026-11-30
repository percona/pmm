export interface ServiceAccount {
  id: number;
  name: string;
  login: string;
  role: string;
}

export interface CreateServiceAccountTokenResponse {
  id: number;
  name: string;
  key: string;
}

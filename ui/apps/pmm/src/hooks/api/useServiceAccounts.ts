import { useMutation, type UseMutationOptions } from '@tanstack/react-query';
import {
  createServiceAccount,
  createServiceAccountToken,
} from 'api/serviceAccounts';

const DAY_SECONDS = 24 * 60 * 60;

export interface ViewerTokenRequest {
  name: string;
  days: number;
}

// Creates a Viewer service account and one token for it; the token's key is shown only once.
export const useCreateViewerToken = (
  options?: Partial<UseMutationOptions<string, Error, ViewerTokenRequest>>
) =>
  useMutation({
    mutationFn: async ({ name, days }) => {
      const account = await createServiceAccount(name, 'Viewer');
      const token = await createServiceAccountToken(
        account.id,
        name,
        days * DAY_SECONDS
      );
      return token.key;
    },
    ...options,
  });

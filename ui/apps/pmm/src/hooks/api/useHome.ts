import { useMutation, UseMutationOptions } from '@tanstack/react-query';
import { ensureHome, EnsureHomeResponse } from 'api/home';
import { ApiError } from 'types/api.types';

export const useEnsureHome = (
  options?: UseMutationOptions<EnsureHomeResponse, ApiError, void>
) =>
  useMutation({
    mutationKey: ['home:ensure'],
    mutationFn: ensureHome,
    ...options,
  });

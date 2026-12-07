import {
  useMutation,
  UseMutationOptions,
  useQuery,
  useQueryClient,
  UseQueryOptions,
} from '@tanstack/react-query';
import {
  getCurrentUser,
  getCurrentUserOrgs,
  getUserInfo,
  getUserPreferences,
  updatePreferences,
  updateUserInfo,
} from 'api/user';
import { ApiError } from 'types/api.types';
import {
  GetPreferenceResponse,
  GetUserResponse,
  UpdatePreferencesBody,
  UpdateUserInfoPayload,
  UserInfo,
  UserOrg,
} from 'types/user.types';

export const USER_PREFERENCES_QUERY_KEY = ['user:preferences'];
export const USER_INFO_QUERY_KEY = ['user:me'];

export const useCurrentUser = (
  options?: Partial<UseQueryOptions<GetUserResponse>>
) =>
  useQuery({
    queryKey: ['user'],
    queryFn: () => getCurrentUser(),
    ...options,
  });

export const useUserInfo = (options?: Partial<UseQueryOptions<UserInfo>>) =>
  useQuery({
    queryKey: USER_INFO_QUERY_KEY,
    queryFn: () => getUserInfo(),
    ...options,
  });

export const useUpdateUserInfo = (
  options?: Partial<
    UseMutationOptions<UserInfo, ApiError, UpdateUserInfoPayload>
  >
) => {
  const queryClient = useQueryClient();
  return useMutation({
    mutationKey: ['user:me:update'],
    mutationFn: (payload) => updateUserInfo(payload),
    onSuccess: (data) => queryClient.setQueryData(USER_INFO_QUERY_KEY, data),
    ...options,
  });
};

export const useCurrentUserOrgs = (
  options?: Partial<UseQueryOptions<UserOrg[]>>
) =>
  useQuery({
    queryKey: ['user:orgs'],
    queryFn: () => getCurrentUserOrgs(),
    ...options,
  });

export const useUserPreferences = (
  options?: Partial<UseQueryOptions<GetPreferenceResponse>>
) =>
  useQuery({
    queryKey: ['user:preferences'],
    queryFn: () => getUserPreferences(),
    select: (data) => {
      return {
        ...data,
        timezone:
          data.timezone === 'browser'
            ? Intl.DateTimeFormat().resolvedOptions().timeZone
            : data.timezone,
      };
    },
    ...options,
  });

export const useUpdatePreferences = (
  options?: Partial<UseMutationOptions<void, ApiError, UpdatePreferencesBody>>
) =>
  useMutation({
    mutationKey: USER_PREFERENCES_QUERY_KEY,
    mutationFn: (preferences: Partial<UpdatePreferencesBody>) =>
      updatePreferences(preferences),
    ...options,
  });

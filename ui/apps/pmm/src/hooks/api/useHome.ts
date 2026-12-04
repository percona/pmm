import {
  useMutation,
  UseMutationOptions,
  useQuery,
  useQueryClient,
  UseQueryOptions,
} from '@tanstack/react-query';
import {
  createShare,
  deleteView,
  ensureHome,
  EnsureHomeResponse,
  getAssistantStatus,
  getProblems,
  getShare,
  listPins,
  pinView,
  updatePin,
} from 'api/home';
import { ApiError } from 'types/api.types';
import {
  PinsResponse,
  PinViewResponse,
  ProblemsResponse,
  Share,
  ShareResponse,
  TimeWindow,
  View,
} from 'types/home.types';

export const PINS_QUERY_KEY = ['home:pins'];

export const useEnsureHome = (
  options?: UseMutationOptions<EnsureHomeResponse, ApiError, void>
) =>
  useMutation({
    mutationKey: ['home:ensure'],
    mutationFn: ensureHome,
    ...options,
  });

export const usePins = (
  options?: Partial<UseQueryOptions<PinsResponse, ApiError>>
) =>
  useQuery({
    queryKey: PINS_QUERY_KEY,
    queryFn: () => listPins(),
    refetchInterval: 5000,
    ...options,
  });

export const useProblems = (
  options?: Partial<UseQueryOptions<ProblemsResponse, ApiError>>
) =>
  useQuery({
    queryKey: ['home:problems'],
    queryFn: () => getProblems(),
    ...options,
  });

export const useAssistantStatus = (
  options?: Partial<UseQueryOptions<boolean, ApiError>>
) =>
  useQuery({
    queryKey: ['home:assistantStatus'],
    queryFn: () => getAssistantStatus(),
    ...options,
  });

export const usePinView = (
  options?: UseMutationOptions<PinViewResponse, ApiError, View>
) => {
  const queryClient = useQueryClient();
  return useMutation({
    mutationKey: ['home:pin'],
    mutationFn: (spec: View) => pinView(spec),
    ...options,
    onSuccess: (...args) => {
      queryClient.invalidateQueries({ queryKey: PINS_QUERY_KEY });
      return options?.onSuccess?.(...args);
    },
  });
};

export const useUpdatePin = (
  options?: UseMutationOptions<void, ApiError, { id: string; spec: View }>
) => {
  const queryClient = useQueryClient();
  return useMutation({
    mutationKey: ['home:updatePin'],
    mutationFn: ({ id, spec }: { id: string; spec: View }) =>
      updatePin(id, spec),
    ...options,
    onSuccess: (...args) => {
      queryClient.invalidateQueries({ queryKey: PINS_QUERY_KEY });
      return options?.onSuccess?.(...args);
    },
  });
};

export const useDeleteView = (
  options?: UseMutationOptions<void, ApiError, string>
) => {
  const queryClient = useQueryClient();
  return useMutation({
    mutationKey: ['home:deleteView'],
    mutationFn: (id: string) => deleteView(id),
    ...options,
    onSuccess: (...args) => {
      queryClient.invalidateQueries({ queryKey: PINS_QUERY_KEY });
      return options?.onSuccess?.(...args);
    },
  });
};

export const useCreateShare = (
  options?: UseMutationOptions<
    ShareResponse,
    ApiError,
    { spec: View; window: TimeWindow }
  >
) =>
  useMutation({
    mutationKey: ['home:createShare'],
    mutationFn: ({ spec, window }: { spec: View; window: TimeWindow }) =>
      createShare(spec, window),
    ...options,
  });

export const useShare = (
  id: string,
  options?: Partial<UseQueryOptions<Share, ApiError>>
) =>
  useQuery({
    queryKey: ['home:share', id],
    queryFn: () => getShare(id),
    retry: false,
    ...options,
  });

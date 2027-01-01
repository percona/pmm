import {
  useMutation,
  UseMutationOptions,
  useQueryClient,
} from '@tanstack/react-query';
import { testMasking, updateOtelSettings } from 'api/otel';
import {
  MaskingRules,
  TestMaskingRequest,
  TestMaskingResponse,
} from 'types/otel.types';
import { Settings } from 'types/settings.types';
import { SETTINGS_QUERY_KEY } from './useSettings';

export const useUpdateOtelSettings = (
  options?: Partial<UseMutationOptions<Settings, Error, MaskingRules>>
) => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: updateOtelSettings,
    ...options,
    onSuccess: (data, ...args) => {
      void queryClient.invalidateQueries({ queryKey: SETTINGS_QUERY_KEY });
      options?.onSuccess?.(data, ...args);
    },
  });
};

// testing rules changes nothing on the server, so no queries are invalidated
export const useTestMasking = (
  options?: Partial<
    UseMutationOptions<TestMaskingResponse, Error, TestMaskingRequest>
  >
) =>
  useMutation({
    mutationFn: testMasking,
    ...options,
  });

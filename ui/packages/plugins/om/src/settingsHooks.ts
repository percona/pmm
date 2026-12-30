/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { OmApiError, request } from './api';
import { PBM_KEY } from './pbmHooks';
import type {
  OmSetting,
  OmSettingScope,
  OmSettingsResponse,
  OmUpdateBackupStorageRequest,
  OmUpdateBackupStorageResponse,
  OmUpdateSettingsRequest,
} from './types';

export const SETTINGS_KEY = 'om:settings';
export const ADMIN_SETTINGS_KEY = 'om:adminSettings';

const scopeQuery = (scope: OmSettingScope): string => {
  const params = new URLSearchParams();
  if (scope.cluster_id) {
    params.set('cluster_id', scope.cluster_id);
  }
  if (scope.project_id) {
    params.set('project_id', scope.project_id);
  }
  const query = params.toString();
  return query ? `?${query}` : '';
};

/** The Operations settings resolved for a scope, as any role reads them: admin-only values withheld. */
export function useOmSettings(
  scope: OmSettingScope,
  {
    enabled = true,
    pollMs = false,
  }: { enabled?: boolean; pollMs?: number | false } = {}
) {
  return useQuery<OmSetting[]>({
    queryKey: [SETTINGS_KEY, scope],
    enabled,
    refetchInterval: pollMs,
    queryFn: async () => {
      const { settings } = await request<OmSettingsResponse>(
        `/settings${scopeQuery(scope)}`
      );
      return settings ?? [];
    },
  });
}

/** The Operations settings resolved for a scope with admin-only values, which only an admin may request. */
export function useOmAdminSettings(
  scope: OmSettingScope,
  { enabled, pollMs = false }: { enabled: boolean; pollMs?: number | false }
) {
  return useQuery<OmSetting[]>({
    queryKey: [ADMIN_SETTINGS_KEY, scope],
    enabled,
    refetchInterval: pollMs,
    queryFn: async () => {
      const { settings } = await request<OmSettingsResponse>(
        `/adminSettings${scopeQuery(scope)}`
      );
      return settings ?? [];
    },
  });
}

/** Re-read every scope's settings, for a write or a confirmed configure that changed them. */
export const useInvalidateSettings = () => {
  const queryClient = useQueryClient();
  return () => {
    queryClient.invalidateQueries({ queryKey: [SETTINGS_KEY] });
    queryClient.invalidateQueries({ queryKey: [ADMIN_SETTINGS_KEY] });
  };
};

/** Longer than the 60 s nginx waits for PMM, so its own answer comes first. */
const WRITE_TIMEOUT_MS = 90_000;

/** A write that PMM did not answer in time, so whether it took effect is not known. */
export class OmNoAnswerError extends Error {}

/** Why a write failed, in words. */
export const writeErrorText = (
  error: Error,
  noAnswer = 'PMM did not answer, so it is not known whether the change was saved.'
): string => (error instanceof OmNoAnswerError ? noAnswer : error.message);

/** Send a write that ends after a time limit, with an OmNoAnswerError. */
export const requestWrite = async <T>(
  method: 'POST' | 'PUT' | 'DELETE',
  path: string,
  body?: unknown
): Promise<T> => {
  try {
    return await request<T>(path, {
      method,
      body: JSON.stringify(body),
      signal: AbortSignal.timeout(WRITE_TIMEOUT_MS),
    });
  } catch (error) {
    const timedOut =
      error instanceof OmApiError
        ? error.status === 504
        : (error as Error).name === 'TimeoutError';
    throw timedOut ? new OmNoAnswerError('PMM did not answer') : error;
  }
};

/** Change plain settings for a scope with `PUT /v1/om/settings`. */
export function useUpdateSettings() {
  const invalidate = useInvalidateSettings();
  return useMutation<OmSetting[], Error, OmUpdateSettingsRequest>({
    // Offline it fails at once: a paused write would hold its dialog and be sent much later.
    networkMode: 'always',
    mutationFn: async (body) => {
      const { settings } = await requestWrite<OmSettingsResponse>(
        'PUT',
        '/settings',
        body
      );
      return settings ?? [];
    },
    onSuccess: invalidate,
    onError: (error) => {
      if (error instanceof OmNoAnswerError) {
        invalidate();
      }
    },
  });
}

/** What a backup storage write left: the scope's settings, and the configure a cluster's change became, if any. */
export interface BackupStorageWrite {
  settings: OmSetting[];
  operationId: string | null;
}

/** Change a scope's backup storage and typed keys with `PUT /v1/om/settings/backupStorage`, a cluster's as the configure it returns; gcTime 0 drops the keys with the mutation once it is reset. */
export function useUpdateBackupStorage() {
  const queryClient = useQueryClient();
  const invalidate = useInvalidateSettings();
  // A configure opened here, or one that refused the write, changes the cluster's backup badge.
  const invalidatePbm = () =>
    queryClient.invalidateQueries({ queryKey: PBM_KEY });
  return useMutation<BackupStorageWrite, Error, OmUpdateBackupStorageRequest>({
    gcTime: 0,
    networkMode: 'always',
    mutationFn: async (body) => {
      const { settings, operation_id } =
        await requestWrite<OmUpdateBackupStorageResponse>(
          'PUT',
          '/settings/backupStorage',
          body
        );
      return { settings: settings ?? [], operationId: operation_id || null };
    },
    onSuccess: (write) => {
      invalidate();
      if (write.operationId) {
        invalidatePbm();
      }
    },
    onError: (error) => {
      invalidatePbm();
      if (error instanceof OmNoAnswerError) {
        invalidate();
      }
    },
  });
}

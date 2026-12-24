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
import { request } from './api';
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

/** Change plain settings for a scope with `PUT /v1/om/settings`. */
export function useUpdateSettings() {
  const invalidate = useInvalidateSettings();
  return useMutation<OmSetting[], Error, OmUpdateSettingsRequest>({
    mutationFn: async (body) => {
      const { settings } = await request<OmSettingsResponse>('/settings', {
        method: 'PUT',
        body: JSON.stringify(body),
      });
      return settings ?? [];
    },
    onSuccess: invalidate,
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
    mutationFn: async (body) => {
      const { settings, operation_id } =
        await request<OmUpdateBackupStorageResponse>(
          '/settings/backupStorage',
          { method: 'PUT', body: JSON.stringify(body) }
        );
      return { settings: settings ?? [], operationId: operation_id || null };
    },
    onSuccess: (write) => {
      invalidate();
      if (write.operationId) {
        invalidatePbm();
      }
    },
    onError: invalidatePbm,
  });
}

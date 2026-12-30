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
import type { OmListStorageKeysResponse } from './types';

export const STORAGE_KEYS_KEY = ['om', 'storage-keys'] as const;

/** Aligned with the managed scan, which finds what is on the hosts. */
const STORAGE_KEYS_POLL_MS = 30000;

/** The storage keys PMM placed on hosts that a person should know about, admin-only; of one cluster when its id is given, or only those on hosts of clusters PMM does not manage. */
export function useStorageKeys({
  clusterId,
  onlyUnmanaged = false,
  enabled,
}: {
  clusterId?: string;
  onlyUnmanaged?: boolean;
  enabled: boolean;
}) {
  const query = new URLSearchParams({
    ...(clusterId && { cluster_id: clusterId }),
    ...(onlyUnmanaged && { only_unmanaged: 'true' }),
  }).toString();
  return useQuery<OmListStorageKeysResponse>({
    queryKey: [...STORAGE_KEYS_KEY, query],
    enabled,
    queryFn: () =>
      request<OmListStorageKeysResponse>(`/storageKeys${query && `?${query}`}`),
    refetchInterval: STORAGE_KEYS_POLL_MS,
  });
}

/** Record that a storage key is replaced at the storage provider, or that it got another secret there and kept its access key id. */
export function useConfirmStorageKeyReplaced() {
  const queryClient = useQueryClient();
  return useMutation<
    unknown,
    Error,
    { keyRef: string; secretChanged: boolean }
  >({
    mutationFn: ({ keyRef, secretChanged }) =>
      request(`/storageKeys/${encodeURIComponent(keyRef)}:confirmReplaced`, {
        method: 'POST',
        body: JSON.stringify(secretChanged ? { secret_changed: true } : {}),
      }),
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: STORAGE_KEYS_KEY }),
  });
}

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

import { useEffect, useRef } from 'react';
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryKey,
} from '@tanstack/react-query';
import { request } from './api';
import { OPERATIONS_KEY } from './operationHooks';
import { PBM_KEY } from './pbmHooks';
import { requestWrite, useInvalidateSettings } from './settingsHooks';
import type {
  OmDeleteBackupResponse,
  OmListBackupsResponse,
  OmOperation,
  OmRunBackupResponse,
} from './types';

const BACKUPS_KEY = ['om:backups'];
export const SCHEDULE_KEY = ['om:backup-schedule'];
export const SCHEDULED_BACKUPS_KEY = ['om:scheduled-backups'];

/** What a backup or a delete changes once it settles. */
export const BACKUP_KEYS: readonly QueryKey[] = [
  PBM_KEY,
  BACKUPS_KEY,
  SCHEDULE_KEY,
  SCHEDULED_BACKUPS_KEY,
];

/** Aligned with the backup summaries, which the same scans feed. */
export const BACKUPS_POLL_MS = 30000;

export interface BackupsPage {
  pageIndex: number;
  pageSize: number;
}

/** A page of a managed cluster's backups, newest first, from `GET /v1/om/clusters/{id}/backups`; no page reads them all. */
export function useClusterBackups(
  clusterId: string,
  page: BackupsPage | null,
  { enabled = true }: { enabled?: boolean } = {}
) {
  return useQuery<OmListBackupsResponse>({
    queryKey: [...BACKUPS_KEY, clusterId, page],
    enabled,
    placeholderData: keepPreviousData,
    queryFn: () =>
      request<OmListBackupsResponse>(
        `/clusters/${encodeURIComponent(clusterId)}/backups${
          page ? `?page_size=${page.pageSize}&page_index=${page.pageIndex}` : ''
        }`
      ),
    refetchInterval: BACKUPS_POLL_MS,
  });
}

/** Re-read a cluster's backups and summary each time its open operation starts, moves on or ends; undefined until it is known, null for none. */
export function useRefreshBackupsOnChange(
  open: OmOperation | null | undefined
) {
  const queryClient = useQueryClient();
  const seen = useRef<string | null>(null);
  const state = open === undefined ? null : `${open?.id}:${open?.status}`;
  useEffect(() => {
    if (state === null || seen.current === state) {
      return;
    }
    if (seen.current !== null) {
      BACKUP_KEYS.forEach((queryKey) =>
        queryClient.invalidateQueries({ queryKey })
      );
    }
    seen.current = state;
  }, [state, queryClient]);
}

/** Re-read what a trigger changes, or what its refusal shows to have changed. */
export function useInvalidateBackups() {
  const queryClient = useQueryClient();
  const invalidateSettings = useInvalidateSettings();
  return () => {
    invalidateSettings();
    [OPERATIONS_KEY, ...BACKUP_KEYS].forEach((queryKey) =>
      queryClient.invalidateQueries({ queryKey })
    );
  };
}

/** Start a logical backup of a managed cluster, kept by a rule of its policy or by none, from `POST /v1/om/clusters/{id}:runBackup`; returns the open one if there is one. */
export function useRunBackup() {
  const invalidate = useInvalidateBackups();
  return useMutation<
    OmRunBackupResponse,
    Error,
    { clusterId: string; ruleId: string }
  >({
    // Offline it fails at once: a paused write would be sent much later.
    networkMode: 'always',
    mutationFn: ({ clusterId, ruleId }) =>
      requestWrite<OmRunBackupResponse>(
        'POST',
        `/clusters/${encodeURIComponent(clusterId)}:runBackup`,
        ruleId ? { rule_id: ruleId } : {}
      ),
    onSettled: invalidate,
  });
}

/** Start deleting a backup from its storage, from `DELETE /v1/om/backups/{id}`; returns the open delete if there is one. */
export function useDeleteBackup() {
  const invalidate = useInvalidateBackups();
  return useMutation<OmDeleteBackupResponse, Error, string>({
    // Offline it fails at once: a paused write would be sent much later.
    networkMode: 'always',
    mutationFn: (backupId) =>
      requestWrite<OmDeleteBackupResponse>(
        'DELETE',
        `/backups/${encodeURIComponent(backupId)}`
      ),
    onSettled: invalidate,
  });
}

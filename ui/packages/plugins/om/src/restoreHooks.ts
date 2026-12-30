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

import { useEffect } from 'react';
import {
  useMutation,
  useQuery,
  useQueryClient,
  type QueryKey,
} from '@tanstack/react-query';
import { useAuth } from '@pmm-extensions/api';
import { request } from './api';
import { BACKUP_KEYS, useInvalidateBackups } from './backupHooks';
import { useOperationActions } from './operationActions';
import {
  isOperationProgressing,
  useAbandonOperation,
  useCancelOperation,
  useConfirmOperation,
  useOmOperation,
  useResumeOperation,
} from './operationHooks';
import { useRefreshPbmAfterOperation } from './pbmHooks';
import type {
  OmAllowWritesResponse,
  OmBackupRisks,
  OmOperation,
  OmRestore,
  OmRestoreReport,
  OmRestoreTriggerResponse,
} from './types';

const BACKUP_RISKS_KEY = ['om:backup-risks'];
const RESTORE_CHECKS_KEY = ['om:restore-checks'];
const RESTORES_KEY = ['om:restores'];

/** What a restore, or a lift of its write block, changes once it settles. */
export const RESTORE_KEYS: readonly QueryKey[] = [...BACKUP_KEYS, RESTORES_KEY];

/** Cadence of a restore's own read while it runs (ms); its steps are read more often. */
const RESTORE_POLL_MS = 5000;

/** Cadence of a restore's own read while it waits on people (ms). */
const RESTORE_IDLE_MS = 10000;

/** The collections that make a backup doubtful, from `GET /v1/om/backupRisks/{id}`, which answers admins only. */
export function useBackupRisks(backupId: string | null) {
  const { canMutate } = useAuth();
  return useQuery<OmBackupRisks>({
    queryKey: [...BACKUP_RISKS_KEY, backupId],
    enabled: canMutate && Boolean(backupId),
    queryFn: () =>
      request<OmBackupRisks>(
        `/backupRisks/${encodeURIComponent(backupId ?? '')}`
      ),
  });
}

/** The report of a finished restore check, from `GET /v1/om/restoreChecks/{id}`, which answers admins only. */
export function useRestoreReport(checkId: string | null) {
  const { canMutate } = useAuth();
  return useQuery<OmRestoreReport>({
    queryKey: [...RESTORE_CHECKS_KEY, checkId],
    enabled: canMutate && Boolean(checkId),
    queryFn: () =>
      request<OmRestoreReport>(
        `/restoreChecks/${encodeURIComponent(checkId ?? '')}`
      ),
  });
}

/** A restore as it stood at a version of its operation, from `GET /v1/om/restores/{id}`, which answers admins only. */
export function useRestore(
  operationId: string | null,
  operation: OmOperation | undefined,
  /** Who reads it: readers that know different versions of the operation would refetch a shared read in turns. */
  reader: 'dialog' | 'list' = 'dialog'
) {
  const { canMutate } = useAuth();
  const version = operation?.version;
  const read = useQuery<{ restore: OmRestore; version: number | undefined }>({
    queryKey: [...RESTORES_KEY, operationId, reader],
    enabled: canMutate && Boolean(operationId),
    queryFn: async () => ({
      version,
      restore: await request<OmRestore>(
        `/restores/${encodeURIComponent(operationId ?? '')}`
      ),
    }),
    refetchInterval: (query) => {
      if (!operation) {
        return false;
      }
      if (isOperationProgressing(operation)) {
        return RESTORE_POLL_MS;
      }
      // Somebody may still allow writes after a restore was given up.
      const blocked =
        operation.status === 'abandoned' &&
        !operation.superseded_by &&
        query.state.data?.restore.write_block !== 'WRITE_BLOCK_STATE_OFF';
      return operation.status === 'failed' || blocked ? RESTORE_IDLE_MS : false;
    },
    refetchIntervalInBackground: true,
  });
  const { refetch } = read;
  const behind =
    read.data !== undefined &&
    version !== undefined &&
    read.data.version !== version;
  useEffect(() => {
    if (behind) {
      void refetch();
    }
  }, [behind, version, refetch]);
  return {
    restore: read.data?.restore,
    /** Whether it was read at the version the operation has now. */
    current: read.data !== undefined && !behind,
    error: read.error?.message ?? '',
    readAgain: () => void refetch(),
  };
}

/** Re-read what a restore's triggers change, or what a refusal shows to have changed. */
function useInvalidateRestores() {
  const queryClient = useQueryClient();
  const invalidateBackups = useInvalidateBackups();
  return () => {
    invalidateBackups();
    void queryClient.invalidateQueries({ queryKey: RESTORES_KEY });
  };
}

/** Check what a restore of a backup would change, from `POST /v1/om/backups/{id}:checkRestore`; returns the open check if there is one. */
export function useCheckRestore() {
  const invalidate = useInvalidateRestores();
  return useMutation<OmRestoreTriggerResponse, Error, string>({
    mutationFn: (backupId) =>
      request<OmRestoreTriggerResponse>(
        `/backups/${encodeURIComponent(backupId)}:checkRestore`,
        { method: 'POST', body: '{}' }
      ),
    onSettled: invalidate,
  });
}

/** Start a restore of a checked backup, from `POST /v1/om/backups/{id}:restore`; it changes nothing until it is confirmed. */
export function useRunRestore() {
  const invalidate = useInvalidateRestores();
  return useMutation<
    OmRestoreTriggerResponse,
    Error,
    { backupId: string; checkId: string }
  >({
    mutationFn: ({ backupId, checkId }) =>
      request<OmRestoreTriggerResponse>(
        `/backups/${encodeURIComponent(backupId)}:restore`,
        {
          method: 'POST',
          body: JSON.stringify({ check_operation_id: checkId }),
        }
      ),
    onSettled: invalidate,
  });
}

/** Ask to lift the write block PMM left on a cluster, from `POST /v1/om/clusters/{id}:allowWrites`; it waits for a confirmation. */
export function useAllowWrites() {
  const invalidate = useInvalidateRestores();
  return useMutation<OmAllowWritesResponse, Error, string>({
    mutationFn: (clusterId) =>
      request<OmAllowWritesResponse>(
        `/clusters/${encodeURIComponent(clusterId)}:allowWrites`,
        { method: 'POST', body: '{}' }
      ),
    onSettled: invalidate,
  });
}

/** Say that a partly restored cluster was repaired in another way, from `POST /v1/om/clusters/{id}:markRepaired`. */
export function useMarkRepaired() {
  const invalidate = useInvalidateRestores();
  return useMutation<
    OmRestoreTriggerResponse,
    Error,
    { clusterId: string; confirmPhrase: string }
  >({
    mutationFn: ({ clusterId, confirmPhrase }) =>
      request<OmRestoreTriggerResponse>(
        `/clusters/${encodeURIComponent(clusterId)}:markRepaired`,
        {
          method: 'POST',
          body: JSON.stringify({ confirm_phrase: confirmPhrase }),
        }
      ),
    onSettled: invalidate,
  });
}

/** Follows a restore through what others do to it, with the actions of an admin and the latest refusal. */
export function useRestoreOperation(operationId: string) {
  const read = useOmOperation(operationId, {
    pollAwaiting: true,
    pollFailed: true,
  });
  const operation = read.data?.operation;
  useRefreshPbmAfterOperation(operation, RESTORE_KEYS);
  const restore = useRestore(operationId, operation);
  const confirm = useConfirmOperation();
  const cancel = useCancelOperation();
  const resume = useResumeOperation();
  const abandon = useAbandonOperation();
  const { act, refused } = useOperationActions(operation);

  const version = operation?.version;
  const sentNow = (
    action: Pick<typeof confirm, 'variables' | 'isPending' | 'isSuccess'>
  ) =>
    action.variables?.version === version &&
    (action.isPending || action.isSuccess);
  // A refusal often means that the operation has moved on.
  const onRefused = () => void read.refetch();

  return {
    operation,
    steps: read.data?.steps ?? [],
    readError: read.error?.message ?? '',
    readAgain: () => void read.refetch(),
    restore,
    refused,
    // Until the operation is read again, one just acted on shows a state it has left.
    busy:
      !read.isFetchedAfterMount ||
      [confirm, cancel, resume, abandon].some(sentNow),
    /** What an abandon sent from here did with the write block. */
    abandoned: abandon.data,
    onConfirm: (extra: {
      confirmPhrase: string;
      resumeBackupSchedules?: boolean;
    }) => act('confirm', confirm, { onRefused, extra }),
    onCancel: (done: () => void) =>
      act('cancel', cancel, { onSuccess: done, onRefused }),
    onResume: () => act('resume', resume, { onRefused }),
    onAbandon: (
      extra: { confirmPhrase?: string; allowWrites?: boolean },
      done: () => void
    ) => act('abandon', abandon, { extra, onSuccess: done, onRefused }),
  };
}

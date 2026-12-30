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

import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { request } from './api';
import {
  BACKUP_KEYS,
  BACKUPS_POLL_MS,
  SCHEDULE_KEY,
  SCHEDULED_BACKUPS_KEY,
  type BackupsPage,
} from './backupHooks';
import { requestWrite } from './settingsHooks';
import type {
  OmBackupPoliciesResponse,
  OmBackupPolicy,
  OmBackupPolicyInput,
  OmBackupPolicyPreview,
  OmBackupSchedule,
  OmListScheduledBackupsResponse,
} from './types';

const POLICIES_KEY = ['om:backup-policies'];

/** While PMM compares a cluster's backups with new rules, which mostly ends with its next pass. */
const COMPARING_POLL_MS = 5000;

const policiesQuery = {
  queryKey: POLICIES_KEY,
  refetchInterval: BACKUPS_POLL_MS,
  queryFn: () => request<OmBackupPoliciesResponse>('/backupPolicies'),
};

const policiesOf = ({ policies }: OmBackupPoliciesResponse): OmBackupPolicy[] =>
  policies ?? [];

/** Every backup policy with its rules and the managed clusters it applies to, from `GET /v1/om/backupPolicies`. */
export const useBackupPolicies = () =>
  useQuery({ ...policiesQuery, select: policiesOf });

/** The same, with what the global scope, each project and each managed cluster set. */
export const useBackupPoliciesAndScopes = () => useQuery(policiesQuery);

/** A managed cluster's policy and what it does there, from `GET /v1/om/clusters/{id}/backupSchedule`. */
export function useBackupSchedule(clusterId: string) {
  return useQuery<OmBackupSchedule>({
    queryKey: [...SCHEDULE_KEY, clusterId],
    refetchInterval: ({ state }) =>
      state.data?.comparing ? COMPARING_POLL_MS : BACKUPS_POLL_MS,
    queryFn: () => request<OmBackupSchedule>(schedulePath(clusterId)),
  });
}

/** A page of what became of a cluster's due times, the latest first, from `GET /v1/om/clusters/{id}/scheduledBackups`. */
export function useScheduledBackups(clusterId: string, page: BackupsPage) {
  return useQuery<OmListScheduledBackupsResponse>({
    queryKey: [...SCHEDULED_BACKUPS_KEY, clusterId, page],
    placeholderData: keepPreviousData,
    refetchInterval: BACKUPS_POLL_MS,
    queryFn: () =>
      request<OmListScheduledBackupsResponse>(
        `/clusters/${encodeURIComponent(clusterId)}/scheduledBackups?page_size=${page.pageSize}&page_index=${page.pageIndex}`
      ),
  });
}

/** Re-read what a change of a policy or of a cluster's schedule shows in. */
export function useInvalidateSchedules() {
  const queryClient = useQueryClient();
  return () => {
    [POLICIES_KEY, ...BACKUP_KEYS].forEach((queryKey) =>
      queryClient.invalidateQueries({ queryKey })
    );
  };
}

/** A new policy, or a change of the one given. */
export interface PolicyWrite {
  policy: OmBackupPolicy | null;
  input: OmBackupPolicyInput;
  /** The digest of the backups the change may delete. */
  confirmedDigest?: string;
}

/** A write of a policy or a schedule; offline it fails at once, as one sent later could delete backups nobody expects to go. */
function useScheduleWrite<T, V>(mutationFn: (variables: V) => Promise<T>) {
  const invalidate = useInvalidateSchedules();
  return useMutation<T, Error, V>({
    networkMode: 'always',
    mutationFn,
    onSettled: invalidate,
  });
}

const policyPath = (policyId: string): string =>
  `/backupPolicies/${encodeURIComponent(policyId)}`;

const schedulePath = (clusterId: string): string =>
  `/clusters/${encodeURIComponent(clusterId)}/backupSchedule`;

/** Create a policy with `POST /v1/om/backupPolicies`, or change one with `PUT /v1/om/backupPolicies/{id}`. */
export const useSaveBackupPolicy = () =>
  useScheduleWrite(({ policy, input, confirmedDigest = '' }: PolicyWrite) =>
    policy
      ? requestWrite<{ policy: OmBackupPolicy }>(
          'PUT',
          policyPath(policy.policy_id),
          {
            ...input,
            version: policy.version,
            confirmed_digest: confirmedDigest,
          }
        )
      : requestWrite<{ policy: OmBackupPolicy }>(
          'POST',
          '/backupPolicies',
          input
        )
  );

/** Ask which backups a change of a policy deletes, from `POST /v1/om/backupPolicies/{id}:previewUpdate`; it changes nothing. */
export const usePreviewBackupPolicy = () =>
  useMutation<
    OmBackupPolicyPreview,
    Error,
    { policy: OmBackupPolicy; input: OmBackupPolicyInput }
  >({
    networkMode: 'always',
    mutationFn: ({ policy, input }) =>
      requestWrite<OmBackupPolicyPreview>(
        'POST',
        `${policyPath(policy.policy_id)}:previewUpdate`,
        { update: { ...input, version: policy.version } }
      ),
  });

/** Delete a policy with `DELETE /v1/om/backupPolicies/{id}`; the backups its rules took stay. */
export const useDeleteBackupPolicy = () =>
  useScheduleWrite((policyId: string) =>
    requestWrite('DELETE', policyPath(policyId))
  );

/** Let the policy delete exactly the backups that wait for it, with `POST /v1/om/clusters/{id}/backupSchedule:confirmDeletions`. */
export const useConfirmBackupDeletions = () =>
  useScheduleWrite(
    ({ clusterId, digest }: { clusterId: string; digest: string }) =>
      requestWrite('POST', `${schedulePath(clusterId)}:confirmDeletions`, {
        digest,
      })
  );

/** End the hold a restore put on a cluster's scheduled backups, with `POST /v1/om/clusters/{id}/backupSchedule:resume`. */
export const useResumeBackupSchedules = () =>
  useScheduleWrite((clusterId: string) =>
    requestWrite('POST', `${schedulePath(clusterId)}:resume`, {})
  );

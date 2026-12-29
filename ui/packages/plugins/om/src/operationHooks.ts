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

/**
 * The managed-cluster operation lifecycle, served by pmm-managed at `/v1/om/operations`,
 * and the uninstall trigger + readiness report the confirm flow drives.
 *
 * A different shape from the bootstrap run in `inventoryHooks.ts`: an operation is not a
 * run of steps a page watches to completion but a state machine an operator drives -
 * trigger to `checking`, poll to `awaiting_confirmation`, confirm to `running`. The
 * transport (`request`) and the snake_case wire are shared with the rest of OM.
 */

import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { useEffect, useRef } from 'react';
import { request } from './api';
import { useTriggerOmTopologyRun } from './topologyHooks';
import type {
  OmAbandonOperationResponse,
  OmBackupConfigurePlan,
  OmConfigurePbmResponse,
  OmGetOperationResponse,
  OmImportReport,
  OmInstallPbmRequest,
  OmInstallPbmResponse,
  OmOperation,
  OmOperationStatus,
  OmProject,
  OmTriggerElevationFixRequest,
  OmTriggerElevationFixResponse,
  OmTriggerImportRequest,
  OmTriggerImportResponse,
  OmReleasePlan,
  OmReleaseReport,
  OmTriggerReleaseRequest,
  OmTriggerReleaseResponse,
  OmTriggerUninstallResponse,
  OmUninstallPbmResponse,
  OmUninstallReport,
} from './types';

export const OPERATIONS_KEY = ['om', 'operations'] as const;
const PROJECTS_KEY = ['om', 'projects'] as const;
const HOSTS_KEY = ['om', 'inventory', 'hosts'] as const;
const SERVICES_KEY = ['om', 'inventory', 'services'] as const;

/** Poll cadence while an operation is progressing (ms). */
const OPERATION_POLL_MS = 3000;

/** Idle cadence for the operation list (ms): slow enough to notice a trigger from elsewhere. */
const OPERATION_IDLE_MS = 30000;

/** Cadence for an open dialog's operation that waits on people, for an approval or, failed, for a resume or abandon (ms). */
const OPERATION_AWAITING_MS = 10000;

/**
 * Statuses in which an operation holds its cluster: another operation cannot start, so a
 * trigger stays visible but disabled. `awaiting_confirmation` is included - a dialog left
 * open still owns the cluster.
 */
const BUSY_STATUSES: readonly OmOperationStatus[] = [
  'checking',
  'verify_pending',
  'awaiting_confirmation',
  'queued',
  'running',
  'cancelling',
];

/**
 * Statuses in which an operation changes on its own, so a watcher keeps polling - `verify_pending`
 * too, but not `awaiting_confirmation`, which waits on the operator rather than the server.
 */
const PROGRESSING_STATUSES: readonly OmOperationStatus[] = [
  'checking',
  'verify_pending',
  'queued',
  'running',
  'cancelling',
];

/**
 * Statuses in which an operation holds its cluster but has not begun tearing it down, so its
 * dialog can be reopened to confirm or cancel it rather than leaving the action a dead end.
 */
const PENDING_STATUSES: readonly OmOperationStatus[] = [
  'checking',
  'verify_pending',
  'awaiting_confirmation',
  'queued',
];

/**
 * Statuses in which an operation has settled: it no longer holds its cluster, and the managed
 * status it changed is now final, so the views it affects are worth refreshing once.
 */
const TERMINAL_STATUSES: readonly OmOperationStatus[] = [
  'succeeded',
  'failed',
  'cancelled',
  'rolled_back',
  'abandoned',
];

/** Whether an operation still holds its cluster, for gating a second trigger. */
export function isOperationBusy(op: Pick<OmOperation, 'status'>): boolean {
  return BUSY_STATUSES.includes(op.status);
}

/** Whether an operation has reached a terminal state. */
export function isOperationTerminal(op: Pick<OmOperation, 'status'>): boolean {
  return TERMINAL_STATUSES.includes(op.status);
}

/** Whether an operation holds its cluster but can still be reopened to confirm or cancel. */
export function isOperationPending(op: Pick<OmOperation, 'status'>): boolean {
  return PENDING_STATUSES.includes(op.status);
}

/** Whether an operation is still moving on its own, for a poll cadence. */
export function isOperationProgressing(
  op: Pick<OmOperation, 'status'>
): boolean {
  return PROGRESSING_STATUSES.includes(op.status);
}

/**
 * Every managed-cluster operation, newest first, from `GET /v1/om/operations`.
 *
 * Read whole rather than per cluster so one query gates every row's trigger: a host
 * carries services from more than one cluster, and asking per cluster would be a request
 * per menu item. Polls fast while any operation is progressing and slowly otherwise, so a
 * trigger started on another page appears here too.
 */
export function useOmOperations() {
  return useQuery<OmOperation[]>({
    queryKey: OPERATIONS_KEY,
    queryFn: async () => {
      const { operations } = await request<{ operations?: OmOperation[] }>(
        '/operations'
      );
      return operations ?? [];
    },
    refetchInterval: (query) =>
      (query.state.data ?? []).some(isOperationProgressing)
        ? OPERATION_POLL_MS
        : OPERATION_IDLE_MS,
    // See useOmInventoryHosts: a backgrounded tab otherwise pauses polling with nothing
    // to unstick it, freezing a cluster on a "removing" badge after the teardown landed.
    refetchIntervalInBackground: true,
    placeholderData: keepPreviousData,
  });
}

/**
 * One operation and its dispatched steps from `GET /v1/om/operations/{id}`, polled while it progresses;
 * `pollAwaiting` and `pollFailed` also poll one that waits on people, to see what others do to it.
 */
export function useOmOperation(
  operationId: string | null,
  {
    pollAwaiting = false,
    pollFailed = false,
  }: { pollAwaiting?: boolean; pollFailed?: boolean } = {}
) {
  return useQuery<OmGetOperationResponse>({
    queryKey: [...OPERATIONS_KEY, operationId],
    enabled: Boolean(operationId),
    queryFn: () =>
      request<OmGetOperationResponse>(
        `/operations/${encodeURIComponent(operationId ?? '')}`
      ),
    refetchInterval: (query) => {
      const op = query.state.data?.operation;
      if (op && isOperationProgressing(op)) {
        return OPERATION_POLL_MS;
      }
      return (pollAwaiting && op?.status === 'awaiting_confirmation') ||
        (pollFailed && op?.status === 'failed')
        ? OPERATION_AWAITING_MS
        : false;
    },
    refetchIntervalInBackground: true,
  });
}

/**
 * An uninstall operation's readiness report, from
 * `GET /v1/om/operations/{id}/uninstallReport`.
 *
 * Polls itself to a verdict: while any member is still `checking` the readiness scan is in
 * flight, so it refetches; once every member has a verdict (ready, a refusal, or drift) it
 * stops, since the report then only changes on a confirm or a reseal, which invalidate it.
 */
export function useUninstallReport(
  operationId: string | null,
  enabled = true,
  operationVersion?: number
) {
  return useQuery<OmUninstallReport>({
    // Keyed on the operation's version too: a transition can finish after the members have
    // already read as ready, and polling on members alone would never fetch its final report.
    queryKey: [
      ...OPERATIONS_KEY,
      operationId,
      'uninstall-report',
      operationVersion,
    ],
    enabled: enabled && Boolean(operationId),
    queryFn: async () => {
      const { report } = await request<{ report: OmUninstallReport }>(
        `/operations/${encodeURIComponent(operationId ?? '')}/uninstallReport`
      );
      return report;
    },
    refetchInterval: (query) =>
      (query.state.data?.members ?? []).some(
        (member) => member.readiness === 'checking'
      )
        ? OPERATION_POLL_MS
        : false,
    refetchIntervalInBackground: true,
    // The query key carries the operation version, so a version bump re-keys it; keep the last
    // report on screen while it refetches instead of blanking to the checking state.
    placeholderData: keepPreviousData,
  });
}

/**
 * Start uninstalling a managed cluster, from `POST /v1/om/clusters/{id}:uninstall`.
 *
 * Returns the checking operation's id; the dialog then polls {@link useOmOperation} and
 * {@link useUninstallReport}. Idempotent per cluster server-side - a second trigger for a
 * cluster that already has an open uninstall returns the same operation id.
 */
export function useTriggerUninstall() {
  const queryClient = useQueryClient();
  return useMutation<OmTriggerUninstallResponse, Error, string>({
    mutationFn: (clusterId) =>
      request<OmTriggerUninstallResponse>(
        `/clusters/${encodeURIComponent(clusterId)}:uninstall`,
        { method: 'POST' }
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: OPERATIONS_KEY });
    },
  });
}

/**
 * The projects a managed cluster can be placed in, from `GET /v1/om/projects`.
 *
 * The projects API may not be present on every build; this does not retry, so the import wizard falls
 * back to the default project and sends no project id rather than failing.
 */
export function useOmProjects() {
  return useQuery<OmProject[]>({
    queryKey: PROJECTS_KEY,
    queryFn: async () => {
      const { projects } = await request<{ projects?: OmProject[] }>(
        '/projects'
      );
      return projects ?? [];
    },
    retry: false,
    staleTime: OPERATION_IDLE_MS,
  });
}

/**
 * An import operation's review report, from `GET /v1/om/operations/{id}/importReport`.
 *
 * Redacted of the operation's params and credentials. Polls while the operation is still scanning and
 * stops once the report is ready; the caller passes `enabled` false once the operation runs or settles,
 * since the review no longer changes then.
 */
export function useImportReport(
  operationId: string | null,
  enabled = true,
  operationVersion?: number,
  poll = true
) {
  return useQuery<OmImportReport>({
    queryKey: [
      ...OPERATIONS_KEY,
      operationId,
      'import-report',
      operationVersion,
    ],
    enabled: enabled && Boolean(operationId),
    queryFn: async () => {
      const { report } = await request<{ report: OmImportReport }>(
        `/operations/${encodeURIComponent(operationId ?? '')}/importReport`
      );
      return report;
    },
    refetchInterval: (query) =>
      poll && !query.state.data?.ready ? OPERATION_POLL_MS : false,
    refetchIntervalInBackground: true,
    placeholderData: keepPreviousData,
  });
}

/**
 * Reveal a show-a-command import's admin-only createUser command, from
 * `POST /v1/om/operations/{id}:revealImportCommand`, served only at verify_pending.
 */
export function useRevealImportCommand(
  operationId: string | null,
  enabled = true,
  operationVersion?: number
) {
  return useQuery<string>({
    queryKey: [
      ...OPERATIONS_KEY,
      operationId,
      'import-command',
      operationVersion,
    ],
    enabled: enabled && Boolean(operationId),
    queryFn: async () => {
      const { command } = await request<{ command: string }>(
        `/operations/${encodeURIComponent(operationId ?? '')}:revealImportCommand`,
        { method: 'POST', body: '{}' }
      );
      return command;
    },
  });
}

/**
 * Start importing a replica set as a managed cluster, from `POST /v1/om/clusters:import`.
 *
 * Returns the checking operation's id; the wizard then polls {@link useOmOperation} and the import
 * report. Idempotent per seed service server-side - a second trigger for a seed that already has an
 * open import returns the same operation id. The credentials in the body are never read back.
 */
export function useTriggerImport() {
  const queryClient = useQueryClient();
  return useMutation<OmTriggerImportResponse, Error, OmTriggerImportRequest>({
    mutationFn: (body) =>
      request<OmTriggerImportResponse>('/clusters:import', {
        method: 'POST',
        body: JSON.stringify(body),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: OPERATIONS_KEY });
    },
  });
}

/**
 * Start releasing a managed cluster, from `POST /v1/om/clusters/{id}:release`.
 *
 * Returns the checking operation's id; the dialog then polls {@link useOmOperation} to a
 * confirmation and confirms it. Idempotent per cluster server-side - a second trigger for a
 * cluster that already has an open release returns the same operation id.
 */
export function useTriggerRelease() {
  const queryClient = useQueryClient();
  return useMutation<OmTriggerReleaseResponse, Error, OmTriggerReleaseRequest>({
    mutationFn: ({ cluster_id, keep_storage_key }) =>
      request<OmTriggerReleaseResponse>(
        `/clusters/${encodeURIComponent(cluster_id)}:release`,
        { method: 'POST', body: JSON.stringify({ keep_storage_key }) }
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: OPERATIONS_KEY });
    },
  });
}

/** What a person decides before a cluster's release starts; read anew each time, as a scan or a configure can change it. */
export function useReleasePlan(clusterId: string) {
  return useQuery<OmReleasePlan>({
    queryKey: [...OPERATIONS_KEY, 'release-plan', clusterId],
    queryFn: () =>
      request<OmReleasePlan>(`/releasePlans/${encodeURIComponent(clusterId)}`),
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
}

/** What a release does, or did, with the storage key on the hosts, for one version of the operation. */
export function useReleaseReport(
  operationId: string | null,
  enabled: boolean,
  operationVersion?: number,
  poll = false
) {
  return useQuery<OmReleaseReport>({
    queryKey: [
      ...OPERATIONS_KEY,
      operationId,
      'release-report',
      operationVersion,
    ],
    enabled: enabled && Boolean(operationId),
    refetchInterval: poll ? OPERATION_POLL_MS : false,
    queryFn: () =>
      request<OmReleaseReport>(
        `/releaseReports/${encodeURIComponent(operationId ?? '')}`
      ),
  });
}

/** Start verifying a managed cluster's agent elevation, from `POST /v1/om/clusters/{id}:fixElevation`; returns the checking operation's id and is idempotent per cluster. */
export function useTriggerElevationFix() {
  const queryClient = useQueryClient();
  return useMutation<
    OmTriggerElevationFixResponse,
    Error,
    OmTriggerElevationFixRequest
  >({
    mutationFn: ({ cluster_id }) =>
      request<OmTriggerElevationFixResponse>(
        `/clusters/${encodeURIComponent(cluster_id)}:fixElevation`,
        { method: 'POST', body: '{}' }
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: OPERATIONS_KEY });
    },
  });
}

/** Start installing the backup agent on a managed cluster, from `POST /v1/om/clusters/{id}:installPbm`; idempotent per cluster. */
export function useTriggerInstallPbm() {
  const queryClient = useQueryClient();
  return useMutation<OmInstallPbmResponse, Error, OmInstallPbmRequest>({
    mutationFn: ({ cluster_id, pbm_version }) =>
      request<OmInstallPbmResponse>(
        `/clusters/${encodeURIComponent(cluster_id)}:installPbm`,
        {
          method: 'POST',
          body: JSON.stringify(pbm_version ? { pbm_version } : {}),
        }
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: OPERATIONS_KEY });
    },
  });
}

/** Start removing the backup agent PMM installed, from `POST /v1/om/clusters/{id}:uninstallPbm`; idempotent per cluster. */
export function useTriggerUninstallPbm() {
  const queryClient = useQueryClient();
  return useMutation<OmUninstallPbmResponse, Error, string>({
    mutationFn: (clusterId) =>
      request<OmUninstallPbmResponse>(
        `/clusters/${encodeURIComponent(clusterId)}:uninstallPbm`,
        { method: 'POST', body: '{}' }
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: OPERATIONS_KEY });
    },
  });
}

/** Start applying a managed cluster's backup settings to its backup agent, from `POST /v1/om/clusters/{id}:configurePbm`; returns the open configure if there is one. */
export function useTriggerConfigurePbm() {
  const queryClient = useQueryClient();
  return useMutation<
    OmConfigurePbmResponse,
    Error,
    { clusterId: string; cleanUpStorageKeys?: boolean }
  >({
    mutationFn: ({ clusterId, cleanUpStorageKeys }) =>
      request<OmConfigurePbmResponse>(
        `/clusters/${encodeURIComponent(clusterId)}:configurePbm`,
        {
          method: 'POST',
          body: JSON.stringify(
            cleanUpStorageKeys ? { clean_up_storage_keys: true } : {}
          ),
        }
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: OPERATIONS_KEY });
    },
  });
}

/** The change a configure applies, from `GET /v1/om/backupConfigurePlans/{id}`, admin-only and computed on each read, keyed by the operation's version. */
export function useBackupConfigurePlan(
  operationId: string | null,
  enabled: boolean,
  operationVersion?: number
) {
  return useQuery<OmBackupConfigurePlan>({
    queryKey: [
      ...OPERATIONS_KEY,
      operationId,
      'configure-plan',
      operationVersion,
    ],
    enabled: enabled && Boolean(operationId),
    queryFn: () =>
      request<OmBackupConfigurePlan>(
        `/backupConfigurePlans/${encodeURIComponent(operationId ?? '')}`
      ),
    placeholderData: keepPreviousData,
  });
}

/** An operation action fenced by the version the caller read, with an optional confirm phrase. */
export interface OperationAction {
  operationId: string;
  version: number;
  confirmPhrase?: string;
  /** Whether the cluster's scheduled backups go on when a confirmed restore succeeds. */
  resumeBackupSchedules?: boolean;
  /** Whether an abandoned restore's write block is lifted; unset leaves it to the server. */
  allowWrites?: boolean;
}

/**
 * Invalidate every query a transition touches: the operation, its report, the list that
 * gates triggers, and the estate, which a teardown changes as members are removed.
 */
function useInvalidateAfterTransition() {
  const queryClient = useQueryClient();
  return () => {
    queryClient.invalidateQueries({ queryKey: OPERATIONS_KEY });
    queryClient.invalidateQueries({ queryKey: HOSTS_KEY });
    queryClient.invalidateQueries({ queryKey: SERVICES_KEY });
  };
}

/**
 * Refresh the inventory and topology views once an operation settles.
 *
 * A trigger's confirm invalidates the inventory before the cluster's managed status actually
 * flips, so the Nodes page would otherwise show the old action and the Fleet snapshot the old
 * state until each poll interval elapses. On the first terminal transition this re-reads the
 * hosts and services and rebuilds the topology snapshot, which the Nodes and Fleet pages back.
 */
export function useRefreshAfterOperation(operation: OmOperation | undefined) {
  const queryClient = useQueryClient();
  const { mutate: collectTopology } = useTriggerOmTopologyRun();
  const refreshedFor = useRef<string | null>(null);
  const operationId = operation?.id;
  const terminal = operation ? isOperationTerminal(operation) : false;
  useEffect(() => {
    if (!operationId || !terminal || refreshedFor.current === operationId) {
      return;
    }
    refreshedFor.current = operationId;
    queryClient.invalidateQueries({ queryKey: HOSTS_KEY });
    queryClient.invalidateQueries({ queryKey: SERVICES_KEY });
    collectTopology();
  }, [operationId, terminal, queryClient, collectTopology]);
}

/**
 * Confirm an operation awaiting confirmation, from `POST /v1/om/operations/{id}:confirm`.
 *
 * Fenced by `version`: a rescan or any change since the review has bumped it and the
 * confirm moves nothing (409). The sealed confirm phrase is validated server-side.
 */
export function useConfirmOperation() {
  const invalidate = useInvalidateAfterTransition();
  return useMutation<{ operation: OmOperation }, Error, OperationAction>({
    mutationFn: ({
      operationId,
      version,
      confirmPhrase,
      resumeBackupSchedules,
    }) =>
      request<{ operation: OmOperation }>(
        `/operations/${encodeURIComponent(operationId)}:confirm`,
        {
          method: 'POST',
          body: JSON.stringify({
            version,
            ...(confirmPhrase === undefined
              ? {}
              : { confirm_phrase: confirmPhrase }),
            ...(resumeBackupSchedules === undefined
              ? {}
              : { resume_backup_schedules: resumeBackupSchedules }),
          }),
        }
      ),
    onSuccess: invalidate,
  });
}

/**
 * Cancel an operation, from `POST /v1/om/operations/{id}:cancel`.
 *
 * Dismissing an open trigger before it runs cancels the `checking`/`awaiting_confirmation`
 * operation so it stops holding the cluster; a running one of a cancellable kind goes to
 * cancelling instead. Fenced by `version`.
 */
export function useCancelOperation() {
  const invalidate = useInvalidateAfterTransition();
  return useMutation<{ operation: OmOperation }, Error, OperationAction>({
    mutationFn: ({ operationId, version }) =>
      request<{ operation: OmOperation }>(
        `/operations/${encodeURIComponent(operationId)}:cancel`,
        { method: 'POST', body: JSON.stringify({ version }) }
      ),
    onSuccess: invalidate,
  });
}

/** Resume a failed, resumable operation, from `POST /v1/om/operations/{id}:resume`. */
export function useResumeOperation() {
  const invalidate = useInvalidateAfterTransition();
  return useMutation<{ operation: OmOperation }, Error, OperationAction>({
    mutationFn: ({ operationId, version }) =>
      request<{ operation: OmOperation }>(
        `/operations/${encodeURIComponent(operationId)}:resume`,
        { method: 'POST', body: JSON.stringify({ version }) }
      ),
    // Re-read on failure too, so a version conflict refreshes the operation rather than failing silently.
    onSettled: invalidate,
  });
}

/**
 * Abandon a failed operation, from `POST /v1/om/operations/{id}:abandon`.
 *
 * Resolves one that will not be resumed: releases its locks, records its residual hosts and
 * leaves it abandoned. The confirm phrase is validated server-side, the same as a confirm.
 */
export function useAbandonOperation() {
  const invalidate = useInvalidateAfterTransition();
  return useMutation<OmAbandonOperationResponse, Error, OperationAction>({
    mutationFn: ({ operationId, version, confirmPhrase, allowWrites }) =>
      request<OmAbandonOperationResponse>(
        `/operations/${encodeURIComponent(operationId)}:abandon`,
        {
          method: 'POST',
          body: JSON.stringify({
            version,
            ...(confirmPhrase === undefined
              ? {}
              : { confirm_phrase: confirmPhrase }),
            ...(allowWrites === undefined ? {} : { allow_writes: allowWrites }),
          }),
        }
      ),
    // Re-read on failure too, so a version conflict refreshes the operation rather than failing silently.
    onSettled: invalidate,
  });
}

/**
 * Adopt the live plan of a drift-blocked uninstall, from
 * `POST /v1/om/operations/{id}:confirmLivePlan`.
 *
 * Re-seals the plan to the hosts' live package sets, bumps the plan revision and returns the
 * operation to `checking` so readiness re-runs. Fenced by `version`.
 */
export function useConfirmUninstallLivePlan() {
  const invalidate = useInvalidateAfterTransition();
  return useMutation<{ operation: OmOperation }, Error, OperationAction>({
    mutationFn: ({ operationId, version }) =>
      request<{ operation: OmOperation }>(
        `/operations/${encodeURIComponent(operationId)}:confirmLivePlan`,
        { method: 'POST', body: JSON.stringify({ version }) }
      ),
    onSuccess: invalidate,
  });
}

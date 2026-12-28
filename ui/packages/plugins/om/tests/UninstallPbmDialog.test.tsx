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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { UninstallPbmDialog } from '../src/components/UninstallPbmDialog';
import { PBM_KEY } from '../src/pbmHooks';
import type {
  OmGetOperationResponse,
  OmOperationStep,
  OmPbmSummary,
} from '../src/types';

const {
  useTriggerUninstallPbm,
  useOmOperation,
  useConfirmOperation,
  useCancelOperation,
  useResumeOperation,
  useAbandonOperation,
} = vi.hoisted(() => ({
  useTriggerUninstallPbm: vi.fn(),
  useOmOperation: vi.fn(),
  useConfirmOperation: vi.fn(),
  useCancelOperation: vi.fn(),
  useResumeOperation: vi.fn(),
  useAbandonOperation: vi.fn(),
}));

const { useOmInventoryHosts } = vi.hoisted(() => ({
  useOmInventoryHosts: vi.fn(),
}));

const { useOmSettings } = vi.hoisted(() => ({ useOmSettings: vi.fn() }));

const { useClusterPbmSummaries, useRefreshPbmAfterOperation } = vi.hoisted(
  () => ({
    useClusterPbmSummaries: vi.fn(),
    useRefreshPbmAfterOperation: vi.fn(),
  })
);

vi.mock('../src/operationHooks', async () => ({
  ...(await vi.importActual<typeof import('../src/operationHooks')>(
    '../src/operationHooks'
  )),
  useTriggerUninstallPbm,
  useOmOperation,
  useConfirmOperation,
  useCancelOperation,
  useResumeOperation,
  useAbandonOperation,
}));

vi.mock('../src/pbmHooks', async () => ({
  ...(await vi.importActual<typeof import('../src/pbmHooks')>(
    '../src/pbmHooks'
  )),
  useClusterPbmSummaries,
  useRefreshPbmAfterOperation,
}));

vi.mock('../src/inventoryHooks', async () => ({
  ...(await vi.importActual<typeof import('../src/inventoryHooks')>(
    '../src/inventoryHooks'
  )),
  useOmInventoryHosts,
}));

vi.mock('../src/settingsHooks', async () => ({
  ...(await vi.importActual<typeof import('../src/settingsHooks')>(
    '../src/settingsHooks'
  )),
  useOmSettings,
}));

const triggerMutate = vi.fn();
const confirmMutate = vi.fn();
const cancelMutate = vi.fn();
const resumeMutate = vi.fn();
const abandonMutate = vi.fn();
const refetch = vi.fn();

const operation = (
  overrides: Partial<OmGetOperationResponse['operation']> = {},
  steps: OmOperationStep[] = []
): OmGetOperationResponse => ({
  operation: {
    id: 'op-1',
    kind: 'pbm.uninstall',
    kind_version: 1,
    cluster_id: 'cluster-1',
    status: 'awaiting_confirmation',
    version: 4,
    params_revision: 1,
    trigger: 'user',
    created_at: '2026-12-21T10:00:00Z',
    residual_hosts: [],
    ...overrides,
  },
  steps,
});

const step = (
  name: string,
  status: string,
  memberId?: string
): OmOperationStep => ({
  id: `${name}-${memberId ?? 'rs'}`,
  target_kind: memberId ? 'member' : 'replica_set',
  target_id: memberId ?? 'rs-1',
  phase: memberId ? 'member' : 'run',
  step: name,
  attempt: 1,
  status,
  epoch: 1,
});

const summary: OmPbmSummary = {
  cluster_id: 'cluster-1',
  state: 'not_configured',
  reason: '',
  storage_type: '',
  backup_count: 0,
  stale: false,
  installed_by_operations: true,
  members: ['node00', 'node01'].map((host) => ({
    member_id: `m-${host}`,
    host,
    installed: true,
    uri_on_command_line: false,
    seen: true,
  })),
};

/** Answers an action with a refusal, as the mutation does. */
const refuseWith = (mutate: ReturnType<typeof vi.fn>, text: string) =>
  mutate.mockImplementation((_action, options) =>
    options?.onError?.(new Error(text))
  );

const mutation = (mutate: ReturnType<typeof vi.fn>) => ({
  mutate,
  isPending: false,
  isError: false,
  error: null,
});

beforeEach(() => {
  triggerMutate.mockImplementation((_clusterId, opts) =>
    opts?.onSuccess?.({ operation_id: 'op-1' })
  );
  useTriggerUninstallPbm.mockReturnValue(mutation(triggerMutate));
  useOmOperation.mockReturnValue({ data: operation(), refetch });
  useConfirmOperation.mockReturnValue(mutation(confirmMutate));
  useCancelOperation.mockReturnValue(mutation(cancelMutate));
  useResumeOperation.mockReturnValue(mutation(resumeMutate));
  useAbandonOperation.mockReturnValue(mutation(abandonMutate));
  useOmInventoryHosts.mockReturnValue({ data: [] });
  useOmSettings.mockReturnValue({ data: [] });
  useClusterPbmSummaries.mockReturnValue({ data: [summary] });
  useRefreshPbmAfterOperation.mockReset();
});

afterEach(() => {
  vi.resetAllMocks();
});

const onClose = vi.fn();

const dialog = () => (
  <UninstallPbmDialog
    clusterId="cluster-1"
    clusterName="rs-prod"
    onClose={onClose}
  />
);
const open = () => render(dialog());

const read = (overrides: Partial<OmGetOperationResponse['operation']>) =>
  useOmOperation.mockReturnValue({ data: operation(overrides), refetch });

describe('UninstallPbmDialog', () => {
  it('triggers the uninstall once on open', () => {
    open();
    expect(triggerMutate).toHaveBeenCalledTimes(1);
    expect(triggerMutate).toHaveBeenCalledWith('cluster-1', expect.anything());
  });

  it('states what the uninstall removes and confirms with the version', () => {
    open();
    expect(screen.getByRole('dialog')).toHaveTextContent(
      /drops the om_pbm database user/i
    );
    expect(
      screen.getByText(/Backups already in storage are not deleted/i)
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Uninstall PBM' }));
    expect(confirmMutate).toHaveBeenCalledWith(
      {
        operationId: 'op-1',
        version: 4,
      },
      expect.anything()
    );
  });

  it('shows progress while it runs and offers no confirm', () => {
    useOmOperation.mockReturnValue({ data: operation({ status: 'running' }) });
    open();
    expect(screen.getByText(/Removing Percona Backup/i)).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Uninstall PBM' })
    ).not.toBeInTheDocument();
  });

  it('reports the agent removed on success', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'succeeded' }),
    });
    open();
    expect(screen.getByText(/is removed from rs-prod/i)).toBeInTheDocument();
  });

  it('shows the sudoers fix when the check blocks on elevation, and re-checks', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'failed', error_code: 'agent_sudo_limited' }),
    });
    open();
    expect(screen.getByText(/cannot become root/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /^Re-check$/i }));
    expect(resumeMutate).toHaveBeenCalledWith(
      { operationId: 'op-1', version: 4 },
      expect.anything()
    );
  });

  it('resumes a failed uninstall with the current version', () => {
    useOmOperation.mockReturnValue({ data: operation({ status: 'failed' }) });
    open();
    fireEvent.click(screen.getByRole('button', { name: /^Resume$/i }));
    expect(resumeMutate).toHaveBeenCalledWith(
      {
        operationId: 'op-1',
        version: 4,
      },
      expect.anything()
    );
  });

  it('names the member and the cause a failed step reported', () => {
    useOmOperation.mockReturnValue({
      data: operation({
        status: 'failed',
        error_code: 'failed',
        error_detail: 'the step ended without reporting an outcome',
        error_member_host: 'pmm-client-node01',
      }),
    });
    open();
    expect(screen.getByText(/did not finish/i)).toBeInTheDocument();
    expect(screen.getByTestId('om-pbm-failure-cause')).toHaveTextContent(
      'Failed on pmm-client-node01: the step ended without reporting an outcome'
    );
  });

  it("shows each member's steps and how many are done while it runs", () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'running' }, [
        step('pbm_uninstall', 'succeeded', 'm-node00'),
        step('pbm_uninstall', 'unknown', 'm-node01'),
      ]),
    });
    open();
    expect(
      screen.getByText('Removing Percona Backup for MongoDB…')
    ).toBeInTheDocument();
    expect(screen.getByText('1 of 6 steps done.')).toBeInTheDocument();
    expect(
      screen.getByLabelText('Stopping and removing pbm-agent: Succeeded')
    ).toBeInTheDocument();
    expect(
      screen.getByLabelText('Stopping and removing pbm-agent: Running')
    ).toBeInTheDocument();
    expect(
      screen.getAllByLabelText('Dropping the om_pbm user: Pending')
    ).toHaveLength(2);
    expect(
      screen.getAllByLabelText('Refreshing the backup state: Pending')
    ).toHaveLength(2);
  });

  it("says that it removes keys from PBM's records, the person's own included", () => {
    open();
    expect(
      screen.getByText(
        "PMM also removes storage keys and encryption keys from PBM's records in this cluster's database, including keys that you set yourself. If you encrypt backups with your own key, save it first: those backups cannot be read without it."
      )
    ).toBeInTheDocument();
  });

  it('says that it deletes a key typed for the cluster, and waits to know', () => {
    const deletes = /PMM also deletes/;
    const { rerender } = open();
    expect(useOmSettings).toHaveBeenCalledWith({ cluster_id: 'cluster-1' });
    const key = { key: 'backup.storage.credentials', is_set: true };
    useOmSettings.mockReturnValue({
      data: [{ ...key, source: 'OM_SETTING_SOURCE_PROJECT' }],
    });
    rerender(dialog());
    expect(screen.queryByText(deletes)).toBeNull();
    useOmSettings.mockReturnValue({
      data: [{ ...key, source: 'OM_SETTING_SOURCE_CLUSTER' }],
    });
    rerender(dialog());
    expect(
      screen.getByText(
        'PMM also deletes the storage key typed for this cluster. Type it again before you back up this cluster with PMM.'
      )
    ).toBeInTheDocument();
    useOmSettings.mockReturnValue({ isError: true });
    rerender(dialog());
    expect(
      screen.getByText(
        'If a storage key was typed for this cluster, PMM also deletes it.'
      )
    ).toBeInTheDocument();
    useOmSettings.mockReturnValue({ isLoading: true });
    rerender(dialog());
    expect(
      screen.getByRole('button', { name: 'Uninstall PBM' })
    ).toBeDisabled();
  });

  it('shows no grid while the uninstall awaits confirmation with no step', () => {
    open();
    expect(screen.queryByText(/steps done/)).not.toBeInTheDocument();
  });

  it('keeps the grid once the uninstall succeeded', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'succeeded' }, [
        step('pbm_records_check', 'succeeded'),
        step('pbm_uninstall', 'succeeded', 'm-node00'),
        step('pbm_uninstall', 'succeeded', 'm-node01'),
        step('pbm_records_clean', 'succeeded'),
        step('drop_pbm_user', 'succeeded'),
        step('refresh_backup_state', 'succeeded'),
      ]),
    });
    open();
    expect(screen.getByText('6 of 6 steps done.')).toBeInTheDocument();
  });

  it.each(['succeeded', 'failed', 'cancelled'] as const)(
    're-reads the backup summaries once the uninstall is %s',
    async (status) => {
      const actual =
        await vi.importActual<typeof import('../src/pbmHooks')>(
          '../src/pbmHooks'
        );
      useRefreshPbmAfterOperation.mockImplementation(
        actual.useRefreshPbmAfterOperation
      );
      const client = new QueryClient();
      const invalidate = vi.spyOn(client, 'invalidateQueries');
      const dialog = () => (
        <QueryClientProvider client={client}>
          <UninstallPbmDialog
            clusterId="cluster-1"
            clusterName="rs-prod"
            onClose={onClose}
          />
        </QueryClientProvider>
      );
      useOmOperation.mockReturnValue({
        data: operation({ status: 'running' }),
      });
      const { rerender } = render(dialog());
      expect(invalidate).not.toHaveBeenCalled();

      useOmOperation.mockReturnValue({
        data: operation({ status, version: 9 }),
      });
      rerender(dialog());
      expect(invalidate).toHaveBeenCalledTimes(1);
      expect(invalidate).toHaveBeenCalledWith({ queryKey: PBM_KEY });
    }
  );

  it('cancels an uninstall still awaiting confirmation when dismissed', () => {
    open();
    fireEvent.click(screen.getByRole('button', { name: /^Cancel$/i }));
    expect(cancelMutate).toHaveBeenCalledWith(
      { operationId: 'op-1', version: 4 },
      expect.anything()
    );
  });

  it('closes once the cancel is accepted', () => {
    cancelMutate.mockImplementationOnce((_request, options) =>
      options.onSuccess?.()
    );
    open();
    fireEvent.click(screen.getByRole('button', { name: /^Cancel$/i }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('stays open when the cancel is refused and reads the uninstall again, then closes', () => {
    refuseWith(cancelMutate, 'The operation has changed.');
    open();
    fireEvent.click(screen.getByRole('button', { name: /^Cancel$/i }));
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'Could not cancel the uninstall: The operation has changed.'
    );
    expect(refetch).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole('button', { name: /^Close$/i }));
    expect(cancelMutate).toHaveBeenCalledTimes(1);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('reads the uninstall again after a refused confirm, so a retry sends its new version', () => {
    refuseWith(confirmMutate, 'version mismatch');
    const { rerender } = open();
    const uninstall = () =>
      fireEvent.click(screen.getByRole('button', { name: 'Uninstall PBM' }));
    uninstall();
    expect(refetch).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'Could not confirm the uninstall: version mismatch'
    );

    read({ version: 5 });
    rerender(dialog());
    expect(screen.getByTestId('om-error')).toBeInTheDocument();
    uninstall();
    expect(confirmMutate).toHaveBeenLastCalledWith(
      { operationId: 'op-1', version: 5 },
      expect.anything()
    );
  });

  it('drops a refused cancel once the uninstall is confirmed', () => {
    refuseWith(cancelMutate, 'not now');
    const { rerender } = open();
    fireEvent.click(screen.getByRole('button', { name: /^Cancel$/i }));
    expect(screen.getByText('not now')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Uninstall PBM' }));
    read({ status: 'running', version: 5 });
    rerender(dialog());
    expect(screen.queryByText('not now')).toBeNull();
  });

  it('keeps the latest refusal while the uninstall runs, and drops it once that fails', () => {
    refuseWith(resumeMutate, 'no resume now');
    refuseWith(abandonMutate, 'the uninstall changed');
    read({ status: 'failed' });
    const { rerender } = open();
    fireEvent.click(screen.getByRole('button', { name: 'Resume' }));
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'Could not resume the uninstall: no resume now'
    );
    fireEvent.click(screen.getByRole('button', { name: 'Abandon' }));
    fireEvent.click(screen.getByRole('button', { name: 'Confirm abandon' }));
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'Could not abandon the uninstall: the uninstall changed'
    );

    read({ status: 'running', version: 5 });
    rerender(dialog());
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'the uninstall changed'
    );
    read({ status: 'failed', version: 6 });
    rerender(dialog());
    expect(screen.queryByTestId('om-error')).toBeNull();
  });

  it('does not cancel a running uninstall on dismiss', () => {
    useOmOperation.mockReturnValue({ data: operation({ status: 'running' }) });
    open();
    fireEvent.click(screen.getByRole('button', { name: /^Cancel$/i }));
    expect(cancelMutate).not.toHaveBeenCalled();
    expect(onClose).toHaveBeenCalled();
  });
});

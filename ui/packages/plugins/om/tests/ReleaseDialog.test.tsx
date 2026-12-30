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

import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ReleaseDialog } from '../src/components/ReleaseDialog';
import type {
  OmGetOperationResponse,
  OmReleaseReport,
  OmReleaseStorageKey,
} from '../src/types';

const {
  useTriggerRelease,
  useOmOperation,
  useConfirmOperation,
  useCancelOperation,
  useResumeOperation,
  useAbandonOperation,
  useRefreshAfterOperation,
  useReleasePlan,
  useReleaseReport,
} = vi.hoisted(() => ({
  useTriggerRelease: vi.fn(),
  useOmOperation: vi.fn(),
  useConfirmOperation: vi.fn(),
  useCancelOperation: vi.fn(),
  useResumeOperation: vi.fn(),
  useAbandonOperation: vi.fn(),
  useRefreshAfterOperation: vi.fn(),
  useReleasePlan: vi.fn(),
  useReleaseReport: vi.fn(),
}));

vi.mock('../src/operationHooks', async () => ({
  ...(await vi.importActual<typeof import('../src/operationHooks')>(
    '../src/operationHooks'
  )),
  useTriggerRelease,
  useOmOperation,
  useConfirmOperation,
  useCancelOperation,
  useResumeOperation,
  useAbandonOperation,
  useRefreshAfterOperation,
  useReleasePlan,
  useReleaseReport,
}));

const triggerMutate = vi.fn();
const confirmMutate = vi.fn();
const cancelMutate = vi.fn();
const resumeMutate = vi.fn();
const abandonMutate = vi.fn();

const operation = (
  overrides: Partial<OmGetOperationResponse['operation']> = {}
): OmGetOperationResponse => ({
  operation: {
    id: 'op-1',
    kind: 'release',
    kind_version: 1,
    cluster_id: 'cluster-1',
    status: 'awaiting_confirmation',
    version: 4,
    params_revision: 1,
    trigger: 'user',
    created_at: '2026-12-02T10:00:00Z',
    residual_hosts: [],
    ...overrides,
  },
  steps: [],
});

const hostKey: OmReleaseStorageKey = {
  hosts: ['a', 'b', 'c'],
  scope: 'OM_SETTING_SOURCE_CLUSTER',
  project_names: [],
  on_every_member: true,
};

const refetchPlan = vi.fn();
const refetchReport = vi.fn();

const givePlan = (
  data: { storage_key?: OmReleaseStorageKey; operation_id?: string } = {}
) =>
  useReleasePlan.mockReturnValue({
    data,
    isError: false,
    error: null,
    refetch: refetchPlan,
  });

const giveReport = (overrides: Partial<OmReleaseReport> = {}) =>
  useReleaseReport.mockReturnValue({
    data: {
      operation_id: 'op-1',
      cluster_id: 'cluster-1',
      keep_storage_key: false,
      uncleaned_hosts: [],
      removed_hosts: [],
      ...overrides,
    },
    error: null,
    refetch: refetchReport,
  });

const removeBox = () =>
  screen.getByRole('checkbox', {
    name: 'Remove the storage key PMM placed on the hosts',
  });

beforeEach(() => {
  givePlan();
  giveReport();
  triggerMutate.mockImplementation((_clusterId, opts) =>
    opts?.onSuccess?.({ operation_id: 'op-1' })
  );
  useTriggerRelease.mockReturnValue({
    mutate: triggerMutate,
    isError: false,
    error: null,
  });
  useOmOperation.mockReturnValue({ data: operation() });
  useConfirmOperation.mockReturnValue({
    mutate: confirmMutate,
    isPending: false,
    isError: false,
    error: null,
  });
  useCancelOperation.mockReturnValue({
    mutate: cancelMutate,
    isPending: false,
  });
  useResumeOperation.mockReturnValue({
    mutate: resumeMutate,
    isPending: false,
    isError: false,
    error: null,
  });
  useAbandonOperation.mockReturnValue({
    mutate: abandonMutate,
    isPending: false,
    isError: false,
    error: null,
  });
});

afterEach(() => {
  vi.clearAllMocks();
});

const onClose = vi.fn();

const open = () =>
  render(
    <ReleaseDialog
      clusterId="cluster-1"
      clusterName="rs-prod"
      onClose={onClose}
    />
  );

describe('ReleaseDialog', () => {
  it('triggers the release once on open', () => {
    open();
    expect(triggerMutate).toHaveBeenCalledTimes(1);
    expect(triggerMutate).toHaveBeenCalledWith(
      { cluster_id: 'cluster-1', keep_storage_key: false },
      expect.anything()
    );
  });

  it('states what the release removes and confirms with the version and no phrase', () => {
    open();
    expect(
      screen.getByText(/drops the\s+automation user/i)
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Stop managing/i }));
    expect(confirmMutate).toHaveBeenCalledWith({
      operationId: 'op-1',
      version: 4,
    });
  });

  it('shows progress while the release is running and offers no confirm', () => {
    useOmOperation.mockReturnValue({ data: operation({ status: 'running' }) });
    open();
    expect(screen.getByText(/Releasing/i)).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Stop managing/i })
    ).not.toBeInTheDocument();
  });

  it('reports the cluster is monitored again on success', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'succeeded' }),
    });
    open();
    expect(
      screen.getByText(/no longer managed[\s\S]*returns to monitored/i)
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: /^Close$/i })
    ).toBeInTheDocument();
  });

  it('explains a failed release left the automation user in place', () => {
    useOmOperation.mockReturnValue({ data: operation({ status: 'failed' }) });
    open();
    expect(
      screen.getByText(/did not finish[\s\S]*Resume to retry it/i)
    ).toBeInTheDocument();
  });

  it('resumes a failed release with the current version', () => {
    useOmOperation.mockReturnValue({ data: operation({ status: 'failed' }) });
    open();
    fireEvent.click(screen.getByRole('button', { name: /^Resume$/i }));
    expect(resumeMutate).toHaveBeenCalledWith({
      operationId: 'op-1',
      version: 4,
    });
  });

  it('abandons a failed release only after a confirmation click', () => {
    useOmOperation.mockReturnValue({ data: operation({ status: 'failed' }) });
    open();
    fireEvent.click(screen.getByRole('button', { name: /^Abandon$/i }));
    expect(abandonMutate).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: /Confirm abandon/i }));
    expect(abandonMutate).toHaveBeenCalledWith({
      operationId: 'op-1',
      version: 4,
    });
  });

  it('cancels an operation still awaiting confirmation when dismissed', () => {
    open();
    fireEvent.click(screen.getByRole('button', { name: /^Cancel$/i }));
    expect(cancelMutate).toHaveBeenCalledWith(
      { operationId: 'op-1', version: 4 },
      expect.anything()
    );
  });

  it('does not cancel a running release on dismiss', () => {
    useOmOperation.mockReturnValue({ data: operation({ status: 'running' }) });
    open();
    fireEvent.click(screen.getByRole('button', { name: /^Cancel$/i }));
    expect(cancelMutate).not.toHaveBeenCalled();
    expect(onClose).toHaveBeenCalled();
  });

  it('starts nothing while it does not know whether a host holds a storage key', () => {
    useReleasePlan.mockReturnValue({
      data: undefined,
      isError: true,
      error: new Error('scan unread'),
      refetch: refetchPlan,
    });
    open();
    expect(triggerMutate).not.toHaveBeenCalled();
    expect(screen.getByText(/scan unread/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(refetchPlan).toHaveBeenCalledTimes(1);
  });

  it('shows no choice and an open release when there is one', () => {
    givePlan({ storage_key: hostKey, operation_id: 'op-1' });
    open();
    expect(triggerMutate).not.toHaveBeenCalled();
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
    expect(useOmOperation).toHaveBeenLastCalledWith('op-1');
  });

  it('asks about the storage key first, removes it by default and starts on Continue', () => {
    givePlan({ storage_key: hostKey });
    open();
    expect(triggerMutate).not.toHaveBeenCalled();
    expect(removeBox()).toBeChecked();
    expect(
      screen.getByText(
        /removes the key and restarts pbm-agent on each member, one at a time\. The database is not restarted\. Backups run by hand stop working/
      )
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    expect(triggerMutate).toHaveBeenCalledTimes(1);
    expect(triggerMutate).toHaveBeenCalledWith(
      { cluster_id: 'cluster-1', keep_storage_key: false },
      expect.anything()
    );
  });

  it('keeps the storage key when the box is cleared', () => {
    givePlan({ storage_key: hostKey });
    open();
    fireEvent.click(removeBox());
    expect(
      screen.getByText(
        /The key stays on a, b, c\. Backups run by hand keep working\./
      )
    ).toBeInTheDocument();
    expect(screen.queryByText(/This key belongs/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    expect(triggerMutate).toHaveBeenCalledWith(
      { cluster_id: 'cluster-1', keep_storage_key: true },
      expect.anything()
    );
  });

  it.each([
    [
      'OM_SETTING_SOURCE_PROJECT' as const,
      /This key belongs to the projects "billing", "shop" and other clusters can use it\./,
    ],
    [
      'OM_SETTING_SOURCE_UNSPECIFIED' as const,
      /This key belongs to the projects "billing", "shop"\. PMM does not know whether other clusters use this key\./,
    ],
    [
      'OM_SETTING_SOURCE_GLOBAL' as const,
      /This key belongs to all clusters and other clusters can use it\./,
    ],
  ])('says who else uses a kept key of %s', (scope, text) => {
    givePlan({
      storage_key: { ...hostKey, scope, project_names: ['billing', 'shop'] },
    });
    open();
    fireEvent.click(removeBox());
    expect(screen.getByText(text)).toBeInTheDocument();
  });

  it('promises no backups when not every member has the key', () => {
    givePlan({ storage_key: { ...hostKey, on_every_member: false } });
    open();
    fireEvent.click(removeBox());
    expect(
      screen.getByText(/backups run by hand may fail/)
    ).toBeInTheDocument();
    expect(screen.queryByText(/keep working/)).not.toBeInTheDocument();
  });

  it('repeats the removal with its hosts before the confirmation', () => {
    giveReport({ storage_key: hostKey });
    open();
    expect(
      screen.getByText(/removes the storage key from a, b, c and restarts/)
    ).toBeInTheDocument();
    expect(screen.queryByText(/its data is not changed/)).toBeNull();
  });

  it('repeats that the key stays with its hosts before the confirmation', () => {
    giveReport({ storage_key: hostKey, keep_storage_key: true });
    open();
    expect(screen.getByText(/The key stays on a, b, c/)).toBeInTheDocument();
    expect(
      screen.getByText(/The database is not restarted and its data/)
    ).toBeInTheDocument();
  });

  it('takes no confirmation before it has said what happens to the key', () => {
    useReleaseReport.mockReturnValue({
      data: undefined,
      error: new Error('no report'),
      refetch: refetchReport,
    });
    open();
    expect(screen.getByText(/no report/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(refetchReport).toHaveBeenCalledTimes(1);
    expect(
      screen.getByRole('button', { name: /Stop managing/i })
    ).toBeDisabled();
  });

  it('withdraws the waiting release on Back and asks again', () => {
    givePlan({ storage_key: hostKey });
    giveReport({ storage_key: hostKey, keep_storage_key: true });
    useOmOperation.mockImplementation((id) => ({
      data: id ? operation() : undefined,
    }));
    open();
    fireEvent.click(removeBox());
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(cancelMutate).toHaveBeenCalledWith(
      { operationId: 'op-1', version: 4 },
      expect.anything()
    );
    act(() => cancelMutate.mock.calls[0][1].onSuccess());
    expect(removeBox()).not.toBeChecked();
    expect(refetchPlan).toHaveBeenCalledTimes(1);
    expect(triggerMutate).toHaveBeenCalledTimes(1);
  });

  it('starts the release after Back when no host holds a key any more', () => {
    givePlan({ storage_key: hostKey, operation_id: 'op-1' });
    giveReport({ storage_key: hostKey });
    useOmOperation.mockImplementation((id) => ({
      data: id ? operation() : undefined,
    }));
    const { rerender } = open();
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    givePlan();
    act(() => cancelMutate.mock.calls[0][1].onSuccess());
    rerender(
      <ReleaseDialog
        clusterId="cluster-1"
        clusterName="rs0"
        onClose={vi.fn()}
      />
    );
    expect(triggerMutate).toHaveBeenCalledTimes(1);
  });

  it('says where the key stayed and where it could not clean up', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'succeeded' }),
    });
    giveReport({
      storage_key: hostKey,
      keep_storage_key: true,
      uncleaned_hosts: ['c'],
    });
    open();
    expect(
      screen.getByText(
        'The storage key stays on a, b, c. PMM could not clean up on c.'
      )
    ).toBeInTheDocument();
  });

  it('says which hosts a release removed the key from', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'succeeded' }),
    });
    giveReport({ storage_key: hostKey, removed_hosts: ['a', 'b', 'c'] });
    open();
    expect(
      screen.getByText('The storage key was removed from a, b, c.')
    ).toBeInTheDocument();
  });

  it('says what the check waits for and names the hosts from the report', () => {
    const waiting_detail =
      'Cannot remove the storage key yet: a member has not answered.';
    useOmOperation.mockReturnValue({
      data: operation({ status: 'checking', waiting_detail }),
    });
    giveReport({ storage_key: hostKey, unread_hosts: ['b', 'c'] });
    open();
    const waiting = screen.getByTestId('om-release-waiting');
    expect(waiting).toHaveTextContent(waiting_detail);
    expect(waiting).toHaveTextContent('PMM waits for b, c.');
    expect(useReleaseReport).toHaveBeenLastCalledWith('op-1', true, 4, true);
  });

  it('shows only that it prepares while a check has nothing to say', () => {
    useOmOperation.mockReturnValue({ data: operation({ status: 'checking' }) });
    open();
    expect(screen.queryByTestId('om-release-waiting')).toBeNull();
    expect(useReleaseReport).toHaveBeenLastCalledWith('op-1', false, 4, false);
  });

  it('says why a release failed and who may still hold the key', () => {
    useOmOperation.mockReturnValue({
      data: operation({
        status: 'failed',
        started_at: '2026-12-02T10:05:00Z',
        error_detail: 'The storage key may still be on a host: no answer.',
      }),
    });
    giveReport({
      storage_key: hostKey,
      removed_hosts: ['a'],
      failed_hosts: ['b'],
    });
    open();
    expect(
      screen.getByText(
        /did not finish\. The storage key may still be on a host/
      )
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        'The storage key was removed from a. PMM could not remove the storage key from b. b, c may still hold the storage key.'
      )
    ).toBeInTheDocument();
  });

  it('says that nothing was changed and who did not answer when the check ran out of time', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'failed', error_code: 'operation_timed_out' }),
    });
    giveReport({ storage_key: hostKey, unread_hosts: ['b'] });
    open();
    expect(
      screen.getByText(
        'This release changed nothing on the hosts. The storage key is or may still be on a, b, c. PMM got no answer from b.'
      )
    ).toBeInTheDocument();
  });

  it('names the host for which the check did not pass', () => {
    useOmOperation.mockReturnValue({ data: operation({ status: 'failed' }) });
    giveReport({ storage_key: hostKey, failed_hosts: ['b'] });
    open();
    expect(
      screen.getByText(
        'This release changed nothing on the hosts. The storage key is or may still be on a, b, c. The check did not pass for b.'
      )
    ).toBeInTheDocument();
  });

  it('says that nothing was changed when the release was cancelled before it ran', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'cancelled' }),
    });
    giveReport({ storage_key: hostKey, unread_hosts: ['b'] });
    open();
    expect(useReleaseReport).toHaveBeenLastCalledWith('op-1', true, 4, false);
    expect(
      screen.getByText(
        'This release changed nothing on the hosts. The storage key is or may still be on a, b, c. PMM got no answer from b.'
      )
    ).toBeInTheDocument();
  });

  it('claims nothing about the hosts of a release that was cancelled while it ran', () => {
    useOmOperation.mockReturnValue({
      data: operation({
        status: 'cancelled',
        started_at: '2026-12-02T10:05:00Z',
      }),
    });
    giveReport({ storage_key: hostKey });
    open();
    expect(useReleaseReport).toHaveBeenLastCalledWith('op-1', false, 4, false);
    expect(screen.queryByText(/storage key/)).toBeNull();
  });
});

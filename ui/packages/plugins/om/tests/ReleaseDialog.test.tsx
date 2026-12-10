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

import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ReleaseDialog } from '../src/components/ReleaseDialog';
import type { OmGetOperationResponse } from '../src/types';

const {
  useTriggerRelease,
  useOmOperation,
  useConfirmOperation,
  useCancelOperation,
  useResumeOperation,
  useAbandonOperation,
  useRefreshAfterOperation,
} = vi.hoisted(() => ({
  useTriggerRelease: vi.fn(),
  useOmOperation: vi.fn(),
  useConfirmOperation: vi.fn(),
  useCancelOperation: vi.fn(),
  useResumeOperation: vi.fn(),
  useAbandonOperation: vi.fn(),
  useRefreshAfterOperation: vi.fn(),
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

beforeEach(() => {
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
    expect(triggerMutate).toHaveBeenCalledWith('cluster-1', expect.anything());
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
});

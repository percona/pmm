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
import type {
  OmGetOperationResponse,
  OmInventoryFreshness,
  OmInventoryHost,
  OmInventoryService,
} from '../src/types';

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

const { useOmInventoryHosts } = vi.hoisted(() => ({
  useOmInventoryHosts: vi.fn(),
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

vi.mock('../src/inventoryHooks', async () => ({
  ...(await vi.importActual<typeof import('../src/inventoryHooks')>(
    '../src/inventoryHooks'
  )),
  useOmInventoryHosts,
}));

const freshness = (): OmInventoryFreshness => ({
  first_seen_at: '2026-08-17T09:00:00Z',
  last_attempt_at: '2026-08-18T09:00:00Z',
  last_success_at: '2026-08-18T09:00:00Z',
  failing_since: null,
  consecutive_failures: 0,
  last_error: null,
});

const clusterService = (
  overrides: Partial<OmInventoryService> = {}
): OmInventoryService => ({
  service_id: 'svc-1',
  node_id: 'node-1',
  om_cluster_id: 'cluster-1',
  observed: {},
  freshness: freshness(),
  ...overrides,
});

const host = (overrides: Partial<OmInventoryHost> = {}): OmInventoryHost => ({
  node_id: 'node-1',
  name: 'node00',
  address: '10.0.0.1',
  executor_host: 'node00',
  os: 'Ubuntu 24.04.3 LTS',
  kernel: '6.17.0-35-generic',
  executor: {
    registered: true,
    reachable: true,
    driver_healthy: true,
    detail: null,
  },
  unregistered_mongods: [],
  observed: {},
  freshness: freshness(),
  services: [clusterService()],
  pmm_agent_connected: true,
  automation_eligible: true,
  automation_blocked_reasons: [],
  automation_blocked_by_design: false,
  is_pmm_server_node: false,
  supported_mongodb_versions: ['7.0', '8.0'],
  uninstalling: false,
  agent_elevation: 'AGENT_ELEVATION_NONE',
  agent_user: 'mongod',
  ...overrides,
});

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
  useOmInventoryHosts.mockReturnValue({ data: [] });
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

  it('shows the sudoers fix for a member whose agent cannot elevate, not the generic failure', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'failed', error_code: 'agent_cannot_elevate' }),
    });
    useOmInventoryHosts.mockReturnValue({ data: [host()] });
    open();
    expect(screen.getByText('node00')).toBeInTheDocument();
    expect(
      screen.getByDisplayValue(/mongod ALL=\(root\) NOPASSWD: ALL/)
    ).toBeInTheDocument();
    expect(screen.queryByText(/did not finish/i)).not.toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: /Re-check and retry/i })
    ).toBeEnabled();
  });

  it('points to the Nodes page when no blocked member can be named', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'failed', error_code: 'agent_cannot_elevate' }),
    });
    useOmInventoryHosts.mockReturnValue({ data: [] });
    open();
    expect(
      screen.getByText(/Open the member on the Nodes page/i)
    ).toBeInTheDocument();
    expect(screen.queryByText(/sudo access below/i)).not.toBeInTheDocument();
    expect(screen.queryByDisplayValue(/NOPASSWD: ALL/)).not.toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: /Re-check and retry/i })
    ).toBeEnabled();
  });

  it('leaves out an arbiter host and the PMM Server node when listing blocked members', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'failed', error_code: 'agent_cannot_elevate' }),
    });
    useOmInventoryHosts.mockReturnValue({
      data: [
        host({
          node_id: 'other',
          name: 'other-cluster',
          services: [clusterService({ om_cluster_id: 'cluster-2' })],
        }),
        host({
          node_id: 'pmm',
          name: 'pmm-server',
          is_pmm_server_node: true,
        }),
      ],
    });
    open();
    expect(
      screen.getByText(/Open the member on the Nodes page/i)
    ).toBeInTheDocument();
    expect(screen.queryByText('other-cluster')).not.toBeInTheDocument();
    expect(screen.queryByText('pmm-server')).not.toBeInTheDocument();
  });

  it('resumes the blocked release on re-check, fenced by its version', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'failed', error_code: 'agent_cannot_elevate' }),
    });
    useOmInventoryHosts.mockReturnValue({ data: [host()] });
    open();
    fireEvent.click(
      screen.getByRole('button', { name: /Re-check and retry/i })
    );
    expect(resumeMutate).toHaveBeenCalledWith(
      { operationId: 'op-1', version: 4 },
      expect.objectContaining({ onError: expect.any(Function) })
    );
  });

  it('holds a re-checking progress state so the dialog does not invite repeated clicks', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'failed', error_code: 'agent_cannot_elevate' }),
    });
    useOmInventoryHosts.mockReturnValue({ data: [host()] });
    open();
    fireEvent.click(
      screen.getByRole('button', { name: /Re-check and retry/i })
    );
    expect(screen.getByRole('button', { name: /Re-checking/i })).toBeDisabled();
    expect(
      screen.getByText(/Re-checking the members. agents/i)
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Re-check and retry/i })
    ).not.toBeInTheDocument();
  });

  it('offers Resume and Abandon on a generic failed release, not a re-check', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'failed', error_code: 'operation_timed_out' }),
    });
    open();
    expect(
      screen.queryByRole('button', { name: /Re-check and retry/i })
    ).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^Resume$/i })).toBeEnabled();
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

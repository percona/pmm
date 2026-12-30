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
import { InstallPbmDialog } from '../src/components/InstallPbmDialog';
import { PBM_KEY } from '../src/pbmHooks';
import type {
  OmGetOperationResponse,
  OmInventoryHost,
  OmOperationStatus,
  OmOperationStep,
  OmPbmSummary,
} from '../src/types';

const {
  useTriggerInstallPbm,
  useOmOperation,
  useResumeOperation,
  useAbandonOperation,
} = vi.hoisted(() => ({
  useTriggerInstallPbm: vi.fn(),
  useOmOperation: vi.fn(),
  useResumeOperation: vi.fn(),
  useAbandonOperation: vi.fn(),
}));

const { useClusterPbmSummaries, useRefreshPbmAfterOperation } = vi.hoisted(
  () => ({
    useClusterPbmSummaries: vi.fn(),
    useRefreshPbmAfterOperation: vi.fn(),
  })
);

const { useOmInventoryHosts } = vi.hoisted(() => ({
  useOmInventoryHosts: vi.fn(),
}));

vi.mock('../src/operationHooks', async () => ({
  ...(await vi.importActual<typeof import('../src/operationHooks')>(
    '../src/operationHooks'
  )),
  useTriggerInstallPbm,
  useOmOperation,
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

const triggerMutate = vi.fn();
const resumeMutate = vi.fn();
const abandonMutate = vi.fn();

const operation = (
  overrides: Partial<OmGetOperationResponse['operation']> = {},
  steps: OmOperationStep[] = []
): OmGetOperationResponse => ({
  operation: {
    id: 'op-1',
    kind: 'pbm.install',
    kind_version: 1,
    cluster_id: 'cluster-1',
    status: 'running',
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
  memberId?: string,
  attempt = 1
): OmOperationStep => ({
  id: `${name}-${memberId ?? 'rs'}-${attempt}`,
  target_kind: memberId ? 'member' : 'replica_set',
  target_id: memberId ?? 'rs-1',
  phase: memberId ? 'member' : 'run',
  step: name,
  attempt,
  status,
  epoch: 1,
});

const summary = (overrides: Partial<OmPbmSummary> = {}): OmPbmSummary => ({
  cluster_id: 'cluster-1',
  state: 'not_configured',
  reason: '',
  storage_type: '',
  backup_count: 0,
  stale: false,
  installed_by_operations: true,
  members: [],
  ...overrides,
});

const member = (
  host: string,
  form: 'encrypted' | 'load_credential' | 'group_file'
) => ({
  member_id: `m-${host}`,
  host,
  installed: true,
  uri_on_command_line: false,
  seen: true,
  connection_form: form,
});

beforeEach(() => {
  triggerMutate.mockImplementation((_body, opts) =>
    opts?.onSuccess?.({ operation_id: 'op-1' })
  );
  useTriggerInstallPbm.mockReturnValue({
    mutate: triggerMutate,
    isPending: false,
    isError: false,
    error: null,
  });
  useOmOperation.mockImplementation((id: string | null) => ({
    data: id ? operation() : undefined,
  }));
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
  useClusterPbmSummaries.mockReturnValue({ data: [] });
  useRefreshPbmAfterOperation.mockReset();
  useOmInventoryHosts.mockReturnValue({ data: [] });
});

afterEach(() => {
  vi.resetAllMocks();
});

const onClose = vi.fn();

/** Answers an action with a refusal, as the mutation does. */
const refuseWith = (mutate: ReturnType<typeof vi.fn>, text: string) =>
  mutate.mockImplementation((_action, options) =>
    options?.onError?.(new Error(text))
  );

const dialog = (reopen = false) => (
  <InstallPbmDialog
    clusterId="cluster-1"
    clusterName="rs-prod"
    reopen={reopen}
    onClose={onClose}
  />
);
const open = (reopen = false) => render(dialog(reopen));

/** Open the dialog and start the install, with the operation reading as given. */
const startWith = (
  overrides: Partial<OmGetOperationResponse['operation']>,
  steps: OmOperationStep[] = []
) => {
  useOmOperation.mockImplementation((id: string | null) => ({
    data: id ? operation(overrides, steps) : undefined,
  }));
  open();
  fireEvent.click(screen.getByRole('button', { name: 'Install PBM' }));
};

/** The cluster's summary names these members, so the step grid has their columns. */
const withMembers = (...hosts: string[]) =>
  useClusterPbmSummaries.mockReturnValue({
    data: [
      summary({ members: hosts.map((host) => member(host, 'encrypted')) }),
    ],
  });

describe('InstallPbmDialog', () => {
  it('asks before it starts, saying what the install does', () => {
    open();
    expect(triggerMutate).not.toHaveBeenCalled();
    expect(screen.getByRole('dialog')).toHaveTextContent(
      /creates the om_pbm database user/i
    );
    expect(screen.getByText(/runs as root/i)).toBeInTheDocument();
  });

  it('starts the install for the cluster on Install PBM', () => {
    open();
    fireEvent.click(screen.getByRole('button', { name: 'Install PBM' }));
    expect(triggerMutate).toHaveBeenCalledTimes(1);
    expect(triggerMutate).toHaveBeenCalledWith(
      { cluster_id: 'cluster-1' },
      expect.anything()
    );
    expect(
      screen.queryByRole('button', { name: 'Install PBM' })
    ).not.toBeInTheDocument();
  });

  it('shows an open install at once when reopened', () => {
    open(true);
    expect(triggerMutate).toHaveBeenCalledTimes(1);
    expect(screen.getByText(/Installing Percona Backup/i)).toBeInTheDocument();
  });

  it('shows the check while the members are checked', () => {
    startWith({ status: 'checking' });
    expect(screen.getByText(/Checking the members/i)).toBeInTheDocument();
  });

  it('reports success and warns where the password cannot be encrypted at rest', () => {
    useClusterPbmSummaries.mockReturnValue({
      data: [
        summary({
          members: [
            member('node00', 'encrypted'),
            member('node01', 'load_credential'),
            member('node02', 'group_file'),
          ],
        }),
      ],
    });
    startWith({ status: 'succeeded' });
    expect(
      screen.getByText(/every\s+agent reports healthy/i)
    ).toBeInTheDocument();
    const warning = screen.getByTestId('om-pbm-at-rest-warning');
    expect(warning).toHaveTextContent(
      'node01: the PBM password cannot be encrypted at rest on this host; it is kept in a file only root can read.'
    );
    expect(warning).toHaveTextContent(
      'node02: the PBM password cannot be encrypted at rest on this host; it is kept in a file root and the mongod group can read.'
    );
    expect(warning).not.toHaveTextContent('node00');
  });

  it('shows no at-rest warning when every member encrypts the password', () => {
    useClusterPbmSummaries.mockReturnValue({
      data: [summary({ members: [member('node00', 'encrypted')] })],
    });
    startWith({ status: 'succeeded' });
    expect(screen.queryByTestId('om-pbm-at-rest-warning')).toBeNull();
  });

  it('shows the sudoers fix for a member whose agent cannot elevate, and re-checks', () => {
    useOmInventoryHosts.mockReturnValue({
      data: [
        {
          node_id: 'node-1',
          name: 'node00',
          is_pmm_server_node: false,
          agent_elevation: 'AGENT_ELEVATION_NONE',
          agent_user: 'pmm-agent',
          services: [{ om_cluster_id: 'cluster-1', role: 'PRIMARY' }],
        } as unknown as OmInventoryHost,
      ],
    });
    startWith({ status: 'failed', error_code: 'agent_cannot_elevate' });
    expect(
      screen.getByText(/agents below cannot become root/i)
    ).toBeInTheDocument();
    expect(screen.getByText('node00')).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /^Resume$/i })
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /^Re-check$/i }));
    expect(resumeMutate).toHaveBeenCalledWith(
      { operationId: 'op-1', version: 4 },
      expect.anything()
    );
  });

  it('explains a backup agent PMM did not install blocks the install', () => {
    startWith({ status: 'failed', error_code: 'pbm_agent_present' });
    expect(
      screen.getByText(/already runs a Percona Backup for MongoDB agent/i)
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: /^Re-check$/i })
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /^Resume$/i })
    ).not.toBeInTheDocument();
  });

  it('offers Resume and Abandon on any other failure', () => {
    startWith({ status: 'failed', error_code: 'step_failed' });
    expect(screen.getByText(/did not finish/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /^Resume$/i }));
    expect(resumeMutate).toHaveBeenCalledWith(
      {
        operationId: 'op-1',
        version: 4,
      },
      expect.anything()
    );
  });

  it.each([
    ['its check', 'pbm_version_too_old'],
    ['a member step', 'failed'],
  ])('offers only Abandon when %s refused an old release', (_, code) => {
    startWith({
      status: 'failed',
      error_code: code,
      failure_reason: 'pbm_version_too_old',
      error_detail: 'this install is for PBM 2.17.0',
    });
    expect(screen.getByText(/cannot be resumed/)).toBeInTheDocument();
    expect(screen.getByTestId('om-pbm-failure-cause')).toHaveTextContent(
      'Cause: this install is for PBM 2.17.0'
    );
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
    expect(screen.getByRole('button', { name: 'Abandon' })).toBeEnabled();
  });

  it.each(['pending_apply', 'applied', 'none'] as const)(
    'names configuring PBM as the next step only while settings wait for it: %s',
    (state) => {
      useClusterPbmSummaries.mockReturnValue({
        data: [summary({ configure: { state, operation_id: '' } })],
      });
      startWith({ status: 'succeeded' });
      expect(screen.queryAllByText(/Next, configure PBM/)).toHaveLength(
        state === 'pending_apply' ? 1 : 0
      );
    }
  );

  it('names the member and the cause a failed step reported', () => {
    startWith({
      status: 'failed',
      error_code: 'blocked',
      error_detail: 'pmm-agent is not connected',
      error_member_host: 'pmm-client-node00',
    });
    expect(screen.getByTestId('om-pbm-failure-cause')).toHaveTextContent(
      'Failed on pmm-client-node00: pmm-agent is not connected'
    );
  });

  it('gives the cause of a failed replica set step without a member', () => {
    startWith({
      status: 'failed',
      error_code: 'failed',
      error_detail:
        'the backup agent on node-b:27017 has not reported in the last 60 s',
    });
    expect(screen.getByTestId('om-pbm-failure-cause')).toHaveTextContent(
      'Cause: the backup agent on node-b:27017 has not reported in the last 60 s'
    );
  });

  it('shows no cause for a failure that recorded none', () => {
    startWith({ status: 'failed', error_code: 'operation_timed_out' });
    expect(screen.getByText(/did not finish/i)).toBeInTheDocument();
    expect(
      screen.queryByTestId('om-pbm-failure-cause')
    ).not.toBeInTheDocument();
  });

  it('abandons a failed install only after a confirmation click', () => {
    startWith({ status: 'failed' });
    fireEvent.click(screen.getByRole('button', { name: /^Abandon$/i }));
    expect(abandonMutate).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: /Confirm abandon/i }));
    expect(abandonMutate).toHaveBeenCalledWith(
      {
        operationId: 'op-1',
        version: 4,
      },
      expect.anything()
    );
  });

  it('shows why the install could not start', () => {
    useTriggerInstallPbm.mockReturnValue({
      mutate: vi.fn(),
      isPending: false,
      isError: true,
      error: new Error('cluster c1 is busy with operation op-9'),
    });
    open();
    expect(screen.getByText(/busy with operation op-9/i)).toBeInTheDocument();
  });

  it("shows each member's steps and how many are done while it runs", () => {
    withMembers('node00', 'node01');
    startWith({ status: 'running' }, [
      step('create_pbm_user', 'succeeded'),
      step('pbm_install', 'succeeded', 'm-node00'),
      step('pbm_install', 'unknown', 'm-node01'),
    ]);
    expect(
      screen.getByText('Installing Percona Backup for MongoDB…')
    ).toBeInTheDocument();
    expect(screen.getByText('2 of 5 steps done.')).toBeInTheDocument();
    expect(
      screen.getByRole('columnheader', { name: 'node00' })
    ).toBeInTheDocument();
    expect(
      screen.getByRole('columnheader', { name: 'node01' })
    ).toBeInTheDocument();
    expect(
      screen.getAllByLabelText('Creating the om_pbm user: Succeeded')
    ).toHaveLength(2);
    expect(
      screen.getByLabelText('Installing and starting pbm-agent: Succeeded')
    ).toBeInTheDocument();
    expect(
      screen.getByLabelText('Installing and starting pbm-agent: Running')
    ).toBeInTheDocument();
    expect(
      screen.getAllByLabelText('Refreshing the backup state: Pending')
    ).toHaveLength(2);
  });

  it('drops a member the install did not step on once it is past the members', () => {
    withMembers('node00', 'node01', 'node02');
    startWith({ status: 'running' }, [
      step('create_pbm_user', 'succeeded'),
      step('pbm_install', 'succeeded', 'm-node00'),
      step('pbm_install', 'succeeded', 'm-node01'),
      step('pbm_verify', 'unknown'),
    ]);
    expect(screen.getByText('3 of 5 steps done.')).toBeInTheDocument();
    expect(
      screen.queryByRole('columnheader', { name: 'node02' })
    ).not.toBeInTheDocument();
  });

  it('keeps the grid on a failed refresh, with its cause and Resume', () => {
    withMembers('node00');
    startWith(
      {
        status: 'failed',
        error_code: 'failed',
        error_detail:
          'PBM was installed and verified, but the backup state could not be refreshed',
      },
      [
        step('create_pbm_user', 'succeeded'),
        step('pbm_install', 'succeeded', 'm-node00'),
        step('pbm_verify', 'succeeded'),
        step('refresh_backup_state', 'failed'),
      ]
    );
    expect(screen.getByTestId('om-pbm-failure-cause')).toHaveTextContent(
      'Cause: PBM was installed and verified, but the backup state could not be refreshed'
    );
    expect(screen.getByText('3 of 4 steps done.')).toBeInTheDocument();
    expect(
      screen.getByLabelText('Refreshing the backup state: Failed')
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: /^Resume$/i })
    ).toBeInTheDocument();
  });

  it('shows the latest attempt of a step a resume ran again', () => {
    withMembers('node00');
    startWith({ status: 'succeeded' }, [
      step('create_pbm_user', 'succeeded'),
      step('pbm_install', 'succeeded', 'm-node00'),
      step('pbm_verify', 'succeeded'),
      step('refresh_backup_state', 'failed'),
      step('refresh_backup_state', 'succeeded', undefined, 2),
    ]);
    expect(screen.getByText('4 of 4 steps done.')).toBeInTheDocument();
    expect(
      screen.getByLabelText(
        'Refreshing the backup state: Succeeded (attempt 2)'
      )
    ).toBeInTheDocument();
  });

  it('shows no grid when the check blocked before any step ran', () => {
    withMembers('node00');
    startWith({ status: 'failed', error_code: 'agent_cannot_elevate' });
    expect(screen.queryByText(/steps done/)).not.toBeInTheDocument();
  });

  it.each([
    ['succeeded', undefined],
    ['failed', 'failed'],
    ['failed', 'agent_cannot_elevate'],
    ['cancelled', undefined],
  ] as const)(
    're-reads the backup summaries once the install is %s (%s)',
    async (status, errorCode) => {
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
          <InstallPbmDialog
            clusterId="cluster-1"
            clusterName="rs-prod"
            onClose={onClose}
          />
        </QueryClientProvider>
      );
      const { rerender } = render(dialog());
      fireEvent.click(screen.getByRole('button', { name: 'Install PBM' }));
      expect(invalidate).not.toHaveBeenCalled();

      useOmOperation.mockImplementation((id: string | null) => ({
        data: id
          ? operation({ status, error_code: errorCode, version: 9 })
          : undefined,
      }));
      rerender(dialog());
      expect(invalidate).toHaveBeenCalledTimes(1);
      expect(invalidate).toHaveBeenCalledWith({ queryKey: PBM_KEY });
    }
  );

  it('closes without cancelling a running install', () => {
    startWith({ status: 'running' });
    fireEvent.click(screen.getByRole('button', { name: /^Close$/i }));
    expect(onClose).toHaveBeenCalled();
  });

  it('keeps the latest refusal while the install runs, and drops it once that fails', () => {
    refuseWith(resumeMutate, 'no resume now');
    refuseWith(abandonMutate, 'the install changed');
    const read = (status: OmOperationStatus, version: number) =>
      useOmOperation.mockImplementation((id: string | null) => ({
        data: id ? operation({ status, version }) : undefined,
      }));
    read('failed', 4);
    const { rerender } = open();
    const again = () => rerender(dialog());
    fireEvent.click(screen.getByRole('button', { name: 'Install PBM' }));
    fireEvent.click(screen.getByRole('button', { name: 'Resume' }));
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'Could not resume the install: no resume now'
    );
    fireEvent.click(screen.getByRole('button', { name: 'Abandon' }));
    fireEvent.click(screen.getByRole('button', { name: 'Confirm abandon' }));
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'Could not abandon the install: the install changed'
    );

    read('running', 5);
    again();
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'the install changed'
    );
    read('failed', 6);
    again();
    expect(screen.queryByTestId('om-error')).toBeNull();
  });
});

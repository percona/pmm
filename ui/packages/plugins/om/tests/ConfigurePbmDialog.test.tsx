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
import { StrictMode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ConfigurePbmDialog } from '../src/components/ConfigurePbmDialog';
import type {
  OmBackupConfigureChange,
  OmBackupConfigurePlan,
  OmGetOperationResponse,
  OmOperationStatus,
  OmOperationStep,
  OmPbmSummary,
} from '../src/types';
import { asAdminWhoCannotMutate, asReadOnlyReader } from './auth';

const {
  useTriggerConfigurePbm,
  useOmOperation,
  useBackupConfigurePlan,
  useConfirmOperation,
  useCancelOperation,
  useResumeOperation,
  useAbandonOperation,
} = vi.hoisted(() => ({
  useTriggerConfigurePbm: vi.fn(),
  useOmOperation: vi.fn(),
  useBackupConfigurePlan: vi.fn(),
  useConfirmOperation: vi.fn(),
  useCancelOperation: vi.fn(),
  useResumeOperation: vi.fn(),
  useAbandonOperation: vi.fn(),
}));

const { useOmInventoryHosts } = vi.hoisted(() => ({
  useOmInventoryHosts: vi.fn(),
}));

const { useClusterPbmSummaries } = vi.hoisted(() => ({
  useClusterPbmSummaries: vi.fn(),
}));

vi.mock('../src/operationHooks', async () => ({
  ...(await vi.importActual<typeof import('../src/operationHooks')>(
    '../src/operationHooks'
  )),
  useTriggerConfigurePbm,
  useOmOperation,
  useBackupConfigurePlan,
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
}));

vi.mock('../src/inventoryHooks', async () => ({
  ...(await vi.importActual<typeof import('../src/inventoryHooks')>(
    '../src/inventoryHooks'
  )),
  useOmInventoryHosts,
}));

const STALE_TEXT =
  'The backup settings changed since this was proposed. Cancel it, then configure PBM again.';
const ACCESS_KEY = 'AKIAZZPLANACCESS01';
const SECRET_KEY = 'zzPlanSecretValue/0123456789';

const triggerMutate = vi.fn();
const confirmMutate = vi.fn();
const cancelMutate = vi.fn();
const resumeMutate = vi.fn();
const abandonMutate = vi.fn();
const planRefetch = vi.fn();
const operationRefetch = vi.fn();

const operation = (
  overrides: Partial<OmGetOperationResponse['operation']> = {},
  steps: OmOperationStep[] = []
): OmGetOperationResponse => ({
  operation: {
    id: 'op-cfg',
    kind: 'pbm.configure',
    kind_version: 1,
    cluster_id: 'cluster-1',
    status: 'awaiting_confirmation',
    version: 3,
    params_revision: 1,
    trigger: 'user',
    created_at: '2026-12-23T10:00:00Z',
    residual_hosts: [],
    ...overrides,
  },
  steps,
});

const step = (name: string, status: string): OmOperationStep => ({
  id: `${name}-rs`,
  target_kind: 'replica_set',
  target_id: 'rs-1',
  phase: 'run',
  step: name,
  attempt: 1,
  status,
  epoch: 1,
});

const PLAN: OmBackupConfigurePlan = {
  operation_id: 'op-cfg',
  cluster_id: 'cluster-1',
  configured_before: true,
  current_unknown: false,
  changes: [
    {
      path: 'storage.s3.bucket',
      old_value: '"old-bucket"',
      new_value: '"new-bucket"',
      secret_state: '',
    },
    {
      path: 'storage.s3.endpointUrl',
      old_value: '',
      new_value: '"https://minio.lab:9000"',
      secret_state: '',
    },
    {
      path: 'storage.s3.credentials.access-key-id',
      old_value: '',
      new_value: '',
      secret_state: 'changed',
    },
    {
      path: 'storage.s3.credentials.secret-access-key',
      old_value: '',
      new_value: '',
      secret_state: 'changed',
    },
  ],
  impact: [
    'PBM stores the new configuration and then checks the storage from every backup agent.',
    'Backups in the previous storage stay there; PMM lists them again only when that storage is configured again.',
  ],
  pbm_version: '2.17.0',
  stale: false,
};

const planQuery = (data: OmBackupConfigurePlan | null = PLAN) => ({
  data: data ?? undefined,
  isPending: !data,
  isError: false,
  isSuccess: Boolean(data),
  isPlaceholderData: false,
  error: null,
  refetch: planRefetch,
});

const summary: OmPbmSummary = {
  cluster_id: 'cluster-1',
  state: 'read',
  reason: '',
  storage_type: 's3',
  backup_count: 0,
  stale: false,
  installed_by_operations: true,
  backup_owner: 'operations',
  members: ['node00', 'node01', 'node02'].map((host) => ({
    member_id: `m-${host}`,
    host,
    installed: true,
    uri_on_command_line: false,
    seen: true,
  })),
};

/** Summaries read after anything the dialog shows. */
const READ = { dataUpdatedAt: Infinity, errorUpdatedAt: 0, isError: false };

/** The summary as it is once the operation has failed; the dialog reads it only then. */
const failedSummary = {
  ...summary,
  configure: {
    state: 'failed',
    operation_id: 'op-cfg',
    reason: 'failed',
    detail: '',
  },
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
    opts?.onSuccess?.({ operation_id: 'op-cfg' })
  );
  useTriggerConfigurePbm.mockReturnValue(mutation(triggerMutate));
  operationRefetch.mockResolvedValue(undefined);
  planRefetch.mockResolvedValue(undefined);
  useOmOperation.mockReturnValue({
    data: operation(),
    refetch: operationRefetch,
  });
  useBackupConfigurePlan.mockReturnValue(planQuery());
  useConfirmOperation.mockReturnValue(mutation(confirmMutate));
  useCancelOperation.mockReturnValue(mutation(cancelMutate));
  useResumeOperation.mockReturnValue(mutation(resumeMutate));
  useAbandonOperation.mockReturnValue(mutation(abandonMutate));
  useOmInventoryHosts.mockReturnValue({ data: [] });
  useClusterPbmSummaries.mockReturnValue({ ...READ, data: [failedSummary] });
});

afterEach(() => {
  vi.resetAllMocks();
});

const onClose = vi.fn();
const onCancelled = vi.fn();

const dialog = (operationId: string | null = null) => (
  <QueryClientProvider client={new QueryClient()}>
    <ConfigurePbmDialog
      clusterId="cluster-1"
      clusterName="rs-prod"
      operationId={operationId}
      onClose={onClose}
      onCancelled={onCancelled}
    />
  </QueryClientProvider>
);

const open = (operationId: string | null = null) => render(dialog(operationId));

const approveButton = () =>
  screen.queryByRole('button', { name: 'Approve and apply' });
const approve = () =>
  fireEvent.click(screen.getByRole('button', { name: 'Approve and apply' }));

describe('ConfigurePbmDialog', () => {
  it('starts a configure once when it is given none', () => {
    render(<StrictMode>{dialog()}</StrictMode>);
    expect(triggerMutate).toHaveBeenCalledTimes(1);
    expect(triggerMutate).toHaveBeenCalledWith(
      { clusterId: 'cluster-1', cleanUpStorageKeys: false },
      expect.anything()
    );
    expect(useOmOperation).toHaveBeenLastCalledWith('op-cfg', {
      pollAwaiting: true,
    });
  });

  it('shows the configure it is given without starting another', () => {
    open('op-open');
    expect(triggerMutate).not.toHaveBeenCalled();
    expect(useOmOperation).toHaveBeenLastCalledWith('op-open', {
      pollAwaiting: true,
    });
  });

  it("shows the server's refusal when the configure cannot start", () => {
    triggerMutate.mockReset();
    useTriggerConfigurePbm.mockReturnValue({
      ...mutation(triggerMutate),
      isError: true,
      error: new Error(
        'the backup storage of cluster cluster-1 is not complete: no storage is set'
      ),
    });
    useOmOperation.mockReturnValue({ data: undefined });
    open();
    expect(
      screen.getByText(/is not complete: no storage is set/)
    ).toBeInTheDocument();
    expect(approveButton()).toBeNull();
  });

  it('shows the plan of a configure awaiting approval and approves it with the version', () => {
    open('op-cfg');
    expect(useBackupConfigurePlan).toHaveBeenLastCalledWith('op-cfg', true, 3);
    const diff = screen.getByTestId('om-pbm-configure-diff');
    const rows = within(diff)
      .getAllByRole('row')
      .map((row) => row.textContent);
    expect(rows).toEqual([
      'SettingNowAfter',
      'Bucketold-bucketnew-bucket',
      'EndpointNot sethttps://minio.lab:9000',
      'Storage keysSetChanged',
    ]);
    expect(
      screen.getByText(/checks the storage from every backup agent/)
    ).toBeInTheDocument();
    expect(
      screen.getByText(/Backups in the previous storage stay there/)
    ).toBeInTheDocument();
    expect(screen.getByText('Built for PBM 2.17.0.')).toBeInTheDocument();

    approve();
    expect(confirmMutate).toHaveBeenCalledWith(
      { operationId: 'op-cfg', version: 3 },
      expect.anything()
    );
  });

  it.each([true, false])(
    'shows what PBM has now as not known, configured before: %s',
    (configuredBefore) => {
      useBackupConfigurePlan.mockReturnValue(
        planQuery({
          ...PLAN,
          configured_before: configuredBefore,
          current_unknown: true,
          changes: [
            {
              path: 'storage.s3.bucket',
              old_value: '',
              new_value: '"new-bucket"',
              secret_state: '',
            },
            {
              path: 'storage.s3.endpointUrl',
              old_value: '',
              new_value: '',
              secret_state: '',
            },
          ],
        })
      );
      open('op-cfg');
      const rows = within(screen.getByTestId('om-pbm-configure-diff'))
        .getAllByRole('row')
        .map((row) => row.textContent);
      expect(rows).toEqual([
        'SettingNowAfter',
        'BucketNot knownnew-bucket',
        'EndpointNot knownRemoved',
      ]);
      expect(
        screen.getByText(/PMM does not know which settings PBM has now/)
      ).toBeInTheDocument();
      expect(
        screen.queryByText('PMM has not configured PBM on this cluster before.')
      ).toBeNull();
    }
  );

  it('never shows a storage key value, even one a plan carries', () => {
    useBackupConfigurePlan.mockReturnValue(
      planQuery({
        ...PLAN,
        changes: [
          {
            path: 'storage.s3.credentials.access-key-id',
            old_value: `"${ACCESS_KEY}-old"`,
            new_value: `"${ACCESS_KEY}"`,
            secret_state: 'set',
          },
          {
            path: 'storage.s3.credentials.secret-access-key',
            old_value: '',
            new_value: `"${SECRET_KEY}"`,
            secret_state: '',
          },
        ],
      })
    );
    open('op-cfg');
    const diff = screen.getByTestId('om-pbm-configure-diff');
    expect(within(diff).getByText('Access key ID')).toBeInTheDocument();
    expect(within(diff).getByText('Set')).toBeInTheDocument();
    expect(within(diff).getByText('Secret access key')).toBeInTheDocument();
    expect(document.body.textContent).not.toContain(ACCESS_KEY);
    expect(document.body.textContent).not.toContain(SECRET_KEY);
  });

  const keyChanges = (state: OmBackupConfigureChange['secret_state']) =>
    ['access-key-id', 'secret-access-key'].map((key) => ({
      path: `storage.s3.credentials.${key}`,
      old_value: '',
      new_value: '',
      secret_state: state,
    }));

  it.each([
    ['set', false, 'Not setSet'],
    ['set', true, 'Not knownSet'],
    ['changed', false, 'SetChanged'],
    ['unchanged', false, 'SetUnchanged'],
    ['removed', false, 'SetRemoved'],
  ] as const)(
    'shows storage keys %s beside another change, current unknown: %s',
    (state, current_unknown, cells) => {
      useBackupConfigurePlan.mockReturnValue(
        planQuery({
          ...PLAN,
          current_unknown,
          changes: [PLAN.changes![0], ...keyChanges(state)],
        })
      );
      open('op-cfg');
      expect(
        within(screen.getByTestId('om-pbm-configure-diff'))
          .getAllByRole('row')
          .map((row) => row.textContent)
          .at(-1)
      ).toBe(`Storage keys${cells}`);
    }
  );

  it.each([
    ['only keys that stay', keyChanges('unchanged')],
    ['no entry', []],
  ])('says that nothing changes for a plan with %s', (_, changes) => {
    useBackupConfigurePlan.mockReturnValue(planQuery({ ...PLAN, changes }));
    open('op-cfg');
    expect(screen.getByTestId('om-pbm-configure-no-change')).toHaveTextContent(
      "PBM's configuration stays the same."
    );
    expect(screen.queryByTestId('om-pbm-configure-diff')).toBeNull();
    expect(screen.getByTestId('om-pbm-configure-impact')).toBeInTheDocument();
  });

  it('refuses to approve a stale plan and says how to go on', () => {
    useBackupConfigurePlan.mockReturnValue(planQuery({ ...PLAN, stale: true }));
    open('op-cfg');
    expect(screen.getByText(STALE_TEXT)).toBeInTheDocument();
    expect(approveButton()).toBeDisabled();
  });

  it('shows a refused approval, reads the operation and the plan again, and offers approval again once read', async () => {
    refuseWith(
      confirmMutate,
      'cluster cluster-1 is busy with operation op-backup'
    );
    open('op-cfg');
    approve();
    expect(operationRefetch).toHaveBeenCalledTimes(1);
    expect(planRefetch).toHaveBeenCalled();
    expect(
      screen.getByText('cluster cluster-1 is busy with operation op-backup')
    ).toBeInTheDocument();
    await waitFor(() => expect(approveButton()).toBeEnabled());
  });

  it('goes to the checking view after an approval refused because the plan went stale', () => {
    let reread: () => void = () => {};
    operationRefetch.mockReturnValue(
      new Promise<void>((resolve) => {
        reread = resolve;
      })
    );
    refuseWith(
      confirmMutate,
      'reviewed plan is stale; operation returned to checking'
    );
    const { rerender } = open('op-cfg');
    approve();
    expect(operationRefetch).toHaveBeenCalledTimes(1);
    // Until the operation is read again, the refusal may have moved it on.
    expect(approveButton()).toBeDisabled();

    useOmOperation.mockReturnValue({
      data: operation({ status: 'checking', version: 4 }),
      refetch: operationRefetch,
    });
    rerender(dialog('op-cfg'));
    reread();
    expect(screen.getByText('Checking the members…')).toBeInTheDocument();
    expect(approveButton()).toBeNull();
    expect(screen.queryByTestId('om-pbm-configure-diff')).toBeNull();
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'Could not approve the change: reviewed plan is stale; operation returned to checking'
    );

    useOmOperation.mockReturnValue({
      data: operation({ status: 'awaiting_confirmation', version: 5 }),
      refetch: operationRefetch,
    });
    rerender(dialog('op-cfg'));
    expect(useBackupConfigurePlan).toHaveBeenLastCalledWith('op-cfg', true, 5);
    expect(screen.queryByText(/reviewed plan is stale/)).toBeNull();
  });

  it('holds Cancel change while a refused approval reads the operation again', async () => {
    let reread: () => void = () => {};
    operationRefetch.mockReturnValue(
      new Promise<void>((resolve) => {
        reread = resolve;
      })
    );
    refuseWith(confirmMutate, 'operation version mismatch');
    open('op-cfg');
    approve();
    const cancelChange = screen.getByRole('button', { name: 'Cancel change' });
    expect(cancelChange).toBeDisabled();
    fireEvent.click(cancelChange);
    expect(cancelMutate).not.toHaveBeenCalled();

    reread();
    await waitFor(() => expect(cancelChange).toBeEnabled());
  });

  it('holds Approve after a refusal until the plan is read again too', async () => {
    let planRead: () => void = () => {};
    planRefetch.mockReturnValue(
      new Promise<void>((resolve) => {
        planRead = resolve;
      })
    );
    refuseWith(
      confirmMutate,
      'cluster cluster-1 is busy with operation op-backup'
    );
    open('op-cfg');
    approve();
    // The operation read has settled; the plan read has not.
    await act(() => operationRefetch.mock.results[0].value);
    expect(approveButton()).toBeDisabled();

    planRead();
    await waitFor(() => expect(approveButton()).toBeEnabled());
  });

  it.each(['checking', 'running', 'queued', 'failed', 'succeeded'] as const)(
    'offers no approval while the operation is %s',
    (status) => {
      useOmOperation.mockReturnValue({
        data: operation({ status, version: 4 }),
        refetch: operationRefetch,
      });
      open('op-cfg');
      expect(approveButton()).toBeNull();
    }
  );

  it('offers no approval for a plan read at an older version', () => {
    useBackupConfigurePlan.mockReturnValue({
      ...planQuery(),
      isPlaceholderData: true,
    });
    open('op-cfg');
    expect(approveButton()).toBeDisabled();
  });

  it('says a refusal for stale settings once, as the stale plan says it', async () => {
    refuseWith(
      confirmMutate,
      'the backup settings changed since this was proposed; cancel it, then configure PBM again'
    );
    const { rerender } = open('op-cfg');
    approve();
    expect(
      screen.getByText(/since this was proposed; cancel it/)
    ).toBeVisible();

    useBackupConfigurePlan.mockReturnValue(planQuery({ ...PLAN, stale: true }));
    rerender(dialog('op-cfg'));
    expect(await screen.findByText(STALE_TEXT)).toBeInTheDocument();
    expect(screen.queryByText(/since this was proposed; cancel it/)).toBeNull();
  });

  it('keeps a refused approval when the stale plan can no longer be read', async () => {
    refuseWith(confirmMutate, 'cluster-1 is busy');
    const { rerender } = open('op-cfg');
    approve();
    useBackupConfigurePlan.mockReturnValue({
      ...planQuery({ ...PLAN, stale: true }),
      isSuccess: false,
      isError: true,
      error: new Error('plan unread'),
    });
    rerender(dialog('op-cfg'));
    expect(await screen.findByText('plan unread')).toBeInTheDocument();
    expect(screen.queryByText(STALE_TEXT)).toBeNull();
    expect(screen.getByText('cluster-1 is busy')).toBeInTheDocument();
  });

  it('keeps the latest refusal while the configure runs, and drops it once that fails', () => {
    refuseWith(resumeMutate, 'no resume now');
    refuseWith(abandonMutate, 'the configure changed');
    const read = (status: OmOperationStatus, version: number) =>
      useOmOperation.mockReturnValue({
        data: operation({ status, version }),
        refetch: operationRefetch,
      });
    read('failed', 7);
    const { rerender } = open('op-cfg');
    fireEvent.click(screen.getByRole('button', { name: 'Resume' }));
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'Could not resume the change: no resume now'
    );
    fireEvent.click(screen.getByRole('button', { name: 'Abandon' }));
    fireEvent.click(screen.getByRole('button', { name: 'Confirm abandon' }));
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'Could not abandon the change: the configure changed'
    );

    read('running', 8);
    rerender(dialog('op-cfg'));
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'the configure changed'
    );
    read('failed', 9);
    rerender(dialog('op-cfg'));
    expect(screen.queryByTestId('om-error')).toBeNull();
  });

  it('waits for the plan before it offers approval', () => {
    useBackupConfigurePlan.mockReturnValue(planQuery(null));
    open('op-cfg');
    expect(screen.getByLabelText('Reading the change')).toBeInTheDocument();
    expect(approveButton()).toBeDisabled();
  });

  it.each([
    [
      'confirmed',
      { status: 'running', version: 4 },
      'Checking that every backup agent reports…',
    ],
    [
      'cancelled',
      { status: 'cancelled', version: 4 },
      'The change is cancelled.',
    ],
    [
      'sent back to checking',
      { status: 'checking', version: 4 },
      'Checking the members…',
    ],
  ] as const)(
    'polls a change awaiting approval and shows it %s elsewhere',
    (_how, polled, phase) => {
      const { rerender } = open('op-cfg');
      expect(useOmOperation).toHaveBeenCalledWith('op-cfg', {
        pollAwaiting: true,
      });
      expect(approveButton()).toBeEnabled();

      useOmOperation.mockReturnValue({
        data: operation(polled),
        refetch: operationRefetch,
      });
      rerender(dialog('op-cfg'));
      expect(screen.getByText(phase)).toBeInTheDocument();
      expect(approveButton()).toBeNull();
      expect(screen.queryByTestId('om-pbm-configure-diff')).toBeNull();
      expect(confirmMutate).not.toHaveBeenCalled();
    }
  );

  it('keeps Approve, its focus and the dialog through a poll that finds nothing new', () => {
    const { rerender } = open('op-cfg');
    const button = approveButton() as HTMLElement;
    button.focus();

    useOmOperation.mockReturnValue({
      data: operation(),
      refetch: operationRefetch,
    });
    rerender(dialog('op-cfg'));
    expect(approveButton()).toBe(button);
    expect(button).toBeEnabled();
    expect(button).toHaveFocus();
    expect(screen.getByRole('button', { name: 'Cancel change' })).toBeEnabled();
    expect(triggerMutate).not.toHaveBeenCalled();
  });

  it('approves only the plan read for the version a poll brings', () => {
    const { rerender } = open('op-cfg');

    // Still awaiting, at a version whose plan is not read yet.
    useOmOperation.mockReturnValue({
      data: operation({ version: 5 }),
      refetch: operationRefetch,
    });
    useBackupConfigurePlan.mockReturnValue({
      ...planQuery(),
      isPlaceholderData: true,
    });
    rerender(dialog('op-cfg'));
    expect(useBackupConfigurePlan).toHaveBeenLastCalledWith('op-cfg', true, 5);
    expect(approveButton()).toBeDisabled();

    useBackupConfigurePlan.mockReturnValue(planQuery());
    rerender(dialog('op-cfg'));
    approve();
    expect(confirmMutate).toHaveBeenCalledWith(
      { operationId: 'op-cfg', version: 5 },
      expect.anything()
    );
  });

  it('shows the shared-directory check of a filesystem configure as its own step while it runs', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'running', version: 4 }, [
        step('pbm_verify', 'succeeded'),
        step('pbm_fs_check', 'running'),
      ]),
      refetch: operationRefetch,
    });
    open('op-cfg');
    expect(screen.getByText('1 of 4 steps done.')).toBeInTheDocument();
    expect(
      screen
        .getAllByRole('row')
        .slice(1)
        .map((row) => within(row).getAllByRole('cell')[0].textContent)
    ).toEqual([
      'Checking every agent reports',
      'Checking that members share the storage directory',
      'Applying the configuration',
      'Refreshing the backup state',
    ]);
    expect(
      screen.getByLabelText(
        'Checking that members share the storage directory: Running'
      )
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        'Checking that every member shares the storage directory. This can take a minute or more.'
      )
    ).toBeInTheDocument();
    // A moving bar besides the step's own spinner, so a minute-long check does not look stuck.
    expect(
      screen.getAllByRole('progressbar').filter((bar) => !bar.closest('table'))
    ).toHaveLength(1);
    expect(screen.queryByText('Applying the configuration…')).toBeNull();
  });

  it('keeps an S3 configure on its three steps, with no shared-directory check', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'running', version: 4 }, [
        step('pbm_verify', 'succeeded'),
        step('pbm_config_apply', 'running'),
      ]),
      refetch: operationRefetch,
    });
    open('op-cfg');
    expect(screen.getByText('1 of 3 steps done.')).toBeInTheDocument();
    expect(screen.queryByText(/share the storage directory/)).toBeNull();
    expect(screen.getByText('Applying the configuration…')).toBeInTheDocument();
  });

  const NOT_SHARED_DETAIL =
    "on node02, the file written on node01 did not appear in the storage directory, so those members do not seem to share node01's directory (a mount that caches directories for over 60 s, as acdirmax or actimeo can set, can cause this too); mount the directory node01 uses at that path on them, then resume";

  it('says PBM kept its configuration when the shared-directory check failed after approval', () => {
    useOmOperation.mockReturnValue({
      data: operation(
        {
          status: 'failed',
          version: 7,
          started_at: '2026-12-24T10:01:00Z',
          error_code: 'failed',
          error_detail: NOT_SHARED_DETAIL,
        },
        [step('pbm_verify', 'succeeded'), step('pbm_fs_check', 'failed')]
      ),
      refetch: operationRefetch,
    });
    open('op-cfg');
    expect(
      screen.getByText(/Configuring PBM did not finish/)
    ).toHaveTextContent(
      "Configuring PBM did not finish, and PBM's configuration on this cluster was not changed. Resume to run it again. If the backup settings changed after this was approved, abandon this operation, then configure PBM again."
    );
    expect(screen.getByTestId('om-pbm-failure-cause')).toHaveTextContent(
      `Cause: ${NOT_SHARED_DETAIL}`
    );
    expect(screen.getByRole('button', { name: 'Resume' })).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Abandon' })).toBeEnabled();
  });

  it.each([
    [
      'an apply sent before a resume',
      [
        { ...step('pbm_config_apply', 'succeeded'), attempt: 1 },
        { ...step('pbm_fs_check', 'failed'), attempt: 2 },
        { ...step('pbm_config_apply', 'planned'), attempt: 2 },
      ],
      'Configuring PBM did not finish. Resume to run it again.',
    ],
    [
      'only a reopened apply, never sent',
      [step('pbm_fs_check', 'failed'), step('pbm_config_apply', 'planned')],
      "Configuring PBM did not finish, and PBM's configuration on this cluster was not changed. Resume to run it again.",
    ],
  ])(
    'says whether PBM kept its configuration after %s',
    (_case, steps, text) => {
      useOmOperation.mockReturnValue({
        data: operation(
          {
            status: 'failed',
            version: 7,
            started_at: null,
            error_code: 'failed',
          },
          steps
        ),
        refetch: operationRefetch,
      });
      open('op-cfg');
      expect(
        screen.getByText(/Configuring PBM did not finish/)
      ).toHaveTextContent(text);
    }
  );

  it.each([
    [
      'storage_members_unchecked',
      'no step of this configure reaches node03, so PMM cannot check that a backup agent there sees the shared storage directory; abandon this operation, then stop the backup agent there or remove that member from the replica set, and configure PBM again',
    ],
    [
      'storage_directory_not_sealed',
      'this configure holds no storage directory to check, so it cannot apply a filesystem storage; abandon it and configure PBM again',
    ],
  ])(
    'offers only to abandon a configure failed for %s, which a resume cannot clear',
    (reason, detail) => {
      useOmOperation.mockReturnValue({
        data: operation(
          {
            status: 'failed',
            version: 7,
            started_at: '2026-12-24T10:01:00Z',
            error_code: 'failed',
            error_detail: detail,
          },
          [step('pbm_verify', 'succeeded'), step('pbm_fs_check', 'failed')]
        ),
        refetch: operationRefetch,
      });
      useClusterPbmSummaries.mockReturnValue({
        ...READ,
        data: [
          {
            ...summary,
            configure: {
              state: 'failed',
              operation_id: 'op-cfg',
              reason,
              detail,
            },
          },
        ],
      });
      open('op-cfg');
      expect(
        screen.getByText(/Configuring PBM did not finish/)
      ).toHaveTextContent(
        "Configuring PBM did not finish, and PBM's configuration on this cluster was not changed. Abandon this operation, then configure PBM again."
      );
      expect(
        screen.getByText(/Configuring PBM did not finish/)
      ).not.toHaveTextContent(/Resume|If the backup settings changed/);
      expect(screen.getByTestId('om-pbm-failure-cause')).toHaveTextContent(
        `Cause: ${detail}`
      );
      expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
      expect(screen.getByRole('button', { name: 'Abandon' })).toBeEnabled();
    }
  );

  it.each([
    ['a resume cannot clear', 'storage_members_unchecked', READ, false],
    ['a resume can clear', 'storage_not_shared', READ, true],
    [
      'whose summaries cannot be read',
      '',
      { dataUpdatedAt: 1, errorUpdatedAt: Infinity, isError: true },
      true,
    ],
  ])(
    'holds Resume for a failure %s until summaries are read after it',
    (_case, reason, readAt, resumable) => {
      const summaries = (configure: object, at: object) => ({
        ...at,
        data: [{ ...summary, configure }],
      });
      useOmOperation.mockReturnValue({
        data: operation({ status: 'failed', version: 7, started_at: null }, [
          step('pbm_fs_check', 'failed'),
        ]),
        refetch: operationRefetch,
      });
      useClusterPbmSummaries.mockReturnValue(
        summaries(
          { state: 'failed', operation_id: 'op-cfg', reason: 'pbm_busy' },
          { dataUpdatedAt: 1, errorUpdatedAt: 1, isError: true }
        )
      );
      const { rerender } = open('op-cfg');
      const text = screen.getByText(/Configuring PBM did not finish/);
      expect(text).not.toHaveTextContent(/Resume|Abandon/);
      expect(screen.getByRole('button', { name: 'Resume' })).toBeDisabled();
      expect(screen.getByRole('button', { name: 'Abandon' })).toBeEnabled();

      useClusterPbmSummaries.mockReturnValue({
        data: undefined,
        dataUpdatedAt: 0,
        errorUpdatedAt: 1,
        isError: true,
      });
      rerender(dialog('op-cfg'));
      expect(screen.getByRole('button', { name: 'Resume' })).toBeDisabled();

      useClusterPbmSummaries.mockReturnValue(
        summaries({ state: 'failed', operation_id: 'op-cfg', reason }, readAt)
      );
      rerender(dialog('op-cfg'));
      expect(text).toHaveTextContent(
        resumable ? /Resume to run it again/ : /Abandon this operation/
      );
      expect(screen.queryAllByRole('button', { name: 'Resume' })).toHaveLength(
        resumable ? 1 : 0
      );
      if (resumable) {
        expect(screen.getByRole('button', { name: 'Resume' })).toBeEnabled();
      }
    }
  );

  it.each([
    [
      'storage_agent_unmatched',
      "PMM could not match the backup agent on node03 to a member it checks, as its exporter metrics do not give every member's name in the replica set; check that PMM's MongoDB exporter reports from every member, then resume",
    ],
    ['storage_not_shared', NOT_SHARED_DETAIL],
    [
      'storage_owner_mismatch',
      'on node02, the storage sees pbm-agent there and on node01 as different users, so one cannot write in the directories the other creates for backups; run pbm-agent with the same numeric user id on every member, or have the storage server map all users to one, give the directories already in the storage to that user, then resume',
    ],
    [
      'storage_check_failed',
      "on node02, the check could not run as pbm-agent's user, or pbm-agent restarted during it; resume to check again",
    ],
  ])('keeps Resume for a configure failed for %s', (reason, detail) => {
    useOmOperation.mockReturnValue({
      data: operation(
        {
          status: 'failed',
          version: 7,
          started_at: null,
          error_code: 'failed',
          error_detail: detail,
        },
        [step('pbm_verify', 'succeeded'), step('pbm_fs_check', 'failed')]
      ),
      refetch: operationRefetch,
    });
    useClusterPbmSummaries.mockReturnValue({
      ...READ,
      data: [
        {
          ...summary,
          configure: {
            state: 'failed',
            operation_id: 'op-cfg',
            reason,
            detail,
          },
        },
      ],
    });
    open('op-cfg');
    expect(
      screen.getByText(/Configuring PBM did not finish/)
    ).toHaveTextContent(
      "Configuring PBM did not finish, and PBM's configuration on this cluster was not changed. Resume to run it again."
    );
    expect(screen.getByTestId('om-pbm-failure-cause')).toHaveTextContent(
      `Cause: ${detail}`
    );
    expect(screen.getByRole('button', { name: 'Resume' })).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Abandon' })).toBeEnabled();
  });

  it('follows a resumed filesystem configure through its second verify and check, the old failure pending', () => {
    const attempt = (name: string, status: string, n: number) => ({
      ...step(name, status),
      id: `${name}-${n}`,
      attempt: n,
    });
    const firstPass = [
      attempt('pbm_verify', 'succeeded', 1),
      attempt('pbm_fs_check', 'failed', 1),
    ];
    useOmOperation.mockReturnValue({
      data: operation({ status: 'running', version: 9 }, [
        ...firstPass,
        attempt('pbm_verify', 'running', 2),
      ]),
      refetch: operationRefetch,
    });
    const { rerender } = open('op-cfg');
    expect(
      screen.getByText('Checking that every backup agent reports…')
    ).toBeInTheDocument();
    expect(screen.queryByText(/every member shares/)).toBeNull();
    expect(screen.getByText('0 of 4 steps done.')).toBeInTheDocument();
    expect(
      screen.getByLabelText('Checking every agent reports: Running (attempt 2)')
    ).toBeInTheDocument();
    expect(
      screen.getByLabelText(
        'Checking that members share the storage directory: Pending'
      )
    ).toBeInTheDocument();
    expect(screen.queryByLabelText(/: Failed/)).toBeNull();

    useOmOperation.mockReturnValue({
      data: operation({ status: 'running', version: 10 }, [
        ...firstPass,
        attempt('pbm_verify', 'succeeded', 2),
        attempt('pbm_fs_check', 'running', 2),
      ]),
      refetch: operationRefetch,
    });
    rerender(dialog('op-cfg'));
    expect(
      screen.getByText(
        'Checking that every member shares the storage directory. This can take a minute or more.'
      )
    ).toBeInTheDocument();
    expect(screen.getByText('1 of 4 steps done.')).toBeInTheDocument();
    expect(
      screen.getByLabelText(
        'Checking that members share the storage directory: Running (attempt 2)'
      )
    ).toBeInTheDocument();

    useOmOperation.mockReturnValue({
      data: operation({ status: 'failed', version: 11, error_code: 'failed' }, [
        ...firstPass,
        attempt('pbm_verify', 'succeeded', 2),
        attempt('pbm_fs_check', 'failed', 2),
      ]),
      refetch: operationRefetch,
    });
    rerender(dialog('op-cfg'));
    expect(
      screen.getByLabelText(
        'Checking that members share the storage directory: Failed (attempt 2)'
      )
    ).toBeInTheDocument();
  });

  it('says the check runs next once a resumed verify passed, before the new attempt starts', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'running', version: 10 }, [
        step('pbm_verify', 'succeeded'),
        step('pbm_fs_check', 'failed'),
        { ...step('pbm_verify', 'succeeded'), id: 'pbm_verify-2', attempt: 2 },
      ]),
      refetch: operationRefetch,
    });
    open('op-cfg');
    expect(
      screen.getByText(
        'Checking that every member shares the storage directory. This can take a minute or more.'
      )
    ).toBeInTheDocument();
    expect(screen.queryByText('Applying the configuration…')).toBeNull();
  });

  it.each([
    [
      "the server could not build this cluster's summary",
      {
        ...READ,
        data: [{ ...summary, state: 'unknown', configure: undefined }],
      },
    ],
    [
      'reading them fails again and no summary was ever read',
      {
        data: undefined,
        dataUpdatedAt: 0,
        errorUpdatedAt: Infinity,
        isError: false,
        isPending: true,
      },
    ],
  ])('offers Resume while %s', (_case, summaries) => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'failed', version: 7, started_at: null }, [
        step('pbm_fs_check', 'failed'),
      ]),
      refetch: operationRefetch,
    });
    useClusterPbmSummaries.mockReturnValue(summaries);
    open('op-cfg');
    expect(
      screen.getByText(/Configuring PBM did not finish/)
    ).toHaveTextContent(/Resume to run it again/);
    expect(screen.getByRole('button', { name: 'Resume' })).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Abandon' })).toBeEnabled();
  });

  it.each([
    ["another configure's failure", { operation_id: 'op-other' }],
    ['this configure before it failed', { state: 'applying' }],
  ])('holds Resume while the summaries show %s', (_case, shown) => {
    useOmOperation.mockReturnValue({
      data: operation(
        {
          status: 'failed',
          version: 7,
          started_at: null,
          error_code: 'failed',
        },
        [step('pbm_verify', 'succeeded'), step('pbm_fs_check', 'failed')]
      ),
      refetch: operationRefetch,
    });
    const read = (configure: object) => ({
      ...READ,
      data: [
        {
          ...summary,
          configure: {
            ...failedSummary.configure,
            reason: 'storage_members_unchecked',
            ...configure,
          },
        },
      ],
    });
    useClusterPbmSummaries.mockReturnValue(read(shown));
    const { rerender } = open('op-cfg');
    const text = screen.getByText(/Configuring PBM did not finish/);
    expect(text.textContent).toMatch(
      /^Configuring PBM did not finish, and PBM's configuration on this cluster was not changed\./
    );
    expect(text).not.toHaveTextContent(/Resume|Abandon/);
    expect(screen.getByRole('button', { name: 'Resume' })).toBeDisabled();

    useClusterPbmSummaries.mockReturnValue(read({}));
    rerender(dialog('op-cfg'));
    expect(text).toHaveTextContent(/Abandon this operation/);
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
  });

  it.each([
    [
      'resumed',
      { state: 'applying', operation_id: 'op-cfg' },
      'running' as const,
      'Checking that every backup agent reports…',
    ],
    [
      'abandoned',
      { state: 'pending_apply', operation_id: '' },
      'abandoned' as const,
      /The operation is abandoned/,
    ],
    [
      'abandoned and followed by another configure',
      { state: 'checking', operation_id: 'op-other' },
      'abandoned' as const,
      /The operation is abandoned/,
    ],
  ])(
    'follows a failed configure %s elsewhere',
    (_case, configure, status, text) => {
      useOmOperation.mockReturnValue({
        data: operation({ status: 'failed', version: 7 }),
        refetch: operationRefetch,
      });
      const { rerender } = open('op-cfg');
      expect(
        screen.getByText(/Configuring PBM did not finish/)
      ).toBeInTheDocument();
      expect(operationRefetch).not.toHaveBeenCalled();

      operationRefetch.mockImplementation(() => {
        useOmOperation.mockReturnValue({
          data: operation({ status, version: 8 }),
          refetch: operationRefetch,
        });
        return Promise.resolve();
      });
      useClusterPbmSummaries.mockReturnValue({
        ...READ,
        data: [{ ...summary, configure }],
      });
      rerender(dialog('op-cfg'));
      expect(operationRefetch).toHaveBeenCalledTimes(1);
      rerender(dialog('op-cfg'));
      expect(screen.getByText(text)).toBeInTheDocument();
      expect(screen.queryByText(/Configuring PBM did not finish/)).toBeNull();
      expect(operationRefetch).toHaveBeenCalledTimes(1);
    }
  );

  it('reads a failed configure again once per summary that contradicts it, and never for one it cannot read', () => {
    const failedAgain = () =>
      useOmOperation.mockReturnValue({
        data: operation({ status: 'failed', version: 7 }),
        refetch: operationRefetch,
      });
    const later = Date.now() + 60_000;
    const show = (configure: object | undefined, dataUpdatedAt: number) => {
      failedAgain();
      useClusterPbmSummaries.mockReturnValue({
        ...READ,
        dataUpdatedAt,
        data: [{ ...summary, configure }],
      });
      rerender(dialog('op-cfg'));
    };
    const moved = { state: 'applying', operation_id: 'op-cfg' };
    failedAgain();
    useClusterPbmSummaries.mockReturnValue({
      ...READ,
      dataUpdatedAt: 1,
      data: [{ ...summary, configure: moved }],
    });
    const { rerender } = open('op-cfg');
    expect(operationRefetch).not.toHaveBeenCalled();

    show(undefined, later);
    expect(operationRefetch).not.toHaveBeenCalled();

    show(moved, later + 1);
    show(moved, later + 1);
    expect(operationRefetch).toHaveBeenCalledTimes(1);

    show(moved, later + 2);
    expect(operationRefetch).toHaveBeenCalledTimes(2);

    show(failedSummary.configure, later + 3);
    expect(operationRefetch).toHaveBeenCalledTimes(2);
  });

  it('reviews a filesystem configure with its shared-directory check first, each impact its own line', () => {
    useBackupConfigurePlan.mockReturnValue(
      planQuery({
        ...PLAN,
        impact: [
          'Before PBM gets the configuration, PMM checks that the backup agents on all members share one storage directory and can write in what the others create there, making and removing small files and directories named .pmm-storage-check.* in it.',
          ...(PLAN.impact ?? []),
        ],
      })
    );
    open('op-cfg');
    const lines = within(screen.getByTestId('om-pbm-configure-impact'))
      .getAllByText(/./)
      .map((line) => line.textContent);
    expect(lines).toEqual([
      'Before PBM gets the configuration, PMM checks that the backup agents on all members share one storage directory and can write in what the others create there, making and removing small files and directories named .pmm-storage-check.* in it.',
      'PBM stores the new configuration and then checks the storage from every backup agent.',
      'Backups in the previous storage stay there; PMM lists them again only when that storage is configured again.',
    ]);
  });

  it('follows an approved configure on its step grid to success', () => {
    const { rerender } = open('op-cfg');
    approve();

    useOmOperation.mockReturnValue({
      data: operation({ status: 'running', version: 4 }, [
        step('pbm_verify', 'succeeded'),
        step('pbm_config_apply', 'running'),
      ]),
    });
    rerender(dialog('op-cfg'));
    expect(screen.getByText('Applying the configuration…')).toBeInTheDocument();
    expect(screen.getByText('1 of 3 steps done.')).toBeInTheDocument();
    expect(
      screen.getByRole('columnheader', { name: 'Status' })
    ).toBeInTheDocument();
    expect(
      screen.getByLabelText('Checking every agent reports: Succeeded')
    ).toBeInTheDocument();
    expect(
      screen.getByLabelText('Applying the configuration: Running')
    ).toBeInTheDocument();
    expect(
      screen.getByLabelText('Refreshing the backup state: Pending')
    ).toBeInTheDocument();
    expect(screen.queryByTestId('om-pbm-configure-diff')).toBeNull();
    expect(approveButton()).toBeNull();

    useOmOperation.mockReturnValue({
      data: operation({ status: 'succeeded', version: 6 }, [
        step('pbm_verify', 'succeeded'),
        step('pbm_config_apply', 'succeeded'),
        step('refresh_backup_state', 'succeeded'),
      ]),
    });
    rerender(dialog('op-cfg'));
    expect(
      screen.getByText('PBM on rs-prod now uses this storage.')
    ).toBeInTheDocument();
    expect(screen.getByText('3 of 3 steps done.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Close' })).toBeInTheDocument();
  });

  it('names the failed cause and offers Resume and Abandon with the version', () => {
    useOmOperation.mockReturnValue({
      data: operation(
        {
          status: 'failed',
          version: 7,
          started_at: '2026-12-23T10:01:00Z',
          error_code: 'failed',
          error_detail:
            'the backup agents on node01:27017 cannot reach the storage',
        },
        [
          step('pbm_verify', 'succeeded'),
          step('pbm_config_apply', 'succeeded'),
          step('refresh_backup_state', 'failed'),
        ]
      ),
    });
    open('op-cfg');
    expect(
      screen.getByText(/Configuring PBM did not finish/)
    ).toHaveTextContent(
      'If the backup settings changed after this was approved, abandon this operation, then configure PBM again.'
    );
    expect(screen.getByTestId('om-pbm-failure-cause')).toHaveTextContent(
      'Cause: the backup agents on node01:27017 cannot reach the storage'
    );
    expect(
      screen.getByLabelText('Refreshing the backup state: Failed')
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Resume' }));
    expect(resumeMutate).toHaveBeenCalledWith(
      {
        operationId: 'op-cfg',
        version: 7,
      },
      expect.anything()
    );

    fireEvent.click(screen.getByRole('button', { name: 'Abandon' }));
    expect(abandonMutate).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Confirm abandon' }));
    expect(abandonMutate).toHaveBeenCalledWith(
      {
        operationId: 'op-cfg',
        version: 7,
      },
      expect.anything()
    );
  });

  it('names the members the check has not read while it checks', () => {
    const waiting_detail =
      'PMM has not read the members on node02 yet; check that their pmm-agents are connected';
    useOmOperation.mockReturnValue({
      data: operation({ status: 'checking', version: 1, waiting_detail }),
    });
    // A summary whose last read failed carries no text.
    useClusterPbmSummaries.mockReturnValue({
      ...READ,
      data: [
        {
          ...summary,
          configure: { state: 'checking', operation_id: 'op-cfg' },
        },
      ],
    });
    open('op-cfg');
    expect(screen.getByText('Checking the members…')).toBeInTheDocument();
    expect(screen.getByTestId('om-pbm-configure-waiting')).toHaveTextContent(
      waiting_detail
    );
    expect(
      screen.getByRole('button', { name: 'Cancel change' })
    ).toBeInTheDocument();
  });

  it('names the hosts whose backup agents hold it back while it runs', () => {
    const waiting_detail =
      'PBM last reported that pbm-agent is not ok on node02:27017; check that mongod and pbm-agent run there or, if a host is gone for good, remove that host from the replica set';
    useOmOperation.mockReturnValue({
      data: operation({ status: 'running', version: 5, waiting_detail }, [
        step('pbm_config_apply', 'succeeded'),
        step('refresh_backup_state', 'unknown'),
      ]),
    });
    open('op-cfg');
    expect(screen.getByTestId('om-pbm-configure-waiting')).toHaveTextContent(
      waiting_detail
    );
  });

  it("says nothing of another configure's unread members", () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'checking', version: 1 }),
    });
    useClusterPbmSummaries.mockReturnValue({
      ...READ,
      data: [
        {
          ...summary,
          configure: {
            state: 'checking',
            operation_id: 'op-other',
            reason: 'members_unread',
            detail: 'PMM has not read the members on node02 yet',
          },
        },
      ],
    });
    open('op-cfg');
    expect(screen.queryByTestId('om-pbm-configure-unread')).toBeNull();
    expect(screen.queryByTestId('om-pbm-configure-waiting')).toBeNull();
  });

  it('says which members a configure that succeeded could not read, as no failure', () => {
    const detail =
      'PBM was configured, but PMM could not read the members on node02; the next scan checks them';
    useOmOperation.mockReturnValue({
      data: operation({ status: 'succeeded', version: 6 }, [
        step('pbm_verify', 'succeeded'),
        step('pbm_config_apply', 'succeeded'),
        step('refresh_backup_state', 'succeeded'),
      ]),
    });
    useClusterPbmSummaries.mockReturnValue({
      ...READ,
      data: [
        {
          ...summary,
          configure: {
            state: 'applied',
            operation_id: 'op-cfg',
            reason: 'members_unread',
            detail,
          },
        },
      ],
    });
    open('op-cfg');
    expect(
      screen.getByText('PBM on rs-prod now uses this storage.')
    ).toBeInTheDocument();
    expect(screen.getByTestId('om-pbm-configure-unread')).toHaveTextContent(
      detail
    );
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
  });

  it('says nothing of an approval for a configure that failed its check', () => {
    useOmOperation.mockReturnValue({
      data: operation({
        status: 'failed',
        version: 2,
        started_at: null,
        error_code: 'pbm_version_mismatch',
        error_detail:
          'a member runs another PBM release than the one PMM installed',
      }),
      refetch: operationRefetch,
    });
    open('op-cfg');
    const alert = screen.getByText(/Configuring PBM did not finish/);
    expect(alert).toHaveTextContent(
      "Configuring PBM did not finish, and PBM's configuration on this cluster was not changed. Resume to run it again."
    );
    expect(alert).not.toHaveTextContent('after this was approved');
    expect(screen.getByTestId('om-pbm-failure-cause')).toHaveTextContent(
      'Cause: a member runs another PBM release than the one PMM installed'
    );
  });

  it('names the storage key file a member leaves open, and re-checks on Resume', () => {
    useOmOperation.mockReturnValue({
      data: operation({
        status: 'failed',
        version: 2,
        error_code: 'pbm_key_file_too_open',
        error_detail:
          'on node01, /etc/pbm-agent must be a directory (not a link) owned by root that only root can write, and the storage key file storage.env in it, if present, a regular file (not a link) owned by root with mode 0600',
      }),
    });
    open('op-cfg');
    expect(screen.getByTestId('om-pbm-failure-cause')).toHaveTextContent(
      'Cause: on node01, /etc/pbm-agent must be a directory (not a link) owned by root that only root can write, and the storage key file storage.env in it, if present, a regular file (not a link) owned by root with mode 0600'
    );
    expect(screen.queryByText(/as root through each member/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Resume' }));
    expect(resumeMutate).toHaveBeenCalledWith(
      {
        operationId: 'op-cfg',
        version: 2,
      },
      expect.anything()
    );
  });

  it.each([
    [
      'storage_unreachable',
      undefined,
      'PBM could not initialize the storage (the bucket may be missing or not writable); fix the storage, then resume',
      'Cause: ',
    ],
    [
      'failed',
      'node02',
      'the pmm-agent on node02, which may have received the configuration, is not connected; start it and resume, or abandon this operation and configure PBM again',
      'Failed on node02: ',
    ],
  ])("shows the server's whole text for %s", (code, host, detail, lead) => {
    useOmOperation.mockReturnValue({
      data: operation({
        status: 'failed',
        error_code: code,
        error_detail: detail,
        error_member_host: host,
      }),
    });
    open('op-cfg');
    expect(screen.getByTestId('om-pbm-failure-cause').textContent).toBe(
      `${lead}${detail}`
    );
  });

  it('says how to apply the settings once the configure is abandoned', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'abandoned' }),
    });
    open('op-cfg');
    expect(
      screen.getByText(/The operation is abandoned. Configure PBM again/)
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
  });

  it('says a change left unapproved past its window expired', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'cancelled', cancelled_by: 'approval_window' }),
    });
    open('op-cfg');
    expect(
      screen.getByText('The change expired while waiting for approval.')
    ).toBeInTheDocument();
    expect(approveButton()).toBeNull();
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
  });

  it('says a change someone cancelled is cancelled', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'cancelled', cancelled_by: 'admin' }),
    });
    open('op-cfg');
    expect(screen.getByText('The change is cancelled.')).toBeInTheDocument();
    expect(screen.queryByText(/expired/)).toBeNull();
  });

  it('shows the sudoers fix when the check blocks on elevation, and re-checks', () => {
    useOmOperation.mockReturnValue({
      data: operation({ status: 'failed', error_code: 'agent_sudo_limited' }),
    });
    open('op-cfg');
    expect(
      screen.getByText(/PMM configures Percona Backup for MongoDB as root/)
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Re-check' }));
    expect(resumeMutate).toHaveBeenCalledWith(
      { operationId: 'op-cfg', version: 3 },
      expect.anything()
    );
  });

  it('cancels a change awaiting approval and hands back to the caller', () => {
    cancelMutate.mockImplementation((_action, opts) => {
      opts?.onSuccess?.();
      opts?.onSettled?.();
    });
    open('op-cfg');
    fireEvent.click(screen.getByRole('button', { name: 'Cancel change' }));
    expect(cancelMutate).toHaveBeenCalledWith(
      { operationId: 'op-cfg', version: 3 },
      expect.anything()
    );
    expect(onCancelled).toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('shows a refused cancel and stays open', () => {
    refuseWith(cancelMutate, 'operation op-cfg changed; read it again');
    open('op-cfg');
    fireEvent.click(screen.getByRole('button', { name: 'Cancel change' }));
    expect(screen.getByTestId('om-error')).toHaveTextContent(
      'Could not cancel the change: operation op-cfg changed; read it again'
    );
    expect(operationRefetch).toHaveBeenCalledTimes(1);
    expect(onCancelled).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
  });

  it.each([
    ['a configure it was given', 'op-cfg'],
    ['a configure it started', null],
  ])(
    'leaves %s awaiting approval when closed by Escape, the backdrop or Close',
    (_which, operationId) => {
      open(operationId);
      fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
      const container = document.querySelector('.MuiDialog-container');
      if (!container) {
        throw new Error('no dialog container');
      }
      fireEvent.mouseDown(container);
      fireEvent.click(container);
      fireEvent.click(screen.getByRole('button', { name: 'Close' }));

      expect(onClose).toHaveBeenCalledTimes(3);
      expect(cancelMutate).not.toHaveBeenCalled();
      expect(onCancelled).not.toHaveBeenCalled();
    }
  );

  it('does not cancel a running configure when closed', () => {
    useOmOperation.mockReturnValue({ data: operation({ status: 'running' }) });
    open('op-cfg');
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(cancelMutate).not.toHaveBeenCalled();
    expect(onClose).toHaveBeenCalled();
  });

  it('offers an admin who cannot change settings no approval or recovery', () => {
    asAdminWhoCannotMutate();
    open('op-cfg');
    expect(screen.getByTestId('om-pbm-configure-diff')).toBeInTheDocument();
    expect(approveButton()).toBeNull();
    expect(screen.queryByRole('button', { name: 'Cancel change' })).toBeNull();
  });

  it('gives a viewer or editor no plan and no approval', () => {
    asReadOnlyReader();
    useBackupConfigurePlan.mockReturnValue(planQuery(null));
    open('op-cfg');
    expect(useBackupConfigurePlan).toHaveBeenLastCalledWith('op-cfg', false, 3);
    expect(screen.queryByTestId('om-pbm-configure-diff')).toBeNull();
    expect(approveButton()).toBeNull();

    useOmOperation.mockReturnValue({ data: operation({ status: 'failed' }) });
    open('op-cfg');
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Abandon' })).toBeNull();
  });
});

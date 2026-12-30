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
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PbmActions, pbmActionsOf } from '../src/components/PbmActions';
import { RowDialogHost } from '../src/components/RowDialogHost';
import type { OmOperation, OmPbmSummary } from '../src/types';
import { asAdminWhoCannotMutate, asReadOnlyReader } from './auth';

const { operations } = vi.hoisted(() => ({
  operations: { current: [] as OmOperation[] },
}));

vi.mock('../src/operationHooks', async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  useOmOperations: () => ({ data: operations.current }),
}));

vi.mock('../src/components/InstallPbmDialog', () => ({
  InstallPbmDialog: ({ reopen }: { reopen: boolean }) => (
    <div>install dialog{reopen ? ' (reopened)' : ''}</div>
  ),
}));

vi.mock('../src/components/UninstallPbmDialog', () => ({
  UninstallPbmDialog: () => <div>uninstall dialog</div>,
}));

vi.mock('../src/components/ConfigurePbmDialog', () => ({
  ConfigurePbmDialog: ({ operationId }: { operationId?: string }) => (
    <div>configure dialog{operationId ? ` (${operationId})` : ''}</div>
  ),
}));

vi.mock('../src/components/RunBackupDialog', () => ({
  RunBackupDialog: ({ operationId }: { operationId?: string }) => (
    <div>backup dialog{operationId ? ` (${operationId})` : ''}</div>
  ),
}));

vi.mock('../src/components/DeleteBackupDialog', () => ({
  DeleteBackupDialog: ({ operationId }: { operationId?: string }) => (
    <div>delete dialog ({operationId})</div>
  ),
}));

const { settings } = vi.hoisted(() => ({
  settings: { current: [] as { key: string; value: unknown }[] },
}));

vi.mock('../src/settingsHooks', async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  useOmSettings: () => ({ data: settings.current, isPending: false }),
}));

const summary = (overrides: Partial<OmPbmSummary> = {}): OmPbmSummary => ({
  cluster_id: 'cluster-1',
  state: 'not_installed',
  reason: '',
  storage_type: '',
  backup_count: 0,
  stale: false,
  ...overrides,
});

const op = (overrides: Partial<OmOperation>): OmOperation => ({
  id: 'op-1',
  kind: 'pbm.install',
  kind_version: 1,
  cluster_id: 'cluster-1',
  status: 'running',
  version: 1,
  params_revision: 1,
  trigger: 'user',
  created_at: '2026-12-21T10:00:00Z',
  residual_hosts: [],
  ...overrides,
});

beforeEach(() => {
  operations.current = [];
  settings.current = [{ key: 'backup.enabled', value: true }];
});

afterEach(() => {
  vi.clearAllMocks();
});

const BACK_UP = { action: 'backup', label: 'Back up now', reopen: false };
const INSTALL = { action: 'install', label: 'Install PBM', reopen: false };
const UNINSTALL = {
  action: 'uninstall',
  label: 'Uninstall PBM',
  reopen: false,
};
const CONFIGURE = {
  action: 'configure',
  label: 'Configure PBM',
  reopen: false,
};

const installed = (state: string): Partial<OmPbmSummary> => ({
  state: 'read',
  installed_by_operations: true,
  backup_owner: 'operations',
  configure: { state, operation_id: '' },
});

describe('pbmActionsOf', () => {
  it('offers Install where no backup agent runs', () => {
    expect(pbmActionsOf(summary(), [])).toEqual([INSTALL]);
  });

  it('offers a backup and Uninstall once PMM installed the agent', () => {
    expect(
      pbmActionsOf(
        summary({
          state: 'not_configured',
          installed_by_operations: true,
          backup_owner: 'operations',
        }),
        [op({ status: 'succeeded' })]
      )
    ).toEqual([BACK_UP, UNINSTALL]);
  });

  it('offers Install again and Uninstall after an unfinished install', () => {
    expect(
      pbmActionsOf(
        summary({ state: 'not_configured', installed_by_operations: true }),
        [op({ status: 'abandoned' })]
      )
    ).toEqual([INSTALL, UNINSTALL]);
  });

  it('offers nothing for an agent PMM did not install', () => {
    expect(pbmActionsOf(summary({ state: 'read' }), [])).toEqual([]);
    expect(pbmActionsOf(summary({ state: 'unknown' }), [])).toEqual([]);
  });

  it('shows an install that is still checking or running', () => {
    for (const status of ['checking', 'running'] as const) {
      expect(pbmActionsOf(summary(), [op({ status })])).toEqual([
        { action: 'install', label: 'Show PBM install', reopen: true },
      ]);
    }
  });

  it('offers to resume a failed install', () => {
    expect(
      pbmActionsOf(summary({ installed_by_operations: true }), [
        op({ status: 'failed' }),
      ])
    ).toEqual([
      { action: 'install', label: 'Resume PBM install', reopen: true },
    ]);
  });

  it('only shows an install that cannot be resumed', () => {
    expect(
      pbmActionsOf(summary({ installed_by_operations: true }), [
        op({ status: 'failed', failure_reason: 'pbm_version_too_old' }),
      ])
    ).toEqual([{ action: 'install', label: 'Show PBM install', reopen: true }]);
  });

  it('shows an open uninstall', () => {
    expect(
      pbmActionsOf(summary({ installed_by_operations: true }), [
        op({ kind: 'pbm.uninstall', status: 'awaiting_confirmation' }),
      ])
    ).toEqual([
      { action: 'uninstall', label: 'Show PBM uninstall', reopen: true },
    ]);
  });

  it('offers to resume a failed uninstall', () => {
    expect(
      pbmActionsOf(summary({ installed_by_operations: true }), [
        op({ kind: 'pbm.uninstall', status: 'failed' }),
      ])
    ).toEqual([
      { action: 'uninstall', label: 'Resume PBM uninstall', reopen: true },
    ]);
  });

  it('offers Configure where the settings can be applied, with Uninstall', () => {
    for (const state of ['pending_apply', 'applied'] as const) {
      expect(pbmActionsOf(summary(installed(state)), [])).toEqual([
        BACK_UP,
        CONFIGURE,
        UNINSTALL,
      ]);
    }
  });

  it.each(['none', 'cannot_apply'])(
    'offers no Configure while the settings give nothing to apply (%s)',
    (state) => {
      expect(pbmActionsOf(summary(installed(state)), [])).toEqual([
        BACK_UP,
        UNINSTALL,
      ]);
    }
  );

  it('shows a configure that is still checking', () => {
    expect(
      pbmActionsOf(summary(installed('checking')), [
        op({ id: 'op-cfg', kind: 'pbm.configure', status: 'checking' }),
      ])
    ).toEqual([
      {
        action: 'configure',
        label: 'Show PBM configuration',
        reopen: true,
        operationId: 'op-cfg',
      },
    ]);
  });

  it("offers no Configure where PBM is not PMM's", () => {
    expect(
      pbmActionsOf(
        summary({
          state: 'read',
          configure: { state: 'pending_apply', operation_id: '' },
        }),
        []
      )
    ).toEqual([]);
  });

  it('shows an open configure by its id, and offers to resume a failed one', () => {
    expect(
      pbmActionsOf(summary(installed('awaiting_approval')), [
        op({
          id: 'op-cfg',
          kind: 'pbm.configure',
          status: 'awaiting_confirmation',
        }),
      ])
    ).toEqual([
      {
        action: 'configure',
        label: 'Show PBM configuration',
        reopen: true,
        operationId: 'op-cfg',
      },
    ]);
    expect(
      pbmActionsOf(summary(installed('pending_apply')), [
        op({ id: 'op-cfg', kind: 'pbm.configure', status: 'failed' }),
      ])
    ).toEqual([
      {
        action: 'configure',
        label: 'Resume PBM configuration',
        reopen: true,
        operationId: 'op-cfg',
      },
    ]);
  });

  it('only shows a failed configure whose reason rules out a resume', () => {
    const failed = op({
      id: 'op-cfg',
      kind: 'pbm.configure',
      status: 'failed',
    });
    const failedFor = (operationId: string) =>
      summary({
        ...installed('failed'),
        configure: {
          state: 'failed',
          operation_id: operationId,
          reason: 'storage_directory_not_sealed',
        },
      });
    expect(pbmActionsOf(failedFor('op-cfg'), [failed])).toEqual([
      {
        action: 'configure',
        label: 'Show PBM configuration',
        reopen: true,
        operationId: 'op-cfg',
      },
    ]);
    expect(pbmActionsOf(failedFor('op-other'), [failed])[0].label).toBe(
      'Resume PBM configuration'
    );
  });

  it.each([
    ['backup.run', 'running', '', 'backup', 'Show backup'],
    ['backup.run', 'failed', 'backup_stalled', 'backup', 'Resume backup'],
    ['backup.run', 'failed', 'backup_failed', 'backup', 'Show backup'],
    ['backup.run', 'failed', 'start_ambiguous', 'backup', 'Show backup'],
    ['backup.run', 'failed', 'namespaces_missing', 'backup', 'Show backup'],
    [
      'backup.delete',
      'failed',
      'delete_not_done',
      'delete_backup',
      'Resume backup delete',
    ],
  ] as const)(
    'offers only the open %s (%s %s)',
    (kind, status, failure_reason, action, label) => {
      expect(
        pbmActionsOf(summary(installed('applied')), [
          op({ kind, status, failure_reason }),
        ])
      ).toEqual([{ action, label, reopen: true, operationId: 'op-1' }]);
    }
  );

  it('shows a failed restore also beside other open work', () => {
    const failed = op({ id: 'res-1', kind: 'restore.run', status: 'failed' });
    const show = {
      action: 'restore',
      label: 'Show restore',
      reopen: true,
      operationId: 'res-1',
    };
    const beside = (kind: string, status: OmOperation['status']) =>
      pbmActionsOf(summary(installed('applied')), [
        op({ kind, status }),
        failed,
      ]);
    expect(beside('cluster.allow_writes', 'running')).toEqual([show]);
    expect(beside('restore.check', 'running')).toEqual([
      expect.objectContaining({ action: 'restore_check' }),
      show,
    ]);
    expect(beside('cluster.allow_writes', 'awaiting_confirmation')).toEqual([
      {
        action: 'allow_writes',
        label: 'Allow writes',
        reopen: true,
        operationId: 'op-1',
      },
      show,
    ]);
  });

  it.each([
    ['restore.check', 'restore_check', 'Show restore check'],
    ['restore.run', 'restore', 'Show restore'],
  ])('shows an open %s by its id, also a failed one', (kind, action, label) => {
    for (const status of ['running', 'failed'] as const) {
      expect(
        pbmActionsOf(summary(installed('applied')), [op({ kind, status })])
      ).toEqual([{ action, label, reopen: true, operationId: 'op-1' }]);
    }
  });

  const LAST = {
    action: 'restore',
    label: 'Show last restore',
    reopen: true,
    operationId: 'res-2',
  };
  const ended = (overrides: Partial<OmOperation> = {}) =>
    op({
      id: 'res-2',
      kind: 'restore.run',
      status: 'succeeded',
      started_at: '2026-12-21T10:01:00Z',
      ...overrides,
    });

  it('shows the last restore that began, also beside other work', () => {
    const older = ended({ id: 'res-1' });
    const cancelled = ended({
      id: 'res-3',
      status: 'cancelled',
      started_at: null,
    });
    for (const status of ['succeeded', 'abandoned'] as const) {
      expect(
        pbmActionsOf(summary(installed('applied')), [
          cancelled,
          ended({ status }),
          older,
        ])
      ).toEqual([BACK_UP, CONFIGURE, UNINSTALL, LAST]);
    }
    expect(
      pbmActionsOf(summary(installed('applied')), [
        op({ kind: 'backup.run' }),
        ended(),
      ])
    ).toEqual([expect.objectContaining({ label: 'Show backup' }), LAST]);
    expect(
      pbmActionsOf(summary(installed('applied')), [
        op({ kind: 'restore.check' }),
        ended(),
      ])
    ).toEqual([expect.objectContaining({ label: 'Show restore check' }), LAST]);
  });

  it('does not offer the open restore a second time', () => {
    const labels = pbmActionsOf(summary(installed('applied')), [
      ended({ status: 'failed' }),
      ended({ id: 'res-1' }),
    ]).map(({ label }) => label);
    expect(labels).toEqual(['Show restore']);
  });

  it('ignores another cluster operations', () => {
    expect(
      pbmActionsOf(summary(), [
        op({ cluster_id: 'cluster-2' }),
        ended({ cluster_id: 'cluster-2' }),
      ])
    ).toEqual([INSTALL]);
  });
});

describe('PbmActions', () => {
  const open = (props: Partial<OmPbmSummary> = {}) =>
    render(
      <RowDialogHost>
        <PbmActions summary={summary(props)} clusterName="rs-prod" />
      </RowDialogHost>
    );

  it('opens the install dialog from the menu', () => {
    open();
    fireEvent.click(
      screen.getByRole('button', { name: 'Backup actions for rs-prod' })
    );
    fireEvent.click(screen.getByRole('menuitem', { name: 'Install PBM' }));
    expect(screen.getByText('install dialog')).toBeInTheDocument();
  });

  it('shows the last restore while other work holds the cluster', () => {
    operations.current = [
      op({ kind: 'release' }),
      op({
        id: 'res-1',
        kind: 'restore.run',
        status: 'succeeded',
        started_at: '2026-12-21T10:01:00Z',
      }),
    ];
    open(installed('applied'));
    fireEvent.click(
      screen.getByRole('button', { name: 'Backup actions for rs-prod' })
    );
    expect(
      screen.getByRole('menuitem', { name: 'Uninstall PBM' })
    ).toHaveAttribute('aria-disabled', 'true');
    expect(
      screen.getByRole('menuitem', { name: 'Show last restore' })
    ).not.toHaveAttribute('aria-disabled');
  });

  it('shows a running install in its dialog', () => {
    operations.current = [op({ status: 'running' })];
    open();
    fireEvent.click(
      screen.getByRole('button', { name: 'Backup actions for rs-prod' })
    );
    expect(
      screen.queryByRole('menuitem', { name: 'Resume PBM install' })
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('menuitem', { name: 'Show PBM install' }));
    expect(screen.getByText('install dialog (reopened)')).toBeInTheDocument();
  });

  it('reopens a failed install in its dialog to resume it', () => {
    operations.current = [op({ status: 'failed' })];
    open();
    fireEvent.click(
      screen.getByRole('button', { name: 'Backup actions for rs-prod' })
    );
    fireEvent.click(
      screen.getByRole('menuitem', { name: 'Resume PBM install' })
    );
    expect(screen.getByText('install dialog (reopened)')).toBeInTheDocument();
  });

  it('opens the uninstall dialog where PMM installed the agent', () => {
    open({
      state: 'not_configured',
      installed_by_operations: true,
      backup_owner: 'operations',
    });
    fireEvent.click(
      screen.getByRole('button', { name: 'Backup actions for rs-prod' })
    );
    fireEvent.click(screen.getByRole('menuitem', { name: 'Uninstall PBM' }));
    expect(screen.getByText('uninstall dialog')).toBeInTheDocument();
  });

  it('offers both actions in the menu after an unfinished install', () => {
    open({ state: 'not_configured', installed_by_operations: true });
    fireEvent.click(
      screen.getByRole('button', { name: 'Backup actions for rs-prod' })
    );
    expect(
      screen.getAllByRole('menuitem').map((item) => item.textContent)
    ).toEqual(['Install PBM', 'Uninstall PBM']);
  });

  it('disables the action while another operation holds the cluster', () => {
    operations.current = [op({ kind: 'release', status: 'running' })];
    open();
    fireEvent.click(
      screen.getByRole('button', { name: 'Backup actions for rs-prod' })
    );
    expect(
      screen.getByRole('menuitem', { name: 'Install PBM' })
    ).toHaveAttribute('aria-disabled', 'true');
  });

  it('opens the configure dialog from the menu', () => {
    open(installed('pending_apply'));
    fireEvent.click(
      screen.getByRole('button', { name: 'Backup actions for rs-prod' })
    );
    fireEvent.click(screen.getByRole('menuitem', { name: 'Configure PBM' }));
    expect(screen.getByText('configure dialog')).toBeInTheDocument();
  });

  it('opens the backup dialog, or says why no backup can start', () => {
    open(installed('applied'));
    const menu = () =>
      fireEvent.click(
        screen.getByRole('button', { name: 'Backup actions for rs-prod' })
      );
    menu();
    fireEvent.click(screen.getByRole('menuitem', { name: 'Back up now' }));
    expect(screen.getByText('backup dialog')).toBeInTheDocument();
    cleanup();

    settings.current = [{ key: 'backup.enabled', value: false }];
    open(installed('applied'));
    menu();
    const item = screen.getByRole('menuitem', { name: 'Back up now' });
    expect(item).toHaveAttribute('aria-disabled', 'true');
    expect(item.parentElement).toHaveAccessibleName(/not enabled/);
  });

  it.each([
    ['backup.run', 'Resume backup', 'backup dialog (op-1)'],
    ['backup.delete', 'Resume backup delete', 'delete dialog (op-1)'],
  ])('reopens a failed %s by its id', (kind, label, dialog) => {
    operations.current = [op({ kind, status: 'failed' })];
    open(installed('applied'));
    fireEvent.click(
      screen.getByRole('button', { name: 'Backup actions for rs-prod' })
    );
    fireEvent.click(screen.getByRole('menuitem', { name: label }));
    expect(screen.getByText(dialog)).toBeInTheDocument();
  });

  it('reopens a failed configure by its id', () => {
    operations.current = [
      op({ id: 'op-cfg', kind: 'pbm.configure', status: 'failed' }),
    ];
    open(installed('pending_apply'));
    fireEvent.click(
      screen.getByRole('button', { name: 'Backup actions for rs-prod' })
    );
    fireEvent.click(
      screen.getByRole('menuitem', { name: 'Resume PBM configuration' })
    );
    expect(screen.getByText('configure dialog (op-cfg)')).toBeInTheDocument();
  });

  it('shows no menu to a reader who cannot act', () => {
    asReadOnlyReader();
    open();
    expect(
      screen.queryByRole('button', { name: /Backup actions/ })
    ).not.toBeInTheDocument();
  });

  it.each([
    ['a viewer or editor', asReadOnlyReader],
    ['an admin who cannot change settings', asAdminWhoCannotMutate],
  ])('offers %s no Configure PBM', (_who, as) => {
    as();
    open(installed('pending_apply'));
    expect(
      screen.queryByRole('button', { name: /Backup actions/ })
    ).not.toBeInTheDocument();
    expect(screen.queryByText('Configure PBM')).toBeNull();
  });

  it('shows no menu when the cluster offers no action', () => {
    open({ state: 'read' });
    expect(
      screen.queryByRole('button', { name: /Backup actions/ })
    ).not.toBeInTheDocument();
  });
});

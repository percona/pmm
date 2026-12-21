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
import { PbmActions, pbmActionsOf } from '../src/components/PbmActions';
import type { OmOperation, OmPbmSummary } from '../src/types';
import { asReadOnlyReader } from './auth';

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
});

afterEach(() => {
  vi.clearAllMocks();
});

const INSTALL = { action: 'install', label: 'Install PBM', reopen: false };
const UNINSTALL = {
  action: 'uninstall',
  label: 'Uninstall PBM',
  reopen: false,
};

describe('pbmActionsOf', () => {
  it('offers Install where no backup agent runs', () => {
    expect(pbmActionsOf(summary(), [])).toEqual([INSTALL]);
  });

  it('offers only Uninstall once PMM installed the agent', () => {
    expect(
      pbmActionsOf(
        summary({
          state: 'not_configured',
          installed_by_operations: true,
          backup_owner: 'operations',
        }),
        [op({ status: 'succeeded' })]
      )
    ).toEqual([UNINSTALL]);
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

  it('ignores another cluster operations', () => {
    expect(pbmActionsOf(summary(), [op({ cluster_id: 'cluster-2' })])).toEqual([
      INSTALL,
    ]);
  });
});

describe('PbmActions', () => {
  const open = (props: Partial<OmPbmSummary> = {}) =>
    render(<PbmActions summary={summary(props)} clusterName="rs-prod" />);

  it('opens the install dialog from the menu', () => {
    open();
    fireEvent.click(
      screen.getByRole('button', { name: 'Backup actions for rs-prod' })
    );
    fireEvent.click(screen.getByRole('menuitem', { name: 'Install PBM' }));
    expect(screen.getByText('install dialog')).toBeInTheDocument();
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

  it('shows no menu to a reader who cannot act', () => {
    asReadOnlyReader();
    open();
    expect(
      screen.queryByRole('button', { name: /Backup actions/ })
    ).not.toBeInTheDocument();
  });

  it('shows no menu when the cluster offers no action', () => {
    open({ state: 'read' });
    expect(
      screen.queryByRole('button', { name: /Backup actions/ })
    ).not.toBeInTheDocument();
  });
});

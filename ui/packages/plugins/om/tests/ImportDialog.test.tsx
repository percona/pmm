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
import { ImportDialog } from '../src/components/ImportDialog';
import type { OmGetOperationResponse, OmImportReport } from '../src/types';

const {
  useTriggerImport,
  useOmOperation,
  useImportReport,
  useRevealImportCommand,
  useConfirmOperation,
  useCancelOperation,
  useResumeOperation,
  useAbandonOperation,
  useOmProjects,
  useRefreshAfterOperation,
} = vi.hoisted(() => ({
  useTriggerImport: vi.fn(),
  useOmOperation: vi.fn(),
  useImportReport: vi.fn(),
  useRevealImportCommand: vi.fn(),
  useConfirmOperation: vi.fn(),
  useCancelOperation: vi.fn(),
  useResumeOperation: vi.fn(),
  useAbandonOperation: vi.fn(),
  useOmProjects: vi.fn(),
  useRefreshAfterOperation: vi.fn(),
}));

vi.mock('../src/operationHooks', async () => ({
  ...(await vi.importActual<typeof import('../src/operationHooks')>(
    '../src/operationHooks'
  )),
  useTriggerImport,
  useOmOperation,
  useImportReport,
  useRevealImportCommand,
  useConfirmOperation,
  useCancelOperation,
  useResumeOperation,
  useAbandonOperation,
  useOmProjects,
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
    kind: 'import',
    kind_version: 1,
    cluster_id: null,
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

const report = (overrides: Partial<OmImportReport> = {}): OmImportReport => ({
  operation_id: 'op-1',
  replica_set_name: 'rs-prod',
  route: 'admin_creds',
  origin: 'imported',
  ready: true,
  members: [
    {
      member_id: 'm0',
      host: 'node00',
      rs_member_id: 0,
      is_arbiter: false,
      monitored: true,
    },
    {
      member_id: 'm1',
      host: 'arb',
      rs_member_id: 1,
      is_arbiter: true,
      monitored: false,
    },
  ],
  ...overrides,
});

// Mirror the real hook: no operation until an id is set, so the credentials step and the review step
// never both render.
const withOperation = (data: OmGetOperationResponse) =>
  useOmOperation.mockImplementation((operationId: string | null) =>
    operationId ? { data } : { data: undefined }
  );

beforeEach(() => {
  triggerMutate.mockImplementation((_body, opts) =>
    opts?.onSuccess?.({ operation_id: 'op-1' })
  );
  useTriggerImport.mockReturnValue({
    mutate: triggerMutate,
    isPending: false,
    isError: false,
    error: null,
  });
  withOperation(operation());
  useImportReport.mockReturnValue({ data: report() });
  useRevealImportCommand.mockReturnValue({ data: undefined });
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
  useOmProjects.mockReturnValue({ data: [] });
});

afterEach(() => {
  vi.clearAllMocks();
});

const onClose = vi.fn();

const open = () =>
  render(
    <ImportDialog
      seedServiceId="svc-1"
      replicaSetName="rs-prod"
      onClose={onClose}
    />
  );

const fillAndStart = () => {
  fireEvent.change(screen.getByLabelText(/Administrator username/i), {
    target: { value: 'opadmin' },
  });
  fireEvent.change(screen.getByLabelText(/Administrator password/i), {
    target: { value: 'secret' },
  });
  fireEvent.click(screen.getByRole('button', { name: /Start import/i }));
};

describe('ImportDialog', () => {
  it('disables Start until an administrator credential is supplied', () => {
    open();
    expect(
      screen.getByRole('button', { name: /Start import/i })
    ).toBeDisabled();
    fireEvent.change(screen.getByLabelText(/Administrator username/i), {
      target: { value: 'opadmin' },
    });
    expect(
      screen.getByRole('button', { name: /Start import/i })
    ).toBeDisabled();
    fireEvent.change(screen.getByLabelText(/Administrator password/i), {
      target: { value: 'secret' },
    });
    expect(screen.getByRole('button', { name: /Start import/i })).toBeEnabled();
  });

  it('triggers the import with the seed and the credential', () => {
    open();
    fillAndStart();
    expect(triggerMutate).toHaveBeenCalledWith(
      {
        seed_service_id: 'svc-1',
        admin_username: 'opadmin',
        admin_password: 'secret',
        auth_source: 'admin',
      },
      expect.anything()
    );
  });

  it('renders the discovered members and confirms with the version and no phrase', () => {
    open();
    fillAndStart();
    expect(screen.getByText('node00')).toBeInTheDocument();
    expect(screen.getByText('arb')).toBeInTheDocument();
    expect(screen.getByText('Arbiter')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /^Import$/i }));
    expect(confirmMutate).toHaveBeenCalledWith({
      operationId: 'op-1',
      version: 4,
    });
  });

  it('shows the scan while the import is still checking', () => {
    withOperation(operation({ status: 'checking' }));
    open();
    fillAndStart();
    expect(screen.getByText(/Scanning the replica set/i)).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /^Import$/i })
    ).not.toBeInTheDocument();
  });

  it('reports the replica set is managed on success', () => {
    withOperation(operation({ status: 'succeeded' }));
    open();
    fillAndStart();
    expect(screen.getByText(/now a managed cluster/i)).toBeInTheDocument();
  });

  it('cancels an operation still awaiting confirmation when dismissed', () => {
    open();
    fillAndStart();
    fireEvent.click(screen.getByRole('button', { name: /^Cancel$/i }));
    expect(cancelMutate).toHaveBeenCalledWith(
      { operationId: 'op-1', version: 4 },
      expect.anything()
    );
  });

  it('places the import in the default project when the projects API is present', () => {
    useOmProjects.mockReturnValue({
      data: [
        { id: 'p-default', name: 'Default', is_default: true },
        { id: 'p-prod', name: 'Production' },
      ],
    });
    open();
    expect(screen.getByRole('combobox')).toBeInTheDocument();
    fillAndStart();
    expect(triggerMutate).toHaveBeenCalledWith(
      expect.objectContaining({
        seed_service_id: 'svc-1',
        project_id: 'p-default',
      }),
      expect.anything()
    );
  });

  it('offers the show-a-command route with no credential', () => {
    open();
    fireEvent.click(
      screen.getByRole('button', { name: /Show a command to run/i })
    );
    expect(
      screen.getByRole('button', { name: /^Show command$/i })
    ).toBeEnabled();
    expect(
      screen.queryByLabelText(/Administrator username/i)
    ).not.toBeInTheDocument();
  });

  it('checks the agents before showing any command on the show-a-command route', () => {
    withOperation(operation({ status: 'checking' }));
    useImportReport.mockReturnValue({
      data: report({ route: 'show_command' }),
    });
    open();
    fireEvent.click(
      screen.getByRole('button', { name: /Show a command to run/i })
    );
    fireEvent.click(screen.getByRole('button', { name: /^Show command$/i }));
    expect(
      screen.getByText(/Checking the members' agents/i)
    ).toBeInTheDocument();
    expect(screen.queryByDisplayValue(/createUser/)).not.toBeInTheDocument();
  });

  it('shows the createUser command once verify_pending and verifies it ran', () => {
    withOperation(operation({ status: 'verify_pending' }));
    useImportReport.mockReturnValue({
      data: report({ route: 'show_command', ready: false }),
    });
    useRevealImportCommand.mockReturnValue({
      data: 'db.getSiblingDB("admin").createUser({user: "pmm_automation"})',
    });
    open();
    fireEvent.click(
      screen.getByRole('button', { name: /Show a command to run/i })
    );
    fireEvent.click(screen.getByRole('button', { name: /^Show command$/i }));
    expect(screen.getByDisplayValue(/createUser/)).toBeInTheDocument();
    expect(screen.getByText(/PMM verifies it ran/i)).toBeInTheDocument();
  });

  it('offers a removal command when a show-a-command import is cancelled', () => {
    withOperation(operation({ status: 'cancelled' }));
    useImportReport.mockReturnValue({
      data: report({
        route: 'show_command',
        ready: false,
        manual_removal_command:
          'db.getSiblingDB("admin").dropUser("pmm_automation")',
      }),
    });
    open();
    fireEvent.click(
      screen.getByRole('button', { name: /Show a command to run/i })
    );
    fireEvent.click(screen.getByRole('button', { name: /^Show command$/i }));
    expect(screen.getByDisplayValue(/dropUser/)).toBeInTheDocument();
    expect(
      screen.getByText(/left a database user behind/i)
    ).toBeInTheDocument();
  });

  const blockedReport = () =>
    report({
      ready: false,
      members: [
        {
          member_id: 'm0',
          host: 'node00',
          rs_member_id: 0,
          is_arbiter: false,
          monitored: true,
          node_id: 'node-1',
          agent_elevation: 'AGENT_ELEVATION_NONE',
          agent_user: 'mongod',
        },
        {
          member_id: 'm1',
          host: 'arb',
          rs_member_id: 1,
          is_arbiter: true,
          monitored: false,
        },
      ],
    });

  it('shows the sudoers fix for a member whose agent cannot elevate, not the generic failure', () => {
    withOperation(
      operation({ status: 'failed', error_code: 'agent_cannot_elevate' })
    );
    useImportReport.mockReturnValue({ data: blockedReport() });
    open();
    fillAndStart();
    expect(screen.getByText('node00')).toBeInTheDocument();
    expect(
      screen.getByDisplayValue(/mongod ALL=\(root\) NOPASSWD: ALL/)
    ).toBeInTheDocument();
    expect(screen.queryByText(/did not finish/i)).not.toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: /Re-check and retry/i })
    ).toBeEnabled();
  });

  it('points to the Nodes page when the blocked member cannot be named', () => {
    withOperation(
      operation({ status: 'failed', error_code: 'agent_cannot_elevate' })
    );
    useImportReport.mockReturnValue({
      data: report({
        ready: false,
        members: [
          {
            member_id: 'm0',
            host: 'node00',
            rs_member_id: 0,
            is_arbiter: false,
            monitored: true,
            node_id: 'node-1',
            agent_elevation: 'AGENT_ELEVATION_UNSPECIFIED',
          },
        ],
      }),
    });
    open();
    fillAndStart();
    expect(
      screen.getByText(/Open the member on the Nodes page/i)
    ).toBeInTheDocument();
    expect(screen.queryByText(/sudo access below/i)).not.toBeInTheDocument();
    expect(screen.queryByDisplayValue(/NOPASSWD: ALL/)).not.toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: /Re-check and retry/i })
    ).toBeEnabled();
  });

  it('resumes the blocked operation on re-check, fenced by its version', () => {
    withOperation(
      operation({ status: 'failed', error_code: 'agent_cannot_elevate' })
    );
    useImportReport.mockReturnValue({ data: blockedReport() });
    open();
    fillAndStart();
    triggerMutate.mockClear();
    fireEvent.click(
      screen.getByRole('button', { name: /Re-check and retry/i })
    );
    expect(resumeMutate).toHaveBeenCalledWith(
      { operationId: 'op-1', version: 4 },
      expect.objectContaining({ onError: expect.any(Function) })
    );
    expect(triggerMutate).not.toHaveBeenCalled();
  });

  it('holds a re-checking progress state so the wizard does not invite repeated clicks', () => {
    withOperation(
      operation({ status: 'failed', error_code: 'agent_cannot_elevate' })
    );
    useImportReport.mockReturnValue({ data: blockedReport() });
    open();
    fillAndStart();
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

  it('offers Resume and Abandon on a generic failed import', () => {
    withOperation(
      operation({ status: 'failed', error_code: 'operation_timed_out' })
    );
    open();
    fillAndStart();
    expect(
      screen.getByText(/did not finish[\s\S]*Resume/i)
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Re-check and retry/i })
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /^Resume$/i }));
    expect(resumeMutate).toHaveBeenCalledWith({
      operationId: 'op-1',
      version: 4,
    });
  });

  it('abandons a failed import only after a confirmation click', () => {
    withOperation(
      operation({ status: 'failed', error_code: 'operation_timed_out' })
    );
    open();
    fillAndStart();
    fireEvent.click(screen.getByRole('button', { name: /^Abandon$/i }));
    expect(abandonMutate).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: /Confirm abandon/i }));
    expect(abandonMutate).toHaveBeenCalledWith({
      operationId: 'op-1',
      version: 4,
    });
  });
});

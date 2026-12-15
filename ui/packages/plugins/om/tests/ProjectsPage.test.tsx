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

import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { ProjectsPage } from '../src/ProjectsPage';
import { asReadOnlyReader } from './auth';
import type { OmProject } from '../src/types';

const {
  useOmProjects,
  useCreateProject,
  useRenameProject,
  useDeleteProject,
  enqueueSnackbar,
} = vi.hoisted(() => ({
  enqueueSnackbar: vi.fn(),
  useOmProjects: vi.fn(),
  useCreateProject: vi.fn(),
  useRenameProject: vi.fn(),
  useDeleteProject: vi.fn(),
}));

vi.mock('notistack', () => ({ enqueueSnackbar }));
vi.mock('../src/projectHooks', () => ({
  useOmProjects,
  useCreateProject,
  useRenameProject,
  useDeleteProject,
}));

const PROJECTS: OmProject[] = [
  { id: 'p-default', name: 'Default', is_default: true, cluster_count: 2 },
  { id: 'p-prod', name: 'Production', is_default: false, cluster_count: 1 },
  { id: 'p-staging', name: 'Staging', is_default: false, cluster_count: 0 },
];

const idle = { mutate: vi.fn(), isPending: false };

/** The mutate most tests want: run the success callback so the dialog closes. */
const succeeding = () =>
  vi.fn((_vars: unknown, options?: { onSuccess?: () => void }) =>
    options?.onSuccess?.()
  );

describe('ProjectsPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useOmProjects.mockReturnValue({
      data: PROJECTS,
      isPending: false,
      isError: false,
    });
    useCreateProject.mockReturnValue(idle);
    useRenameProject.mockReturnValue(idle);
    useDeleteProject.mockReturnValue(idle);
  });

  it('lists projects with their live cluster count', () => {
    render(<ProjectsPage />, { wrapper: MemoryRouter });
    const defaultRow = screen.getByRole('row', { name: /Default/ });
    expect(within(defaultRow).getByText('2')).toBeInTheDocument();
    expect(screen.getByRole('row', { name: /Production/ })).toBeInTheDocument();
    expect(
      within(screen.getByRole('row', { name: /Staging/ })).getByText('0')
    ).toBeInTheDocument();
  });

  it('never offers Delete for the Default project, but does for others', () => {
    render(<ProjectsPage />, { wrapper: MemoryRouter });
    const defaultRow = screen.getByRole('row', { name: /Default/ });
    expect(
      within(defaultRow).queryByRole('button', { name: 'Delete' })
    ).toBeNull();
    expect(
      within(defaultRow).getByRole('button', { name: 'Rename' })
    ).toBeInTheDocument();
    expect(
      within(screen.getByRole('row', { name: /Production/ })).getByRole(
        'button',
        { name: 'Delete' }
      )
    ).toBeInTheDocument();
  });

  it('creates a project by name', () => {
    const mutate = succeeding();
    useCreateProject.mockReturnValue({ ...idle, mutate });
    render(<ProjectsPage />, { wrapper: MemoryRouter });

    fireEvent.click(screen.getByRole('button', { name: 'New project' }));
    const dialog = screen.getByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText('Name'), {
      target: { value: 'Analytics' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create' }));

    expect(mutate).toHaveBeenCalledWith('Analytics', expect.anything());
    expect(enqueueSnackbar).toHaveBeenCalledWith(
      'Project "Analytics" created',
      {
        variant: 'success',
      }
    );
  });

  it('renames a project from its current name', () => {
    const mutate = succeeding();
    useRenameProject.mockReturnValue({ ...idle, mutate });
    render(<ProjectsPage />, { wrapper: MemoryRouter });

    fireEvent.click(
      within(screen.getByRole('row', { name: /Production/ })).getByRole(
        'button',
        { name: 'Rename' }
      )
    );
    const dialog = screen.getByRole('dialog');
    const field = within(dialog).getByLabelText('Name');
    expect(field).toHaveValue('Production');
    fireEvent.change(field, { target: { value: 'Prod' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));

    expect(mutate).toHaveBeenCalledWith(
      { id: 'p-prod', name: 'Prod' },
      expect.anything()
    );
  });

  it('deletes an empty project after confirmation', () => {
    const mutate = succeeding();
    useDeleteProject.mockReturnValue({ ...idle, mutate });
    render(<ProjectsPage />, { wrapper: MemoryRouter });

    fireEvent.click(
      within(screen.getByRole('row', { name: /Staging/ })).getByRole('button', {
        name: 'Delete',
      })
    );
    const dialog = screen.getByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));

    expect(mutate).toHaveBeenCalledWith('p-staging', expect.anything());
    expect(enqueueSnackbar).toHaveBeenCalledWith('Project "Staging" deleted', {
      variant: 'success',
    });
  });

  it("surfaces the backend's refusal when a delete is rejected", () => {
    const mutate = vi.fn(
      (_id: unknown, options?: { onError?: (error: Error) => void }) =>
        options?.onError?.(new Error('project still has live clusters'))
    );
    useDeleteProject.mockReturnValue({ ...idle, mutate });
    render(<ProjectsPage />, { wrapper: MemoryRouter });

    fireEvent.click(
      within(screen.getByRole('row', { name: /Production/ })).getByRole(
        'button',
        { name: 'Delete' }
      )
    );
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete' })
    );

    expect(enqueueSnackbar).toHaveBeenCalledWith(
      'project still has live clusters',
      { variant: 'error' }
    );
  });

  it('shows no write controls to a read-only reader', () => {
    asReadOnlyReader();
    render(<ProjectsPage />, { wrapper: MemoryRouter });

    expect(screen.queryByRole('button', { name: 'New project' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Rename' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull();
    expect(screen.getByRole('row', { name: /Production/ })).toBeInTheDocument();
  });
});

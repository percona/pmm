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

/**
 * The projects API, served by pmm-managed at `/v1/om/projects`.
 *
 * A project groups managed clusters that can share configuration. This is the
 * management surface: the live projects with their live cluster counts, and the
 * create, rename and delete writes. Every write invalidates the list so the table
 * re-reads what actually took effect rather than what it asked for.
 *
 * The Default project and an empty-only delete are the backend's invariants, not this
 * file's: the list carries `is_default` and the live `cluster_count` so the view can
 * offer the right controls, and the backend refuses the rest with a message the caller
 * surfaces.
 */

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request, retryTransientRequestErrors } from './api';
import type { OmProject } from './types';

const PROJECTS_KEY = ['om', 'projects'] as const;

/**
 * The live projects, each with its live cluster count.
 *
 * Retries a transient failure, unlike the import wizard's own project read: this is the
 * management view, where an empty list is a real state and an error is worth showing,
 * not a reason to fall back to the default project.
 */
export function useOmProjects() {
  return useQuery<OmProject[]>({
    queryKey: PROJECTS_KEY,
    queryFn: async () => {
      const { projects } = await request<{ projects?: OmProject[] }>(
        '/projects'
      );
      return projects ?? [];
    },
    retry: retryTransientRequestErrors,
  });
}

/** Create a project by name; the backend gives it the default settings. */
export function useCreateProject() {
  const queryClient = useQueryClient();
  return useMutation<OmProject, Error, string>({
    mutationFn: async (name) => {
      const { project } = await request<{ project: OmProject }>('/projects', {
        method: 'POST',
        body: JSON.stringify({ name }),
      });
      return project;
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: PROJECTS_KEY });
    },
  });
}

/** Rename a project. Default is renamable; the backend still refuses to delete it. */
export function useRenameProject() {
  const queryClient = useQueryClient();
  return useMutation<OmProject, Error, { id: string; name: string }>({
    mutationFn: async ({ id, name }) => {
      const { project } = await request<{ project: OmProject }>(
        `/projects/${encodeURIComponent(id)}`,
        { method: 'PUT', body: JSON.stringify({ name }) }
      );
      return project;
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: PROJECTS_KEY });
    },
  });
}

/**
 * Delete a project.
 *
 * The backend enforces the invariants: it refuses the Default project, and refuses one
 * that still has live clusters (`removed_at IS NULL`). Either refusal arrives as the
 * rejection's message, which the caller shows; this hook only clears the list on a
 * delete that landed.
 */
export function useDeleteProject() {
  const queryClient = useQueryClient();
  return useMutation<void, Error, string>({
    mutationFn: (id) =>
      request<void>(`/projects/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: PROJECTS_KEY });
    },
  });
}

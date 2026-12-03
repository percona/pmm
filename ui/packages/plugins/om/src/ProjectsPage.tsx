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

import { useState } from 'react';
import {
  Box,
  Button,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogContentText,
  DialogTitle,
  Paper,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Typography,
} from '@mui/material';
import { enqueueSnackbar } from 'notistack';
import { useAuth } from '@pmm-extensions/api';
import { OmError } from './components/OmError';
import { OmHeader } from './components/OmHeader';
import {
  useCreateProject,
  useDeleteProject,
  useOmProjects,
  useRenameProject,
} from './projectHooks';
import type { OmProject } from './types';

/**
 * Manage the projects a managed cluster can belong to: list them with their live
 * cluster counts, and create, rename or delete one.
 *
 * Deliberately minimal -- a dev/testing surface for the projects backend, not a polished
 * product page. The backend owns the invariants: Default is renamable but never
 * deletable, and a project with live clusters cannot be deleted. The view offers Delete
 * only for a non-default project and shows whatever reason the backend gives when it
 * refuses, so the rule lives in one place.
 *
 * A reader who may not mutate still sees the list and the counts; only the Create,
 * Rename and Delete controls are gated on `canMutate`, and the backend gates the writes
 * themselves regardless of what the UI shows.
 */
export const ProjectsPage = () => {
  const { canMutate } = useAuth();
  const projects = useOmProjects();
  const createProject = useCreateProject();
  const renameProject = useRenameProject();
  const deleteProject = useDeleteProject();
  const actionError =
    createProject.error ?? renameProject.error ?? deleteProject.error;

  const [createOpen, setCreateOpen] = useState(false);
  const [createName, setCreateName] = useState('');
  const [renameTarget, setRenameTarget] = useState<OmProject | null>(null);
  const [renameName, setRenameName] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<OmProject | null>(null);

  const submitCreate = () => {
    const name = createName.trim();
    if (!name) {
      return;
    }
    createProject.mutate(name, {
      onSuccess: () => {
        setCreateOpen(false);
        setCreateName('');
        enqueueSnackbar(`Project "${name}" created`, { variant: 'success' });
      },
      onError: (error) => enqueueSnackbar(error.message, { variant: 'error' }),
    });
  };

  const submitRename = () => {
    const name = renameName.trim();
    if (!renameTarget || !name || name === renameTarget.name) {
      return;
    }
    const id = renameTarget.id;
    renameProject.mutate(
      { id, name },
      {
        onSuccess: () => {
          setRenameTarget(null);
          enqueueSnackbar(`Renamed to "${name}"`, { variant: 'success' });
        },
        onError: (error) =>
          enqueueSnackbar(error.message, { variant: 'error' }),
      }
    );
  };

  const confirmDelete = () => {
    if (!deleteTarget) {
      return;
    }
    const name = deleteTarget.name;
    deleteProject.mutate(deleteTarget.id, {
      onSuccess: () => {
        setDeleteTarget(null);
        enqueueSnackbar(`Project "${name}" deleted`, { variant: 'success' });
      },
      onError: (error) => {
        setDeleteTarget(null);
        enqueueSnackbar(error.message, { variant: 'error' });
      },
    });
  };

  return (
    <Box>
      <OmHeader
        title="Projects"
        subtitle={
          <Typography variant="body2" color="text.secondary">
            Group managed clusters that share configuration. Every cluster
            belongs to one project, starting with Default.
          </Typography>
        }
        actions={
          canMutate ? (
            <Button
              variant="contained"
              onClick={() => {
                setCreateName('');
                setCreateOpen(true);
              }}
            >
              New project
            </Button>
          ) : undefined
        }
      />

      {actionError && (
        <OmError
          placement="action"
          title="Could not complete the action"
          messages={actionError.message}
        />
      )}

      <Box sx={{ mt: 3 }}>
        {projects.isPending ? (
          <Stack alignItems="center" sx={{ py: 6 }}>
            <CircularProgress />
          </Stack>
        ) : projects.isError ? (
          <OmError
            placement="load"
            title="Could not load projects"
            messages={projects.error.message}
          />
        ) : (
          <TableContainer component={Paper} variant="outlined">
            <Table>
              <TableHead>
                <TableRow>
                  <TableCell>Project</TableCell>
                  <TableCell align="right">Clusters</TableCell>
                  <TableCell align="right" />
                </TableRow>
              </TableHead>
              <TableBody>
                {projects.data.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={3}>
                      <Typography variant="body2" color="text.secondary">
                        No projects.
                      </Typography>
                    </TableCell>
                  </TableRow>
                ) : (
                  projects.data.map((project) => (
                    <TableRow key={project.id}>
                      <TableCell>
                        <Stack direction="row" spacing={1} alignItems="center">
                          <span>{project.name}</span>
                          {project.is_default && (
                            <Chip label="Default" size="small" />
                          )}
                        </Stack>
                      </TableCell>
                      <TableCell align="right">
                        {project.cluster_count}
                      </TableCell>
                      <TableCell align="right">
                        {canMutate && (
                          <Stack
                            direction="row"
                            spacing={1}
                            justifyContent="flex-end"
                          >
                            <Button
                              size="small"
                              onClick={() => {
                                setRenameTarget(project);
                                setRenameName(project.name);
                              }}
                            >
                              Rename
                            </Button>
                            {!project.is_default && (
                              <Button
                                size="small"
                                color="error"
                                onClick={() => setDeleteTarget(project)}
                              >
                                Delete
                              </Button>
                            )}
                          </Stack>
                        )}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </TableContainer>
        )}
      </Box>

      <Dialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        fullWidth
        maxWidth="xs"
      >
        <DialogTitle>New project</DialogTitle>
        <DialogContent>
          <TextField
            label="Name"
            value={createName}
            onChange={(event) => setCreateName(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter') {
                submitCreate();
              }
            }}
            autoFocus
            fullWidth
            margin="dense"
          />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setCreateOpen(false)}>Cancel</Button>
          <Button
            variant="contained"
            onClick={submitCreate}
            disabled={!createName.trim() || createProject.isPending}
          >
            Create
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog
        open={renameTarget !== null}
        onClose={() => setRenameTarget(null)}
        fullWidth
        maxWidth="xs"
      >
        <DialogTitle>Rename project</DialogTitle>
        <DialogContent>
          <TextField
            label="Name"
            value={renameName}
            onChange={(event) => setRenameName(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter') {
                submitRename();
              }
            }}
            autoFocus
            fullWidth
            margin="dense"
          />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRenameTarget(null)}>Cancel</Button>
          <Button
            variant="contained"
            onClick={submitRename}
            disabled={
              !renameName.trim() ||
              renameName.trim() === renameTarget?.name ||
              renameProject.isPending
            }
          >
            Save
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog
        open={deleteTarget !== null}
        onClose={() => setDeleteTarget(null)}
      >
        <DialogTitle>Delete project</DialogTitle>
        <DialogContent>
          <DialogContentText>
            Delete the project <strong>{deleteTarget?.name}</strong>? A project
            can be deleted only once it has no clusters.
          </DialogContentText>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setDeleteTarget(null)}>Cancel</Button>
          <Button
            variant="contained"
            color="error"
            onClick={confirmDelete}
            disabled={deleteProject.isPending}
          >
            Delete
          </Button>
        </DialogActions>
      </Dialog>
    </Box>
  );
};

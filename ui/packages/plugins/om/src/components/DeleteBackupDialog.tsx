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
  Alert,
  Button,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Stack,
  Typography,
} from '@mui/material';
import {
  BackupOperationActions,
  BackupOperationView,
  useBackupOperation,
} from './BackupOperation';
import { OmError } from './OmError';
import { useClusterBackups, useDeleteBackup } from '../backupHooks';
import { writeErrorText } from '../settingsHooks';
import { isFoundBackup, takenByText } from '../backups';
import { formatBytes } from '../format';
import type { OmBackup } from '../types';

const FOUND_TEXT =
  'PMM did not take this backup. It may belong to another cluster: PMM cannot see every storage that clusters share. Delete it only if you know whose it is.';

const DeleteBackupConfirm = ({ backup }: { backup: OmBackup }) => {
  const found = isFoundBackup(backup);
  return (
    <Stack sx={{ gap: 1.5 }}>
      <Typography variant="body2">
        Delete backup <strong>{backup.name}</strong>? PBM removes it from the
        storage. It cannot be undone.
      </Typography>
      <Stack sx={{ gap: 0.5 }}>
        <Typography variant="body2">
          Size: {formatBytes(backup.size_bytes) || 'not known'}
        </Typography>
        <Typography variant="body2">
          Taken by:{' '}
          {found ? 'not PMM, found in the storage' : takenByText(backup)}
        </Typography>
      </Stack>
      {found && (
        <Alert severity="warning" data-testid="om-backup-found-warning">
          {FOUND_TEXT}
        </Alert>
      )}
    </Stack>
  );
};

/** The dialog that deletes a backup from its storage once confirmed, or shows the delete given, and follows it to its end. */
export const DeleteBackupDialog = ({
  clusterId,
  clusterName,
  backup: given = null,
  operationId: openId = null,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  /** The backup to delete; a delete shown by its operation alone finds it in the cluster's list. */
  backup?: OmBackup | null;
  operationId?: string | null;
  onClose: () => void;
}) => {
  const [operationId, setOperationId] = useState<string | null>(openId);
  const [backup, setBackup] = useState(given);
  const listed = useClusterBackups(clusterId, null, { enabled: !backup });
  const found = backup
    ? null
    : listed.data?.backups?.find(
        (item) => item.open_operation_id === operationId
      );
  // Kept, as a deleted backup leaves the list.
  if (found) {
    setBackup(found);
  }
  const followed = useBackupOperation(operationId);
  const trigger = useDeleteBackup();
  const name = backup ? `Backup ${backup.name}` : 'The backup';

  const onDelete = () => {
    if (backup) {
      trigger.mutate(backup.backup_id, {
        onSuccess: (response) => setOperationId(response.operation_id),
      });
    }
  };

  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>Delete a backup of {clusterName ?? 'cluster'}</DialogTitle>
      <DialogContent dividers>
        <Stack sx={{ gap: 1.5 }}>
          {operationId && backup && (
            <Typography variant="body2">
              Backup <strong>{backup.name}</strong>
            </Typography>
          )}
          {operationId ? (
            <BackupOperationView
              followed={followed}
              clusterId={clusterId}
              runningNote="You can close this dialog, and PMM goes on with the delete."
              succeededText={`${name} is deleted.`}
              cancelledText={`${name} was not deleted.`}
              abandonedText="The operation is abandoned. If PBM still lists the backup, you can delete it again."
            />
          ) : (
            backup && <DeleteBackupConfirm backup={backup} />
          )}
          {!operationId && trigger.isError && (
            <OmError
              placement="item"
              title="Could not delete the backup"
              messages={writeErrorText(
                trigger.error,
                'PMM did not answer, so it is not known whether the delete started.'
              )}
            />
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Close</Button>
        {operationId ? (
          <BackupOperationActions
            followed={followed}
            cancelLabel="Cancel delete"
            onClose={onClose}
          />
        ) : (
          <Button
            variant="contained"
            color="error"
            disabled={!backup || trigger.isPending}
            onClick={onDelete}
            startIcon={
              trigger.isPending ? (
                <CircularProgress size={16} color="inherit" />
              ) : undefined
            }
          >
            {trigger.isPending ? 'Starting…' : 'Delete backup'}
          </Button>
        )}
      </DialogActions>
    </Dialog>
  );
};

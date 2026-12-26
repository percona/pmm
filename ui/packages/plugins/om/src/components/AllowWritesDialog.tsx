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

import { useEffect, useRef, useState } from 'react';
import {
  Alert,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  LinearProgress,
  Stack,
  Typography,
} from '@mui/material';
import { OmError } from './OmError';
import { PbmFailureCause } from './PbmNotices';
import { PbmProgress } from './PbmProgress';
import { useOperationActions } from '../operationActions';
import {
  isOperationProgressing,
  isOperationTerminal,
  useCancelOperation,
  useConfirmOperation,
  useOmOperation,
} from '../operationHooks';
import { useRefreshPbmAfterOperation } from '../pbmHooks';
import { RESTORE_KEYS, useAllowWrites } from '../restoreHooks';

/** Lifts PMM's write block of a cluster; closing it before that is confirmed cancels it, as it holds up other work. */
export const AllowWritesDialog = ({
  clusterId,
  clusterName,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  onClose: () => void;
}) => {
  const trigger = useAllowWrites();
  const [operationId, setOperationId] = useState<string | null>(null);
  const read = useOmOperation(operationId, { pollAwaiting: true });
  const operation = read.data?.operation;
  useRefreshPbmAfterOperation(operation, RESTORE_KEYS);
  const confirm = useConfirmOperation();
  const cancel = useCancelOperation();
  const { act, refused } = useOperationActions(operation);
  const [leaving, setLeaving] = useState(false);
  const left = useRef(false);

  const start = () => {
    setOperationId(null);
    trigger.mutate(clusterId, {
      onSuccess: (response) => setOperationId(response.operation_id),
    });
  };
  useEffect(() => {
    // Strict mode mounts twice, and a mutation sent by the first mount never answers the second.
    const timer = setTimeout(start);
    return () => clearTimeout(timer);
    // The lift is asked for once for each opening of the dialog.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const awaiting = operation?.status === 'awaiting_confirmation';
  const confirmed =
    confirm.variables?.version === operation?.version &&
    (confirm.isPending || confirm.isSuccess);
  const unread =
    trigger.isPending ||
    (trigger.isSuccess && !operation && !read.isError) ||
    operation?.status === 'checking';

  // The lift is known only once its trigger has answered and it was read.
  useEffect(() => {
    if (!leaving || unread || left.current) {
      return;
    }
    left.current = true;
    if (operation && awaiting && !confirmed) {
      cancel.mutate({ operationId: operation.id, version: operation.version });
    }
    onClose();
  }, [leaving, unread, operation, awaiting, confirmed, cancel, onClose]);

  const failed =
    !!operation && isOperationTerminal(operation) && !awaiting
      ? !['succeeded', 'cancelled'].includes(operation.status)
      : false;
  const working =
    !!operation && !awaiting && isOperationProgressing(operation) && !unread;

  return (
    <Dialog open onClose={() => setLeaving(true)} maxWidth="sm" fullWidth>
      <DialogTitle>Allow writes on {clusterName ?? 'cluster'}</DialogTitle>
      <DialogContent dividers>
        <Stack sx={{ gap: 2 }}>
          {(unread || trigger.isIdle) && (
            <LinearProgress aria-label="Reading the write block" />
          )}
          {trigger.isError && (
            <OmError
              placement="item"
              title="Could not allow writes"
              messages={trigger.error.message}
            />
          )}
          {read.isError && (
            <OmError
              placement="item"
              title="Could not read the operation"
              messages={read.error.message}
            />
          )}
          {awaiting && (
            <>
              <Typography variant="body2">
                Applications can write again. This does not repair the data.
              </Typography>
              {trigger.data?.restore_may_be_writing && (
                <Alert severity="warning">
                  The restore may still be writing. Applications would write
                  into it.
                </Alert>
              )}
            </>
          )}
          {working && operation && (
            <PbmProgress
              clusterId={clusterId}
              operation={operation}
              steps={read.data?.steps ?? []}
            />
          )}
          {operation?.status === 'succeeded' && (
            <Alert severity="success">PMM allowed writes again.</Alert>
          )}
          {operation?.status === 'cancelled' && !leaving && (
            <Alert severity="info">
              It was cancelled. Nothing was changed.
            </Alert>
          )}
          {failed && operation && (
            <Alert severity="warning" data-testid="om-allow-writes-failed">
              PMM could not allow writes again.
              <PbmFailureCause operation={operation} />
            </Alert>
          )}
          {refused && (
            <OmError
              placement="item"
              title={`Could not ${refused.verb} it`}
              messages={refused.message}
            />
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button disabled={leaving} onClick={() => setLeaving(true)}>
          Close
        </Button>
        {(trigger.isError || failed || operation?.status === 'cancelled') && (
          <Button disabled={leaving} onClick={start}>
            Try again
          </Button>
        )}
        {awaiting && (
          <Button
            variant="contained"
            disabled={leaving || confirmed}
            onClick={() =>
              act('confirm', confirm, {
                onRefused: () => void read.refetch(),
              })
            }
          >
            Allow writes
          </Button>
        )}
      </DialogActions>
    </Dialog>
  );
};

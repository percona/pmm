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
  useOmOperations,
} from '../operationHooks';
import { useRefreshPbmAfterOperation } from '../pbmHooks';
import { RESTORE_KEYS, useAllowWrites } from '../restoreHooks';
import { RESTART_AGENTS } from '../restores';
import type { OmOperationStatus } from '../types';

/** The statuses in which a lift has done nothing yet and can be cancelled. */
const CANCELLABLE: readonly OmOperationStatus[] = [
  'checking',
  'awaiting_confirmation',
];

/** Lifts PMM's write block of a cluster; closing it unconfirmed cancels a lift that it asked for itself, as that holds up other work. */
export const AllowWritesDialog = ({
  clusterId,
  clusterName,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  onClose: () => void;
}) => {
  const operations = useOmOperations();
  const trigger = useAllowWrites();
  const [asked, setAsked] = useState<{
    id: string;
    own: boolean;
    /** Whether the open operations were read before, which tell whose lift it is. */
    known: boolean;
  } | null>(null);
  const read = useOmOperation(asked?.id ?? null, { pollAwaiting: true });
  const operation = read.data?.operation;
  useRefreshPbmAfterOperation(operation, RESTORE_KEYS);
  const confirm = useConfirmOperation();
  const cancel = useCancelOperation();
  const { act, refused } = useOperationActions(operation);
  // Closing waits for the answer of the server, to cancel what was asked for.
  const [leaving, setLeaving] = useState<'close' | 'cancel' | null>(null);
  const left = useRef(false);
  const cancelledAt = useRef<number | null>(null);

  const start = async () => {
    setAsked(null);
    trigger.reset();
    // The server returns an open lift as if it were new, so look for one first.
    const known = await operations.refetch();
    if (left.current) {
      return;
    }
    trigger.mutate(clusterId, {
      onSuccess: ({ operation_id: id }) =>
        setAsked({
          id,
          known: known.isSuccess,
          own: known.isSuccess && !known.data.some((op) => op.id === id),
        }),
    });
  };
  useEffect(() => {
    // Strict mode mounts twice, and a mutation sent by the first mount never answers the second.
    const timer = setTimeout(() => void start());
    return () => clearTimeout(timer);
    // The lift is asked for once for each opening of the dialog.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const awaiting = operation?.status === 'awaiting_confirmation';
  const confirmed =
    operation !== undefined &&
    confirm.variables?.operationId === operation.id &&
    confirm.variables.version === operation.version &&
    (confirm.isPending || confirm.isSuccess);
  const unread =
    trigger.isPending ||
    (trigger.isSuccess && !operation && !read.isError) ||
    operation?.status === 'checking';
  const cancels = asked !== null && (asked.own || leaving === 'cancel');

  useEffect(() => {
    if (!leaving || left.current || trigger.isPending) {
      return;
    }
    const leave = () => {
      if (!left.current) {
        left.current = true;
        onClose();
      }
    };
    if (!cancels) {
      leave();
      return;
    }
    if (!operation || cancelledAt.current === operation.version) {
      return;
    }
    if (confirmed || !CANCELLABLE.includes(operation.status)) {
      leave();
      return;
    }
    cancelledAt.current = operation.version;
    cancel.mutate(
      { operationId: operation.id, version: operation.version },
      { onSuccess: leave, onError: () => void read.refetch() }
    );
  }, [
    leaving,
    trigger.isPending,
    cancels,
    operation,
    confirmed,
    cancel,
    read,
    onClose,
  ]);

  const notCancelled =
    leaving !== null &&
    cancels &&
    !cancel.isPending &&
    !read.isFetching &&
    (operation ? cancel.isError : read.isError);
  const other = asked !== null && !asked.own;

  const failed =
    !!operation && isOperationTerminal(operation) && !awaiting
      ? !['succeeded', 'cancelled'].includes(operation.status)
      : false;
  const working =
    !!operation && !awaiting && isOperationProgressing(operation) && !unread;

  return (
    <Dialog open onClose={() => setLeaving('close')} maxWidth="sm" fullWidth>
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
          {notCancelled && (
            <OmError
              placement="load"
              title="PMM could not cancel it"
              messages="It may still wait for a confirmation. It ends by itself when nobody confirms it."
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
              {other && (
                <Alert severity="info">
                  {asked.known
                    ? 'Somebody already asked for this.'
                    : 'PMM does not know who asked for this.'}{' '}
                  Closing this leaves it waiting for a confirmation.
                </Alert>
              )}
              <Typography variant="body2">
                Applications can write again. This does not repair the data.
              </Typography>
              {trigger.data?.restore_may_be_writing && (
                <Alert severity="warning">
                  The restore may still be writing. Applications would write
                  into it. {RESTART_AGENTS}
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
        {notCancelled ? (
          <>
            <Button onClick={onClose}>Close anyway</Button>
            <Button
              onClick={() => {
                cancelledAt.current = null;
                cancel.reset();
                void read.refetch();
              }}
            >
              Try again
            </Button>
          </>
        ) : (
          <Button
            disabled={leaving !== null}
            onClick={() => setLeaving('close')}
          >
            Close
          </Button>
        )}
        {awaiting && other && (
          <Button
            disabled={leaving !== null || confirmed}
            onClick={() => setLeaving('cancel')}
          >
            Cancel it
          </Button>
        )}
        {!leaving &&
          (trigger.isError || failed || operation?.status === 'cancelled') && (
            <Button onClick={() => void start()}>Try again</Button>
          )}
        {awaiting && (
          <Button
            variant="contained"
            disabled={leaving !== null || confirmed}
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

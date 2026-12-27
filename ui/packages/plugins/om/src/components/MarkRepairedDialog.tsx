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
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Stack,
  Typography,
} from '@mui/material';
import { ConfirmPhraseField } from './ConfirmPhraseField';
import { OmError } from './OmError';
import { useMarkRepaired } from '../restoreHooks';
import { WRITE_BLOCK_EFFECT } from '../restores';

/** Takes an admin's word that a partly restored cluster was repaired in another way. */
export const MarkRepairedDialog = ({
  clusterId,
  clusterName,
  phrase,
  writesBlocked,
  mayStillRun,
  onAllowWrites,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  phrase: string;
  writesBlocked: boolean;
  /** Whether a restore is known to have been abandoned while it could still run; false says only that it is not known. */
  mayStillRun: boolean;
  onAllowWrites: () => void;
  onClose: () => void;
}) => {
  // The phrase is gone from the summary once the cluster is marked.
  const [wanted] = useState(phrase);
  const [typed, setTyped] = useState('');
  const mark = useMarkRepaired();
  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>Mark {clusterName ?? 'cluster'} as repaired</DialogTitle>
      <DialogContent dividers>
        {mark.isSuccess ? (
          <Stack sx={{ gap: 2 }}>
            <Alert severity="success">
              The cluster is marked as repaired. Backups are allowed again.
            </Alert>
            {writesBlocked && (
              <Alert severity="warning">
                PMM's write block is still on: {WRITE_BLOCK_EFFECT}
              </Alert>
            )}
          </Stack>
        ) : (
          <Stack sx={{ gap: 2 }}>
            <Alert severity="warning">
              Use this only when you repaired the data in another way. PMM does
              not check it. Backups are allowed again.
            </Alert>
            {mayStillRun ? (
              <Alert severity="warning" data-testid="om-repair-restart-agents">
                A restore was abandoned while it could still run. First restart
                pbm-agent on every member that holds data.
              </Alert>
            ) : (
              <Typography
                variant="body2"
                data-testid="om-repair-restart-agents"
              >
                If a restore was abandoned while it could still run, first
                restart pbm-agent on every member that holds data.
              </Typography>
            )}
            <ConfirmPhraseField
              phrase={wanted}
              value={typed}
              onChange={setTyped}
            />
            {mark.isError && (
              <OmError
                placement="item"
                title="Could not mark the cluster as repaired"
                messages={mark.error.message}
              />
            )}
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Close</Button>
        {mark.isSuccess
          ? writesBlocked && (
              <Button variant="contained" onClick={onAllowWrites}>
                Allow writes
              </Button>
            )
          : wanted && (
              <Button
                variant="contained"
                color="error"
                disabled={typed !== wanted || mark.isPending}
                onClick={() => mark.mutate({ clusterId, confirmPhrase: typed })}
              >
                Mark as repaired
              </Button>
            )}
      </DialogActions>
    </Dialog>
  );
};

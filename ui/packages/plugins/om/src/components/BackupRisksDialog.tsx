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
import { DbNameList } from './DbText';
import { OmError } from './OmError';
import { useBackupRisks } from '../restoreHooks';
import type { OmBackup, OmBackupRisks } from '../types';

const RiskBlock = ({
  known,
  names,
  testId,
  found,
  none,
  unknown,
}: {
  known: boolean;
  names: string[] | null | undefined;
  testId: string;
  found: React.ReactNode;
  none: string;
  unknown: string;
}) => {
  if (!known) {
    return (
      <Alert severity="warning" data-testid={testId}>
        {unknown}
      </Alert>
    );
  }
  return names?.length ? (
    <Alert severity="warning" data-testid={testId}>
      {found}
      <DbNameList names={names} />
    </Alert>
  ) : (
    <Typography variant="body2" data-testid={testId}>
      {none}
    </Typography>
  );
};

/** What a backup may lack and what can stop its restore, each on its own, as one says nothing of the other. */
export const BackupRisks = ({ risks }: { risks: OmBackupRisks }) => (
  <Stack sx={{ gap: 1.5 }}>
    <RiskBlock
      testId="om-risk-may-lack"
      known={risks.namespaces_at_risk_known}
      names={risks.namespaces_at_risk}
      found="The backup may lack data of these collections. They were renamed while it ran."
      none="No collection was renamed in a way that can lose data."
      unknown="PMM could not tell whether the backup lacks data of renamed collections."
    />
    <RiskBlock
      testId="om-risk-may-stop"
      known={risks.restore_may_stop_known}
      names={risks.restore_may_stop}
      found={
        <>
          These collections can stop the restore{' '}
          <strong>after the current data is deleted</strong>. Choose another
          backup.
        </>
      }
      none="PMM found no collection that can stop the restore."
      unknown="PMM could not tell whether a renamed or dropped collection can stop the restore after the current data is deleted."
    />
  </Stack>
);

/** The dialog that names the collections that make a backup doubtful, for an admin. */
export const BackupRisksDialog = ({
  backup,
  onClose,
}: {
  backup: OmBackup;
  onClose: () => void;
}) => {
  const risks = useBackupRisks(backup.backup_id);
  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>Collections at risk in backup {backup.name}</DialogTitle>
      <DialogContent dividers>
        {risks.isPending && (
          <Stack alignItems="center" sx={{ py: 3 }}>
            <CircularProgress aria-label="Reading the collections at risk" />
          </Stack>
        )}
        {risks.isError && (
          <OmError
            placement="load"
            title="Could not read the collections at risk"
            messages={risks.error.message}
            action={
              <Button
                color="inherit"
                size="small"
                onClick={() => void risks.refetch()}
              >
                Try again
              </Button>
            }
          />
        )}
        {risks.data && <BackupRisks risks={risks.data} />}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  );
};

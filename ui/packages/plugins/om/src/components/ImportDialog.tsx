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
 */

import { useState } from 'react';
import {
  Alert,
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  LinearProgress,
  Stack,
  TextField,
  Typography,
} from '@mui/material';
import { OmError } from './OmError';
import {
  isOperationBusy,
  useCancelOperation,
  useConfirmOperation,
  useImportReport,
  useOmOperation,
  useTriggerImport,
} from '../operationHooks';
import type { OmImportReportMember } from '../types';

/** One discovered member: host, its replica-set id, and whether it is an arbiter or monitored. */
const MemberRow = ({ member }: { member: OmImportReportMember }) => (
  <Box sx={{ border: 1, borderColor: 'divider', borderRadius: 1, p: 1.5 }}>
    <Stack
      direction="row"
      justifyContent="space-between"
      alignItems="center"
      spacing={1}
    >
      <Typography variant="subtitle2">{member.host}</Typography>
      <Stack direction="row" spacing={0.5}>
        {member.is_arbiter && (
          <Chip size="small" variant="outlined" label="Arbiter" />
        )}
        <Chip
          size="small"
          color={member.monitored ? 'success' : 'default'}
          variant="outlined"
          label={member.monitored ? 'Monitored' : 'Not monitored'}
        />
      </Stack>
    </Stack>
  </Box>
);

/**
 * The wizard that imports a monitored replica set as a managed cluster.
 *
 * It follows the import lifecycle: the operator supplies an administrator credential, which triggers
 * the operation to `checking`; PMM scans the replica set from the seed and reports what it found; the
 * operator reviews the members and confirms (no typed phrase - import restarts no member and changes no
 * data); then the dialog watches PMM create its automation user to a result. The credential is sent only
 * to trigger the import and is never read back. Dismissing before the run cancels the operation so it
 * does not hold the seed. This first cut covers the administrator-credential route; the show-a-command
 * route and the project picker follow.
 */
export const ImportDialog = ({
  seedServiceId,
  replicaSetName,
  onClose,
}: {
  seedServiceId: string;
  replicaSetName: string | null;
  onClose: () => void;
}) => {
  const trigger = useTriggerImport();
  const [operationId, setOperationId] = useState<string | null>(null);
  const [adminUsername, setAdminUsername] = useState('');
  const [adminPassword, setAdminPassword] = useState('');
  const [authSource, setAuthSource] = useState('admin');

  const { data: opData } = useOmOperation(operationId);
  const operation = opData?.operation;
  const confirm = useConfirmOperation();
  const cancel = useCancelOperation();

  const status = operation?.status;
  const beforeTrigger = operationId === null;
  const awaiting = status === 'awaiting_confirmation';
  const running =
    status === 'running' || status === 'queued' || status === 'cancelling';
  const terminal =
    status === 'succeeded' ||
    status === 'failed' ||
    status === 'cancelled' ||
    status === 'rolled_back' ||
    status === 'abandoned';
  const scanning = !beforeTrigger && !awaiting && !running && !terminal;

  const reportEnabled =
    status === 'checking' || status === 'awaiting_confirmation';
  const { data: report } = useImportReport(
    operationId,
    reportEnabled,
    operation?.version
  );

  const onStart = () => {
    trigger.mutate(
      {
        seed_service_id: seedServiceId,
        admin_username: adminUsername,
        admin_password: adminPassword,
        auth_source: authSource.trim() || undefined,
      },
      { onSuccess: (response) => setOperationId(response.operation_id) }
    );
  };

  const onConfirm = () => {
    if (!operation) {
      return;
    }
    confirm.mutate({ operationId: operation.id, version: operation.version });
  };

  const dismiss = () => {
    // Cancel an operation still holding the seed before it runs, so a dismissed trigger does not
    // block the next attempt; never cancel a running import or one already settled.
    if (operation && isOperationBusy(operation) && !running) {
      cancel.mutate(
        { operationId: operation.id, version: operation.version },
        { onSettled: onClose }
      );
      return;
    }
    onClose();
  };

  const canStart =
    adminUsername.trim() !== '' && adminPassword !== '' && !trigger.isPending;
  const busy = confirm.isPending || cancel.isPending;
  const title = `Import ${replicaSetName ?? 'replica set'}`;

  return (
    <Dialog open onClose={dismiss} maxWidth="sm" fullWidth>
      <DialogTitle>{title}</DialogTitle>
      <DialogContent dividers>
        {trigger.isError && (
          <OmError
            placement="item"
            title="Could not start the import"
            messages={trigger.error.message}
          />
        )}

        {terminal && (
          <Alert
            severity={
              status === 'succeeded'
                ? 'success'
                : status === 'failed'
                  ? 'error'
                  : 'info'
            }
          >
            {status === 'succeeded'
              ? `${replicaSetName ?? 'The replica set'} is now a managed cluster.`
              : status === 'failed'
                ? 'The import did not finish. Review it in Automations and resume or abandon it.'
                : `The import is ${status?.replace('_', ' ')}.`}
          </Alert>
        )}

        {running && (
          <Stack spacing={1}>
            <Typography variant="body2">
              Creating the automation user…
            </Typography>
            <LinearProgress />
          </Stack>
        )}

        {scanning && (
          <Stack spacing={1}>
            <Typography variant="body2">Scanning the replica set…</Typography>
            <LinearProgress />
          </Stack>
        )}

        {beforeTrigger && (
          <Stack spacing={2}>
            <Typography variant="body2">
              PMM adopts <strong>{replicaSetName ?? 'this replica set'}</strong>{' '}
              as a managed cluster. It restarts no member and changes no data.
              Supply an administrator PMM uses to create its automation user.
            </Typography>
            <TextField
              label="Administrator username"
              size="small"
              fullWidth
              autoComplete="off"
              value={adminUsername}
              onChange={(event) => setAdminUsername(event.target.value)}
            />
            <TextField
              label="Administrator password"
              size="small"
              fullWidth
              type="password"
              autoComplete="off"
              value={adminPassword}
              onChange={(event) => setAdminPassword(event.target.value)}
            />
            <TextField
              label="Authentication database"
              size="small"
              fullWidth
              autoComplete="off"
              value={authSource}
              onChange={(event) => setAuthSource(event.target.value)}
            />
          </Stack>
        )}

        {awaiting && (
          <Stack spacing={2}>
            <Typography variant="body2">
              PMM found this replica set. Review the members, then import it.
            </Typography>
            {report && report.members.length > 0 && (
              <Stack spacing={1}>
                {report.members.map((member) => (
                  <MemberRow key={member.member_id} member={member} />
                ))}
              </Stack>
            )}
            <Alert severity="info">
              PMM creates its automation user on the primary. No member is
              restarted and no data is changed.
            </Alert>
            {confirm.isError && (
              <OmError
                placement="item"
                title="Could not confirm"
                messages={confirm.error.message}
              />
            )}
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={dismiss} disabled={busy}>
          {terminal ? 'Close' : 'Cancel'}
        </Button>
        {beforeTrigger && (
          <Button variant="contained" disabled={!canStart} onClick={onStart}>
            Start import
          </Button>
        )}
        {awaiting && (
          <Button variant="contained" disabled={busy} onClick={onConfirm}>
            Import
          </Button>
        )}
      </DialogActions>
    </Dialog>
  );
};

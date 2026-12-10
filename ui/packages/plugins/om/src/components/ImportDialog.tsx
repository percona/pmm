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

import { useEffect, useState } from 'react';
import {
  Alert,
  Box,
  Button,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  IconButton,
  InputAdornment,
  InputLabel,
  LinearProgress,
  MenuItem,
  Select,
  Stack,
  TextField,
  ToggleButton,
  ToggleButtonGroup,
  Typography,
} from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import { useCopyToClipboard } from '@pmm-extensions/framework';
import { OmError } from './OmError';
import {
  isOperationBusy,
  useAbandonOperation,
  useCancelOperation,
  useConfirmOperation,
  useImportReport,
  useOmOperation,
  useRefreshAfterOperation,
  useOmProjects,
  useResumeOperation,
  useTriggerImport,
} from '../operationHooks';
import type { OmImportReportMember, OmTriggerImportRequest } from '../types';
import { ElevationFix, needsElevationFix } from './ElevationFix';

type ImportRoute = 'admin_creds' | 'show_command';

/** The op error codes the elevation gate fails an import with; each blames a member's pmm-agent. */
const ELEVATION_ERROR_CODES = [
  'agent_cannot_elevate',
  'agent_sudo_limited',
  'agent_no_new_privileges',
];

/** A member whose measured elevation cannot manage it, so the import stays blocked until it is fixed. */
const needsElevation = (member: OmImportReportMember) =>
  !member.is_arbiter && needsElevationFix(member.agent_elevation);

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
 * It follows the import lifecycle on either credential route. With administrator credentials PMM creates
 * its automation user itself; with show-a-command PMM generates the user's password, shows the mongosh
 * createUser command for the operator to run, and verifies it ran before the import can be confirmed. The
 * operator reviews the discovered members and confirms (no typed phrase - import restarts no member and
 * changes no data); then the dialog watches the import to a result. When the import is blocked because a
 * member's pmm-agent cannot become root, the dialog shows the sudoers drop-in to run and a re-check that
 * re-probes the host and retries. Credentials and the shown command are sent or returned once and never
 * read back. Dismissing before the run cancels the operation so it does not hold the seed.
 */
export const ImportDialog = ({
  seedServiceId,
  replicaSetName,
  initialProjectId,
  onClose,
}: {
  seedServiceId: string;
  replicaSetName: string | null;
  /** Pre-selected project, from the fleet's active project; the default wins when unset. */
  initialProjectId?: string;
  onClose: () => void;
}) => {
  const trigger = useTriggerImport();
  const resume = useResumeOperation();
  const abandon = useAbandonOperation();
  const [operationId, setOperationId] = useState<string | null>(null);
  const [route, setRoute] = useState<ImportRoute>('admin_creds');
  const [command, setCommand] = useState<string | null>(null);
  const [adminUsername, setAdminUsername] = useState('');
  const [adminPassword, setAdminPassword] = useState('');
  const [authSource, setAuthSource] = useState('admin');
  const [projectId, setProjectId] = useState('');
  const [recheckBase, setRecheckBase] = useState<number | null>(null);
  const [confirmingAbandon, setConfirmingAbandon] = useState(false);
  const clipboard = useCopyToClipboard();
  const projects = useOmProjects();

  // Pre-select the active project if one was passed, else the default, once the list loads;
  // an empty id means the backend's default, so the wizard still works when the list is empty.
  useEffect(() => {
    const list = projects.data;
    if (projectId === '' && list && list.length > 0) {
      const seeded = initialProjectId
        ? list.find((project) => project.id === initialProjectId)
        : undefined;
      setProjectId(
        (seeded ?? list.find((project) => project.is_default) ?? list[0]).id
      );
    }
  }, [projects.data, projectId, initialProjectId]);

  const { data: opData } = useOmOperation(operationId);
  const operation = opData?.operation;
  useRefreshAfterOperation(operation);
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

  const elevationBlocked =
    status === 'failed' &&
    ELEVATION_ERROR_CODES.includes(operation?.error_code ?? '');

  // A re-check runs a resume then a slow member scan; hold one progress state across both so the wizard
  // never flashes back mid-scan and invites repeated clicks, which only restart the scan and stale the confirm.
  const rechecking = recheckBase !== null;
  useEffect(() => {
    if (recheckBase === null || !operation) {
      return;
    }
    const settled =
      awaiting ||
      running ||
      (terminal && (status !== 'failed' || operation.version > recheckBase));
    if (settled) {
      setRecheckBase(null);
    }
  }, [awaiting, running, terminal, status, operation, recheckBase]);

  const reportEnabled =
    status === 'checking' ||
    status === 'awaiting_confirmation' ||
    elevationBlocked;
  const { data: report } = useImportReport(
    operationId,
    reportEnabled,
    operation?.version
  );
  const blockedMembers = report?.members.filter(needsElevation) ?? [];

  const startImport = (body: OmTriggerImportRequest) => {
    trigger.mutate(body, {
      onSuccess: (response) => {
        setCommand(response.show_command ?? null);
        setOperationId(response.operation_id);
      },
    });
  };

  const onStart = () => {
    const base = {
      seed_service_id: seedServiceId,
      project_id: projectId || undefined,
    };
    const body =
      route === 'show_command'
        ? base
        : {
            ...base,
            admin_username: adminUsername,
            admin_password: adminPassword,
            auth_source: authSource.trim() || undefined,
          };
    startImport(body);
  };

  // Resume the blocked import so it re-enters checking and its scan re-measures the members' elevation;
  // a member that can now elevate lets the attempt leave checking for confirmation.
  const onRecheck = () => {
    if (!operation) {
      return;
    }
    setRecheckBase(operation.version);
    resume.mutate(
      { operationId: operation.id, version: operation.version },
      { onError: () => setRecheckBase(null) }
    );
  };

  const onConfirm = () => {
    if (!operation) {
      return;
    }
    confirm.mutate({ operationId: operation.id, version: operation.version });
  };

  // Resume a failed import that is not blocked on elevation, so it re-enters checking and runs on.
  const onResume = () => {
    if (!operation) {
      return;
    }
    resume.mutate({ operationId: operation.id, version: operation.version });
  };

  // Abandon gives up a failed import, releasing the seed so a fresh import can be triggered.
  const onAbandon = () => {
    if (!operation) {
      return;
    }
    abandon.mutate({ operationId: operation.id, version: operation.version });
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
    !trigger.isPending &&
    (route === 'show_command' ||
      (adminUsername.trim() !== '' && adminPassword !== ''));
  const busy =
    confirm.isPending ||
    cancel.isPending ||
    resume.isPending ||
    abandon.isPending;
  const title = `Import ${replicaSetName ?? 'replica set'}`;
  const copyLabel = clipboard.copied ? 'Copied' : 'Copy command';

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

        {terminal && !elevationBlocked && (
          <Stack spacing={1.5}>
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
                  ? 'The import did not finish. Resume to retry it, or abandon it to free the replica set.'
                  : `The import is ${status?.replace('_', ' ')}.`}
            </Alert>
            {status === 'failed' && (resume.isError || abandon.isError) && (
              <OmError
                placement="item"
                title="Could not recover the import"
                messages={(resume.error ?? abandon.error)?.message ?? ''}
              />
            )}
          </Stack>
        )}

        {elevationBlocked && !rechecking && (
          <Stack spacing={1.5}>
            <Alert severity="warning">
              {blockedMembers.length > 0 ? (
                <>
                  Operations manages a member through its pmm-agent, and{' '}
                  {blockedMembers.length === 1 ? 'one member' : 'some members'}{' '}
                  run an agent that cannot become root. Grant it the sudo access
                  below, then re-check.
                </>
              ) : (
                <>
                  Operations manages a member through its pmm-agent, and one
                  runs an agent that cannot become root. Open the member on the
                  Nodes page to see what it needs, grant it, then re-check.
                </>
              )}
            </Alert>
            {blockedMembers.map((member) => (
              <ElevationFix
                key={member.member_id}
                host={member.host}
                user={member.agent_user}
                elevation={member.agent_elevation}
              />
            ))}
            {resume.isError && (
              <OmError
                placement="item"
                title="Could not retry the import"
                messages={resume.error.message}
              />
            )}
          </Stack>
        )}

        {command && (scanning || awaiting) && (
          <Stack spacing={1} sx={{ mb: 2 }}>
            <Typography variant="body2">
              Run this on the replica set's primary as an administrator, then
              PMM verifies it. It is shown only once.
            </Typography>
            <TextField
              value={command}
              multiline
              fullWidth
              size="small"
              slotProps={{
                htmlInput: {
                  readOnly: true,
                  sx: { fontFamily: 'monospace', fontSize: '0.8rem' },
                },
                input: {
                  endAdornment: (
                    <InputAdornment position="end">
                      <IconButton
                        edge="end"
                        size="small"
                        aria-label={copyLabel}
                        title={copyLabel}
                        onClick={() => void clipboard.copy(command)}
                      >
                        {clipboard.copied ? (
                          <CheckIcon color="success" />
                        ) : (
                          <ContentCopyIcon />
                        )}
                      </IconButton>
                    </InputAdornment>
                  ),
                },
              }}
            />
          </Stack>
        )}

        {running && (
          <Stack spacing={1}>
            <Typography variant="body2">Importing…</Typography>
            <LinearProgress />
          </Stack>
        )}

        {scanning && !rechecking && (
          <Stack spacing={1}>
            <Typography variant="body2">
              {route === 'show_command'
                ? 'Waiting for the command to run. PMM is verifying…'
                : 'Scanning the replica set…'}
            </Typography>
            <LinearProgress />
          </Stack>
        )}

        {rechecking && (
          <Stack spacing={1}>
            <Typography variant="body2">
              Re-checking the members&apos; agents. This can take up to a
              minute.
            </Typography>
            <LinearProgress />
          </Stack>
        )}

        {beforeTrigger && (
          <Stack spacing={2}>
            <Typography variant="body2">
              PMM adopts <strong>{replicaSetName ?? 'this replica set'}</strong>{' '}
              as a managed cluster. It restarts no member and changes no data.
            </Typography>
            <ToggleButtonGroup
              exclusive
              fullWidth
              size="small"
              value={route}
              onChange={(_event, next: ImportRoute | null) =>
                next && setRoute(next)
              }
            >
              <ToggleButton value="admin_creds">
                Use admin credentials
              </ToggleButton>
              <ToggleButton value="show_command">
                Show a command to run
              </ToggleButton>
            </ToggleButtonGroup>
            {route === 'admin_creds' ? (
              <>
                <Typography variant="body2">
                  Supply an administrator PMM uses to create its automation
                  user.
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
              </>
            ) : (
              <Typography variant="body2">
                PMM generates its automation user and shows you the mongosh
                createUser command to run on the database. PMM verifies you ran
                it before importing. No administrator credential is sent to PMM.
              </Typography>
            )}
            {projects.data && projects.data.length > 0 && (
              <FormControl size="small" fullWidth>
                <InputLabel id="om-import-project">Project</InputLabel>
                <Select
                  labelId="om-import-project"
                  label="Project"
                  value={projectId}
                  onChange={(event) => setProjectId(event.target.value)}
                >
                  {projects.data.map((project) => (
                    <MenuItem key={project.id} value={project.id}>
                      {project.name}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
            )}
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
              No member is restarted and no data is changed.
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
            {route === 'show_command' ? 'Show command' : 'Start import'}
          </Button>
        )}
        {awaiting && (
          <Button variant="contained" disabled={busy} onClick={onConfirm}>
            Import
          </Button>
        )}
        {(elevationBlocked || rechecking) && !awaiting && !running && (
          <Button
            variant="contained"
            disabled={rechecking || resume.isPending}
            onClick={onRecheck}
            startIcon={
              rechecking || resume.isPending ? (
                <CircularProgress size={16} color="inherit" />
              ) : undefined
            }
          >
            {rechecking || resume.isPending
              ? 'Re-checking…'
              : 'Re-check and retry'}
          </Button>
        )}
        {status === 'failed' && !elevationBlocked && !rechecking && (
          <Button
            variant="contained"
            disabled={busy}
            onClick={onResume}
            startIcon={
              resume.isPending ? (
                <CircularProgress size={16} color="inherit" />
              ) : undefined
            }
          >
            {resume.isPending ? 'Resuming…' : 'Resume'}
          </Button>
        )}
        {status === 'failed' &&
          !rechecking &&
          (confirmingAbandon ? (
            <Button
              variant="contained"
              color="error"
              disabled={busy}
              onClick={onAbandon}
            >
              {abandon.isPending ? 'Abandoning…' : 'Confirm abandon'}
            </Button>
          ) : (
            <Button
              color="error"
              disabled={busy}
              onClick={() => setConfirmingAbandon(true)}
            >
              Abandon
            </Button>
          ))}
      </DialogActions>
    </Dialog>
  );
};

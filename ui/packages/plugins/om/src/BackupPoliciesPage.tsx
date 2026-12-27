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

import { useMemo, useState } from 'react';
import {
  Box,
  Button,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Stack,
  Typography,
} from '@mui/material';
import { Table } from '@percona/peak-ui';
import type { MRT_ColumnDef } from 'material-react-table';
import { useAuth } from '@pmm-extensions/api';
import { BackupPolicyDialog } from './components/BackupPolicyDialog';
import { OmError } from './components/OmError';
import { OmHeader } from './components/OmHeader';
import { retentionText, scheduleText } from './backupPolicies';
import { useBackupPolicies, useDeleteBackupPolicy } from './backupPolicyHooks';
import { exactTime } from './format';
import { writeErrorText } from './settingsHooks';
import { useTableUrlState } from './useTableUrlState';
import type { OmBackupPolicy, OmBackupPolicyRule } from './types';

const RuleText = ({ rule }: { rule: OmBackupPolicyRule }) => {
  return (
    <Typography variant="body2">
      <strong>{rule.name}</strong>
      {rule.enabled ? '' : ' (off)'}: {scheduleText(rule)},{' '}
      {retentionText(rule)}
      {rule.next_due_at && <>. Next: {exactTime(rule.next_due_at)}</>}
    </Typography>
  );
};

const clusterNames = (policy: OmBackupPolicy): string =>
  (policy.clusters ?? []).map((cluster) => cluster.name).join(', ');

/** Asks before it deletes a policy, and shows why PMM refuses it while something still uses it. */
const DeletePolicyDialog = ({
  policy,
  onClose,
}: {
  policy: OmBackupPolicy;
  onClose: () => void;
}) => {
  const remove = useDeleteBackupPolicy();
  const names = clusterNames(policy);
  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>Delete backup policy {policy.name}</DialogTitle>
      <DialogContent dividers>
        <Stack sx={{ gap: 1.5 }}>
          <Typography variant="body2">
            {names
              ? `These managed clusters use the policy: ${names}. Choose another policy for them first.`
              : 'No managed cluster uses the policy. PMM still refuses the delete while a project, the global settings or a cluster that PMM does not manage names it.'}
          </Typography>
          <Typography variant="body2">
            The backups that its rules took stay until you delete them.
          </Typography>
          {remove.isError && (
            <OmError
              placement="item"
              title="Could not delete the backup policy"
              messages={writeErrorText(remove.error)}
            />
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button
          variant="contained"
          color="error"
          disabled={remove.isPending || names !== ''}
          onClick={() =>
            remove.mutate(policy.policy_id, { onSuccess: onClose })
          }
        >
          Delete policy
        </Button>
      </DialogActions>
    </Dialog>
  );
};

const COLUMNS: MRT_ColumnDef<OmBackupPolicy>[] = [
  {
    accessorKey: 'name',
    header: 'Policy',
    size: 200,
    Cell: ({ row: { original } }) => (
      <Stack>
        <span>{original.name}</span>
        {original.description && (
          <Typography variant="caption" color="text.secondary">
            {original.description}
          </Typography>
        )}
      </Stack>
    ),
  },
  {
    accessorFn: (policy) => (policy.enabled ? 'On' : 'Off'),
    id: 'enabled',
    header: 'State',
    size: 130,
    enableGlobalFilter: false,
    filterVariant: 'select',
    filterFn: 'equals',
    filterSelectOptions: ['On', 'Off'],
    Cell: ({ row: { original } }) => (
      <Chip
        size="small"
        variant="outlined"
        color={original.enabled ? 'success' : 'default'}
        label={original.enabled ? 'On' : 'Off'}
      />
    ),
  },
  {
    accessorFn: (policy) =>
      (policy.rules ?? []).map((rule) => rule.name).join(' '),
    id: 'rules',
    header: 'Rules',
    size: 420,
    enableSorting: false,
    enableColumnFilter: false,
    Cell: ({ row: { original } }) => (
      <Stack>
        {(original.rules ?? []).map((rule) => (
          <RuleText key={rule.rule_id} rule={rule} />
        ))}
      </Stack>
    ),
  },
  {
    accessorFn: clusterNames,
    id: 'clusters',
    header: 'Clusters',
    size: 200,
    enableColumnFilter: false,
    Cell: ({ row: { original } }) => clusterNames(original) || '-',
  },
];

/** The backup policies: every role reads them, an admin changes them. */
export const BackupPoliciesPage = () => {
  const { canMutate } = useAuth();
  const policies = useBackupPolicies();
  const tableState = useTableUrlState({ paramPrefix: 'policies' });
  const [editing, setEditing] = useState<{
    policy: OmBackupPolicy | null;
  } | null>(null);
  const [deleting, setDeleting] = useState<OmBackupPolicy | null>(null);
  const data = useMemo(() => policies.data ?? [], [policies.data]);

  return (
    <Box>
      <OmHeader
        title="Backup policies"
        subtitle={
          <Typography variant="body2" color="text.secondary">
            When PMM backs up managed clusters and how long it keeps the
            backups. Choose a cluster&apos;s policy in its backup schedule on
            the Fleet page.
          </Typography>
        }
        actions={
          canMutate ? (
            <Button
              variant="contained"
              onClick={() => setEditing({ policy: null })}
            >
              New policy
            </Button>
          ) : undefined
        }
      />
      <Box sx={{ mt: 3 }}>
        {policies.isPending ? (
          <Stack alignItems="center" sx={{ py: 6 }}>
            <CircularProgress aria-label="Reading the backup policies" />
          </Stack>
        ) : (
          <>
            {policies.isError && (
              <OmError
                placement="load"
                title="Could not load the backup policies"
                messages={policies.error.message}
              />
            )}
            {policies.data && (
              <Table<OmBackupPolicy>
                {...tableState}
                tableName="om-backup-policies"
                columns={COLUMNS}
                data={data}
                getRowId={(policy) => policy.policy_id}
                noDataMessage="No backup policies"
                emptyFilterResultsMessage="No backup policy matches"
                enableRowActions={canMutate}
                displayColumnDefOptions={{ 'mrt-row-actions': { size: 170 } }}
                renderRowActions={({ row: { original } }) => (
                  <Stack direction="row">
                    <Button
                      size="small"
                      aria-label={`Edit ${original.name}`}
                      onClick={() => setEditing({ policy: original })}
                    >
                      Edit
                    </Button>
                    <Button
                      size="small"
                      color="error"
                      aria-label={`Delete ${original.name}`}
                      onClick={() => setDeleting(original)}
                    >
                      Delete
                    </Button>
                  </Stack>
                )}
              />
            )}
          </>
        )}
      </Box>
      {editing && (
        <BackupPolicyDialog
          policy={editing.policy}
          onClose={() => setEditing(null)}
        />
      )}
      {deleting && (
        <DeletePolicyDialog
          policy={deleting}
          onClose={() => setDeleting(null)}
        />
      )}
    </Box>
  );
};

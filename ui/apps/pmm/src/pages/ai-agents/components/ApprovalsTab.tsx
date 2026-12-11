import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip, Table, type MRT_ColumnDef } from '@percona/peak-ui';
import { useUser } from 'contexts/user';
import { useApprovals, useDecideApproval } from 'hooks/api/useAiGovernance';
import { useTableUrlState } from 'hooks/utils/useTableUrlState';
import { enqueueSnackbar } from 'notistack';
import { type FC, useMemo } from 'react';
import type { Approval, ApprovalDecision } from 'types/aiGovernance.types';
import { Messages } from '../AiAgentsPage.messages';
import {
  APPROVAL_STATUS_COLORS,
  formatTime,
  formatToolCall,
  governanceErrorMessage,
} from '../aiAgents.utils';
import { AdminOnly } from '../shared/components';
import { GovernanceErrorAlert } from './GovernanceErrorAlert';

export const ApprovalsTab: FC<{ agent?: string }> = ({ agent }) => {
  const { data, isLoading, error } = useApprovals();
  const { user } = useUser();
  const isAdmin = !!user?.isPMMAdmin;
  const approvals = (data ?? []).filter((a) => !agent || a.agent === agent);
  const { mutate, isPending } = useDecideApproval();
  const { tableProps } = useTableUrlState({ paramPrefix: 'approvals' });

  const columns = useMemo<MRT_ColumnDef<Approval>[]>(() => {
    const decide = (id: number, decision: ApprovalDecision) =>
      mutate(
        { id, decision },
        {
          onSuccess: (approval) =>
            enqueueSnackbar(Messages.approvals.decided(id, approval.status), {
              variant: 'success',
            }),
          onError: (e) =>
            enqueueSnackbar(governanceErrorMessage(e), { variant: 'error' }),
        }
      );

    return [
      {
        accessorKey: 'id',
        header: Messages.approvals.columns.id,
        size: 60,
        grow: false,
      },
      {
        accessorKey: 'agent',
        header: Messages.approvals.columns.agent,
        size: 150,
        grow: false,
      },
      {
        accessorKey: 'actingFor',
        header: Messages.approvals.columns.actingFor,
        size: 170,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Typography
            variant="body2"
            color={original.actingFor ? undefined : 'text.secondary'}
            sx={{ overflow: 'hidden', textOverflow: 'ellipsis' }}
            title={original.actingFor}
          >
            {original.actingFor || '—'}
          </Typography>
        ),
      },
      {
        id: 'request',
        accessorFn: ({ tool, args }) => formatToolCall(tool, args),
        header: Messages.approvals.columns.request,
        size: 360,
        // the only growing column; the SQL of a request needs the width
        grow: true,
        Cell: ({ cell }) => (
          <Box component="code" sx={{ wordBreak: 'break-word' }}>
            {cell.getValue<string>()}
          </Box>
        ),
      },
      {
        accessorKey: 'status',
        header: Messages.approvals.columns.status,
        filterVariant: 'select',
        filterSelectOptions: Object.keys(APPROVAL_STATUS_COLORS),
        filterFn: 'equals',
        enableGlobalFilter: false,
        size: 120,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Chip
            size="small"
            color={APPROVAL_STATUS_COLORS[original.status] ?? 'default'}
            label={original.status}
            data-testid={`ai-approval-status-${original.id}`}
          />
        ),
      },
      {
        accessorKey: 'createdAt',
        header: Messages.approvals.columns.createdAt,
        enableGlobalFilter: false,
        size: 170,
        grow: false,
        Cell: ({ row: { original } }) => formatTime(original.createdAt),
      },
      {
        id: 'result',
        accessorFn: ({ result }) => result ?? '',
        header: Messages.approvals.columns.result,
        size: 180,
        grow: false,
        Cell: ({ cell }) => (
          <Typography variant="body2" color="text.secondary">
            {cell.getValue<string>()}
          </Typography>
        ),
      },
      ...(isAdmin
        ? [
            {
              id: 'actions',
              header: Messages.approvals.columns.actions,
              size: 200,
              grow: false,
              enableSorting: false,
              enableColumnFilter: false,
              enableGlobalFilter: false,
              Cell: ({ row: { original } }) =>
                original.status === 'pending' && (
                  <Stack direction="row" sx={{ gap: 1 }}>
                    <Button
                      size="small"
                      variant="contained"
                      disabled={isPending}
                      onClick={() => decide(original.id, 'approve')}
                      data-testid={`ai-approval-approve-${original.id}`}
                    >
                      {Messages.approvals.approve}
                    </Button>
                    <Button
                      size="small"
                      variant="outlined"
                      color="error"
                      disabled={isPending}
                      onClick={() => decide(original.id, 'reject')}
                      data-testid={`ai-approval-reject-${original.id}`}
                    >
                      {Messages.approvals.reject}
                    </Button>
                  </Stack>
                ),
            } as MRT_ColumnDef<Approval>,
          ]
        : []),
    ];
  }, [mutate, isPending, isAdmin]);

  return (
    <Stack sx={{ gap: 2 }}>
      {error && <GovernanceErrorAlert error={error} />}
      {!isAdmin && <AdminOnly>{Messages.approvals.viewer}</AdminOnly>}
      <Table
        {...tableProps}
        state={{ ...tableProps.state, isLoading }}
        tableName="ai-agents-approvals"
        columns={columns}
        data={approvals}
        getRowId={({ id }) => String(id)}
        noDataMessage={Messages.approvals.empty}
        enableColumnActions={false}
      />
    </Stack>
  );
};

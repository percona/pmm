import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import {
  Chip,
  EmptyState,
  Table,
  Tooltip,
  type MRT_ColumnDef,
} from '@percona/peak-ui';
import { useUser } from 'contexts/user';
import { useApprovals, useDecideApproval } from 'hooks/api/useAiGovernance';
import { aiAgentUrl } from 'lib/constants';
import { enqueueSnackbar } from 'notistack';
import { type FC, useMemo } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import type { Approval, ApprovalDecision } from 'types/aiGovernance.types';
import { Messages } from '../AiAgentsPage.messages';
import {
  APPROVAL_STATUS_COLORS,
  describeApproval,
  governanceErrorMessage,
} from '../aiAgents.utils';
import {
  AdminOnly,
  breakableEmail,
  Mono,
  numberColumn,
} from '../shared/components';
import { formatCount, formatDateTime } from '../shared/format';
import { GovernanceErrorAlert } from './GovernanceErrorAlert';

const M = Messages.approvals;

const oneLine = {
  overflow: 'hidden',
  textOverflow: 'ellipsis',
  whiteSpace: 'nowrap',
} as const;

const KIND_COLOR = {
  write: 'warning',
  ddl: 'error',
  other: 'default',
} as const;

export const ApprovalsTab: FC<{ agent?: string }> = ({ agent }) => {
  const { data, isLoading, error } = useApprovals();
  const { mutate, isPending } = useDecideApproval();
  const { user } = useUser();
  const isAdmin = !!user?.isPMMAdmin;
  // Waiting requests first, then the newest.
  const approvals = useMemo(
    () =>
      (data ?? [])
        .filter((a) => !agent || a.agent === agent)
        .sort(
          (a, b) =>
            Number(b.status === 'pending') - Number(a.status === 'pending') ||
            b.createdAt - a.createdAt
        ),
    [data, agent]
  );

  const columns = useMemo<MRT_ColumnDef<Approval>[]>(() => {
    const decide = (id: number, decision: ApprovalDecision) =>
      mutate(
        { id, decision },
        {
          onSuccess: (approval) =>
            enqueueSnackbar(M.decided(id, M.status[approval.status]), {
              variant: 'success',
            }),
          onError: (e) =>
            enqueueSnackbar(governanceErrorMessage(e), { variant: 'error' }),
        }
      );

    return [
      {
        accessorKey: 'createdAt',
        header: M.columns.createdAt,
        size: 110,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Typography
            variant="body2"
            sx={{ whiteSpace: 'nowrap', fontVariantNumeric: 'tabular-nums' }}
          >
            {formatDateTime(original.createdAt * 1000)}
          </Typography>
        ),
      },
      {
        id: 'who',
        accessorFn: (a) => `${a.agent} ${a.actingFor}`,
        header: M.columns.agent,
        size: 180,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Box sx={{ minWidth: 0 }}>
            <Link
              component={RouterLink}
              to={aiAgentUrl(original.agent)}
              variant="body2"
              sx={{ fontWeight: 600, display: 'block', ...oneLine }}
            >
              {original.agent}
            </Link>
            <Typography
              variant="caption"
              sx={{ color: 'text.secondary', display: 'block' }}
              title={original.actingFor}
            >
              {original.actingFor
                ? breakableEmail(M.forUser(original.actingFor))
                : M.noUser}
            </Typography>
          </Box>
        ),
      },
      {
        id: 'request',
        accessorFn: (a) => a.tool,
        header: M.columns.request,
        size: 280,
        grow: true,
        Cell: ({ row: { original } }) => {
          const d = describeApproval(original);
          return (
            <Stack sx={{ minWidth: 0, gap: 0.25 }}>
              <Stack
                direction="row"
                sx={{ gap: 0.75, alignItems: 'center', minWidth: 0 }}
              >
                <Chip
                  size="small"
                  variant="outlined"
                  color={KIND_COLOR[d.kind]}
                  label={M.kind[d.kind]}
                  sx={{ flexShrink: 0 }}
                />
                <Typography
                  variant="caption"
                  sx={{ color: 'text.secondary', minWidth: 0, ...oneLine }}
                >
                  {[d.database, M.via(original.tool)]
                    .filter(Boolean)
                    .join(' · ')}
                </Typography>
              </Stack>
              <Typography
                variant="body2"
                data-testid={`ai-approval-reason-${original.id}`}
              >
                {d.reason}
              </Typography>
              {d.sql && (
                <Tooltip title={<Mono wrap>{d.sql}</Mono>}>
                  <Box sx={{ minWidth: 0 }}>
                    <Mono>{d.sql}</Mono>
                  </Box>
                </Tooltip>
              )}
            </Stack>
          );
        },
      },
      numberColumn<Approval>({
        id: 'rows',
        accessorFn: (a) => describeApproval(a).rows ?? -1,
        header: M.columns.rows,
        size: 92,
        Cell: ({ row: { original } }) => {
          const rows = describeApproval(original).rows;
          return rows === null ? '—' : `~${formatCount(rows)}`;
        },
      }),
      {
        accessorKey: 'status',
        header: M.columns.status,
        size: 170,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Stack sx={{ gap: 0.25, alignItems: 'flex-start', minWidth: 0 }}>
            <Tooltip title={original.result ?? ''}>
              <Chip
                size="small"
                color={APPROVAL_STATUS_COLORS[original.status] ?? 'default'}
                label={M.status[original.status] ?? original.status}
                data-testid={`ai-approval-status-${original.id}`}
              />
            </Tooltip>
            {original.decidedAt && (
              <Typography
                variant="caption"
                sx={{ color: 'text.secondary', whiteSpace: 'nowrap' }}
              >
                {M.decidedAt(
                  original.decidedBy,
                  formatDateTime(original.decidedAt * 1000)
                )}
              </Typography>
            )}
          </Stack>
        ),
      },
      ...(isAdmin
        ? [
            {
              id: 'actions',
              header: M.columns.actions,
              size: 190,
              grow: false,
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
                      {M.approve}
                    </Button>
                    <Button
                      size="small"
                      variant="outlined"
                      color="error"
                      disabled={isPending}
                      onClick={() => decide(original.id, 'reject')}
                      data-testid={`ai-approval-reject-${original.id}`}
                    >
                      {M.reject}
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
      {!isAdmin && <AdminOnly>{M.viewer}</AdminOnly>}
      <Table
        tableName="ai-agents-approvals"
        columns={columns}
        data={approvals}
        getRowId={({ id }) => String(id)}
        state={{ isLoading }}
        layoutMode="grid"
        enableTopToolbar={false}
        enableColumnActions={false}
        enableColumnFilters={false}
        enableGlobalFilter={false}
        enableSorting={false}
        initialState={{ pagination: { pageIndex: 0, pageSize: 25 } }}
        emptyState={
          <EmptyState
            size="small"
            illustration="nothing-found"
            title={M.empty}
            description={M.emptyHint}
          />
        }
      />
    </Stack>
  );
};

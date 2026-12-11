import Box from '@mui/material/Box';
import IconButton from '@mui/material/IconButton';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import QueryStatsOutlined from '@mui/icons-material/QueryStatsOutlined';
import TimelineOutlined from '@mui/icons-material/TimelineOutlined';
import { Chip, EmptyState, Table, Tooltip, type MRT_ColumnDef } from '@percona/peak-ui';
import { agentRunUrl, aiAgentUrl, PMM_QAN_URL } from 'lib/constants';
import { type FC, useMemo } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import type { DataAction, DataActionDecision } from 'types/aiControlPlane.types';
import { Mono, Muted, numberColumn } from '../shared/components';
import { formatCount, formatDateTime, formatMs } from '../shared/format';
import { Messages } from './data.messages';

export const DECISION_COLOR: Record<DataActionDecision, 'success' | 'warning' | 'error' | 'default' | 'info'> = {
  auto: 'default',
  approved: 'success',
  pending: 'warning',
  rejected: 'error',
  blocked: 'error',
};

const KIND_COLOR = { read: 'default', write: 'warning', ddl: 'error' } as const;

export const qanQueryUrl = (queryId: string, fromMs: number) =>
  `${PMM_QAN_URL}?${new URLSearchParams({
    filter_by: queryId,
    query_selected: 'true',
    details_tab: 'details',
    from: String(fromMs),
    to: 'now',
  })}`;

export const ActionsTable: FC<{
  actions: DataAction[];
  isLoading: boolean;
  /** Hides the agent column on an agent's own page. */
  hideAgent?: boolean;
  tableName: string;
  filtered?: boolean;
}> = ({ actions, isLoading, hideAgent, tableName, filtered }) => {
  const columns = useMemo<MRT_ColumnDef<DataAction>[]>(
    () => [
      {
        accessorKey: 'time',
        header: Messages.actions.columns.time,
        size: 120,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Typography variant="body2" sx={{ whiteSpace: 'nowrap', fontVariantNumeric: 'tabular-nums' }}>
            {formatDateTime(original.time)}
          </Typography>
        ),
      },
      ...(hideAgent
        ? []
        : [
            {
              accessorKey: 'agent',
              header: Messages.actions.columns.agent,
              size: 140,
              grow: false,
              Cell: ({ row: { original } }) => (
                <Link component={RouterLink} to={aiAgentUrl(original.agent)} sx={{ fontWeight: 600 }} variant="body2">
                  {original.agent}
                </Link>
              ),
            } as MRT_ColumnDef<DataAction>,
          ]),
      {
        accessorKey: 'actingFor',
        header: Messages.actions.columns.actingFor,
        size: 170,
        grow: false,
        Cell: ({ row: { original } }) =>
          original.actingFor ? (
            <Typography variant="body2" sx={{ overflow: 'hidden', textOverflow: 'ellipsis' }} title={original.actingFor}>
              {original.actingFor}
            </Typography>
          ) : (
            <Muted>—</Muted>
          ),
      },
      {
        accessorKey: 'statement',
        header: Messages.actions.columns.statement,
        size: 320,
        grow: true,
        Cell: ({ row: { original } }) => (
          <Stack sx={{ minWidth: 0, gap: 0.25 }}>
            <Stack direction="row" sx={{ gap: 0.75, alignItems: 'center' }}>
              <Chip size="small" variant="outlined" color={KIND_COLOR[original.kind]} label={Messages.kind[original.kind]} />
              <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                {[original.database, original.tool ? Messages.actions.via(original.tool) : Messages.source[original.source]]
                  .filter(Boolean)
                  .join(' · ')}
              </Typography>
            </Stack>
            <Tooltip title={<Mono wrap>{original.statement}</Mono>}>
              <Box sx={{ minWidth: 0 }}>
                <Mono>{original.statement}</Mono>
              </Box>
            </Tooltip>
          </Stack>
        ),
      },
      numberColumn<DataAction>({
        id: 'rows',
        accessorFn: (a) => a.rows ?? -1,
        header: Messages.actions.columns.rows,
        size: 70,
        Cell: ({ row: { original } }) => formatCount(original.rows),
      }),
      numberColumn<DataAction>({
        id: 'duration',
        accessorFn: (a) => a.durationMs ?? -1,
        header: Messages.actions.columns.duration,
        size: 90,
        Cell: ({ row: { original } }) => formatMs(original.durationMs),
      }),
      {
        accessorKey: 'decision',
        header: Messages.actions.columns.decision,
        size: 130,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Stack sx={{ gap: 0.25, alignItems: 'flex-start' }}>
            <Chip
              size="small"
              color={DECISION_COLOR[original.decision]}
              label={Messages.decision[original.decision]}
              data-testid={`ai-action-decision-${original.decision}`}
            />
            {original.decidedBy && (
              <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                {Messages.actions.by(original.decidedBy)}
              </Typography>
            )}
          </Stack>
        ),
      },
      {
        id: 'links',
        header: Messages.actions.columns.links,
        size: 84,
        grow: false,
        enableSorting: false,
        Cell: ({ row: { original } }) => (
          <Stack direction="row" sx={{ gap: 0.25 }}>
            {original.traceId && (
              <Tooltip title={Messages.actions.openRun}>
                <IconButton size="small" component={RouterLink} to={agentRunUrl(original.traceId)} aria-label={Messages.actions.openRun}>
                  <TimelineOutlined fontSize="small" />
                </IconButton>
              </Tooltip>
            )}
            {original.queryId && (
              <Tooltip title={Messages.actions.openQan}>
                <IconButton
                  size="small"
                  component={RouterLink}
                  to={qanQueryUrl(original.queryId, original.time - 3_600_000)}
                  aria-label={Messages.actions.openQan}
                >
                  <QueryStatsOutlined fontSize="small" />
                </IconButton>
              </Tooltip>
            )}
          </Stack>
        ),
      },
    ],
    [hideAgent]
  );

  return (
    <Table
      tableName={tableName}
      columns={columns}
      data={actions}
      state={{ isLoading }}
      initialState={{ sorting: [{ id: 'time', desc: true }], pagination: { pageIndex: 0, pageSize: 25 } }}
      enableTopToolbar={false}
      enableColumnActions={false}
      enableColumnFilters={false}
      enableGlobalFilter={false}
      layoutMode="grid"
      emptyState={
        <EmptyState
          size="small"
          illustration="nothing-found"
          title={filtered ? Messages.actions.noMatch : Messages.actions.empty}
          description={filtered ? undefined : Messages.actions.emptyHint}
        />
      }
    />
  );
};

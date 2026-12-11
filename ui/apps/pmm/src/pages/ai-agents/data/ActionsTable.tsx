import Box from '@mui/material/Box';
import IconButton from '@mui/material/IconButton';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import QueryStatsOutlined from '@mui/icons-material/QueryStatsOutlined';
import TimelineOutlined from '@mui/icons-material/TimelineOutlined';
import {
  Chip,
  EmptyState,
  Table,
  Tooltip,
  type MRT_ColumnDef,
} from '@percona/peak-ui';
import { agentRunUrl, aiAgentUrl, PMM_QAN_URL } from 'lib/constants';
import { type FC, useMemo } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import type {
  DataAction,
  DataActionDecision,
} from 'types/aiControlPlane.types';
import { Mono, numberColumn } from '../shared/components';
import { formatCount, formatDateTime, formatMs } from '../shared/format';
import { Messages } from './data.messages';

export const DECISION_COLOR: Record<
  DataActionDecision,
  'success' | 'warning' | 'error' | 'default' | 'info'
> = {
  auto: 'default',
  approved: 'success',
  pending: 'warning',
  rejected: 'error',
  blocked: 'error',
};

const KIND_COLOR = { read: 'default', write: 'warning', ddl: 'error' } as const;

/** The statement without the leading tag comment agents put on their SQL, which the agent column already shows. */
export const statementBody = (sql: string) =>
  sql.replace(/^\s*(\/\*[\s\S]*?\*\/\s*)+/, '').trim() || sql;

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
        size: 110,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Typography
            variant="body2"
            sx={{ whiteSpace: 'nowrap', fontVariantNumeric: 'tabular-nums' }}
          >
            {formatDateTime(original.time)}
          </Typography>
        ),
      },
      {
        id: 'who',
        accessorFn: (a) => `${a.agent} ${a.actingFor}`,
        header: hideAgent
          ? Messages.actions.columns.actingFor
          : Messages.actions.columns.agent,
        size: hideAgent ? 170 : 180,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Box sx={{ minWidth: 0 }}>
            {!hideAgent && (
              <Link
                component={RouterLink}
                to={aiAgentUrl(original.agent)}
                sx={{
                  fontWeight: 600,
                  display: 'block',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
                variant="body2"
              >
                {original.agent}
              </Link>
            )}
            <Typography
              variant={hideAgent ? 'body2' : 'caption'}
              sx={{
                color: hideAgent ? undefined : 'text.secondary',
                display: 'block',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
              title={original.actingFor}
              data-testid="ai-action-acting-for"
            >
              {original.actingFor
                ? `${hideAgent ? '' : Messages.actions.forPrefix}${original.actingFor}`
                : hideAgent
                  ? '—'
                  : Messages.actions.noUser}
            </Typography>
          </Box>
        ),
      },
      {
        accessorKey: 'statement',
        header: Messages.actions.columns.statement,
        size: 220,
        grow: true,
        Cell: ({ row: { original } }) => (
          <Stack sx={{ minWidth: 0, gap: 0.25 }}>
            <Stack
              direction="row"
              sx={{ gap: 0.75, alignItems: 'center', minWidth: 0 }}
            >
              <Chip
                size="small"
                variant="outlined"
                color={KIND_COLOR[original.kind]}
                label={Messages.kind[original.kind]}
                sx={{ flexShrink: 0 }}
              />
              <Typography
                variant="caption"
                sx={{
                  color: 'text.secondary',
                  minWidth: 0,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {[
                  original.database,
                  original.tool
                    ? Messages.actions.via(original.tool)
                    : Messages.source[original.source],
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </Typography>
            </Stack>
            <Tooltip title={<Mono wrap>{original.statement}</Mono>}>
              <Box sx={{ minWidth: 0 }}>
                <Mono>{statementBody(original.statement)}</Mono>
              </Box>
            </Tooltip>
          </Stack>
        ),
      },
      numberColumn<DataAction>({
        id: 'rows',
        accessorFn: (a) => a.rows ?? -1,
        header: Messages.actions.columns.rows,
        size: 60,
        Cell: ({ row: { original } }) => formatCount(original.rows),
      }),
      numberColumn<DataAction>({
        id: 'duration',
        accessorFn: (a) => a.durationMs ?? -1,
        header: Messages.actions.columns.duration,
        size: 72,
        Cell: ({ row: { original } }) => formatMs(original.durationMs),
      }),
      {
        accessorKey: 'decision',
        header: Messages.actions.columns.decision,
        size: 112,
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
        size: 88,
        grow: false,
        muiTableHeadCellProps: { sx: { px: 1 } },
        muiTableBodyCellProps: { sx: { px: 1 } },
        Cell: ({ row: { original } }) => (
          <Stack direction="row" sx={{ gap: 0.25 }}>
            {original.traceId && (
              <Tooltip title={Messages.actions.openRun}>
                <IconButton
                  size="small"
                  component={RouterLink}
                  to={agentRunUrl(original.traceId)}
                  aria-label={Messages.actions.openRun}
                >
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

  const sorted = useMemo(
    () => [...actions].sort((a, b) => b.time - a.time),
    [actions]
  );

  return (
    <Table
      tableName={tableName}
      columns={columns}
      data={sorted}
      state={{ isLoading }}
      enableSorting={false}
      initialState={{ pagination: { pageIndex: 0, pageSize: 25 } }}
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

import FileDownloadOutlined from '@mui/icons-material/FileDownloadOutlined';
import QueryStatsOutlined from '@mui/icons-material/QueryStatsOutlined';
import SearchIcon from '@mui/icons-material/Search';
import TimelineOutlined from '@mui/icons-material/TimelineOutlined';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import InputAdornment from '@mui/material/InputAdornment';
import Link from '@mui/material/Link';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import Typography from '@mui/material/Typography';
import {
  Chip,
  EmptyState,
  Table,
  Tooltip,
  type MRT_ColumnDef,
} from '@percona/peak-ui';
import { auditExportUrl } from 'api/aiControlPlane';
import { format } from 'date-fns';
import { useDataActions } from 'hooks/api/useAiControlPlane';
import { useAuditRows } from 'hooks/api/useAiGovernance';
import { agentRunUrl, aiAgentUrl, PMM_AI_APPROVALS_PATH } from 'lib/constants';
import { type FC, useMemo } from 'react';
import { Link as RouterLink, useSearchParams } from 'react-router-dom';
import type { DataActionKind } from 'types/aiControlPlane.types';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { DECISION_COLOR, KIND_COLOR, qanQueryUrl } from '../data/ActionsTable';
import { Messages as DataMessages } from '../data/data.messages';
import { AiPage } from '../shared/AiPage';
import {
  isRange,
  Mono,
  PageIntro,
  RANGES,
  RangeToggle,
} from '../shared/components';
import { formatCount, formatMs, stripSqlTags } from '../shared/format';
import { KpiGrid, KpiTile } from '../shared/Tiles';
import { useUrlText } from '../shared/useUrlText';
import { Messages } from './audit.messages';
import {
  actionLabel,
  prettyDetail,
  resultLabel,
  summarizeDetail,
} from './audit.utils';
import {
  filterTrail,
  toTrailRows,
  type TrailRow,
  type TrailType,
} from './auditTrail.utils';

const AUDIT_LIMIT = 1000;

const oneLine = {
  overflow: 'hidden',
  textOverflow: 'ellipsis',
  whiteSpace: 'nowrap',
} as const;

const AgentName: FC<{ name: string }> = ({ name }) =>
  !name || name === '*' ? (
    <Typography variant="body2" sx={{ fontWeight: 600 }}>
      {name === '*' ? Messages.allAgents : '—'}
    </Typography>
  ) : (
    <Link
      component={RouterLink}
      to={aiAgentUrl(name)}
      onClick={(e) => e.stopPropagation()}
      variant="body2"
      sx={{ fontWeight: 600, display: 'block', ...oneLine }}
    >
      {name}
    </Link>
  );

const Who: FC<{ row: TrailRow }> = ({ row }) => {
  const text =
    row.type === 'data'
      ? row.person
        ? Messages.trail.actingFor(row.person)
        : DataMessages.actions.noUser
      : row.person && row.person !== row.agent
        ? Messages.doneBy(row.person)
        : '';
  return (
    <Box sx={{ minWidth: 0 }}>
      <AgentName name={row.agent} />
      {text && (
        <Typography
          variant="caption"
          sx={{ color: 'text.secondary', display: 'block', ...oneLine }}
          title={row.person}
        >
          {text}
        </Typography>
      )}
    </Box>
  );
};

const Action: FC<{ row: TrailRow }> = ({ row }) =>
  row.type === 'data' ? (
    <Stack sx={{ gap: 0.25, alignItems: 'flex-start', minWidth: 0 }}>
      <Chip
        size="small"
        variant="outlined"
        color={KIND_COLOR[row.data.kind]}
        label={DataMessages.kind[row.data.kind]}
      />
      <Typography
        variant="caption"
        sx={{ color: 'text.secondary', maxWidth: '100%', ...oneLine }}
      >
        {[
          row.data.database,
          row.data.tool
            ? DataMessages.actions.via(row.data.tool)
            : DataMessages.source[row.data.source],
        ]
          .filter(Boolean)
          .join(' · ')}
      </Typography>
    </Stack>
  ) : (
    <Box sx={{ minWidth: 0 }} title={row.change.action}>
      <Typography variant="body2">{actionLabel(row.change.action)}</Typography>
      {row.change.tool && (
        <Typography
          variant="caption"
          sx={{ color: 'text.secondary', display: 'block', ...oneLine }}
        >
          {row.change.tool}
        </Typography>
      )}
    </Box>
  );

const Detail: FC<{ row: TrailRow }> = ({ row }) => {
  if (row.type === 'change') {
    return (
      <Typography
        variant="body2"
        sx={{
          color: 'text.secondary',
          wordBreak: 'break-word',
          display: '-webkit-box',
          WebkitLineClamp: 2,
          WebkitBoxOrient: 'vertical',
          overflow: 'hidden',
        }}
      >
        {summarizeDetail(row.change.detail)}
      </Typography>
    );
  }
  const facts = [
    row.data.rows != null ? Messages.detail.rows(row.data.rows) : '',
    row.data.durationMs != null ? formatMs(row.data.durationMs) : '',
  ].filter(Boolean);
  return (
    <Box sx={{ minWidth: 0 }}>
      <Mono>{stripSqlTags(row.data.statement)}</Mono>
      {facts.length > 0 && (
        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
          {facts.join(' · ')}
        </Typography>
      )}
    </Box>
  );
};

const Result: FC<{ row: TrailRow }> = ({ row }) =>
  row.type === 'data' ? (
    <Stack sx={{ gap: 0.25, alignItems: 'flex-start' }}>
      <Chip
        size="small"
        color={DECISION_COLOR[row.data.decision]}
        label={DataMessages.decision[row.data.decision]}
      />
      {row.data.decidedBy && (
        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
          {DataMessages.actions.by(row.data.decidedBy)}
        </Typography>
      )}
    </Stack>
  ) : (
    <Typography variant="body2">
      {resultLabel(row.change.result) || '—'}
    </Typography>
  );

const Links: FC<{ row: TrailRow }> = ({ row }) =>
  row.type === 'data' ? (
    <Stack direction="row" sx={{ gap: 0.25 }}>
      {row.data.traceId && (
        <Tooltip title={DataMessages.actions.openRun}>
          <IconButton
            size="small"
            component={RouterLink}
            to={agentRunUrl(row.data.traceId)}
            onClick={(e) => e.stopPropagation()}
            aria-label={DataMessages.actions.openRun}
          >
            <TimelineOutlined fontSize="small" />
          </IconButton>
        </Tooltip>
      )}
      {row.data.queryId && (
        <Tooltip title={DataMessages.actions.openQan}>
          <IconButton
            size="small"
            component={RouterLink}
            to={qanQueryUrl(row.data.queryId, row.data.time - 3_600_000)}
            onClick={(e) => e.stopPropagation()}
            aria-label={DataMessages.actions.openQan}
          >
            <QueryStatsOutlined fontSize="small" />
          </IconButton>
        </Tooltip>
      )}
    </Stack>
  ) : null;

const COLUMNS: MRT_ColumnDef<TrailRow>[] = [
  {
    accessorKey: 'time',
    header: Messages.columns.ts,
    size: 136,
    grow: false,
    Cell: ({ row: { original } }) => (
      <Typography
        variant="body2"
        sx={{ fontVariantNumeric: 'tabular-nums', whiteSpace: 'nowrap' }}
      >
        {format(new Date(original.time), 'MMM d, HH:mm:ss')}
      </Typography>
    ),
  },
  {
    id: 'who',
    header: Messages.columns.who,
    size: 184,
    grow: false,
    Cell: ({ row: { original } }) => <Who row={original} />,
  },
  {
    id: 'action',
    header: Messages.columns.action,
    size: 184,
    grow: false,
    Cell: ({ row: { original } }) => <Action row={original} />,
  },
  {
    id: 'detail',
    header: Messages.columns.detail,
    size: 240,
    grow: true,
    Cell: ({ row: { original } }) => <Detail row={original} />,
  },
  {
    id: 'result',
    header: Messages.columns.result,
    size: 124,
    grow: false,
    Cell: ({ row: { original } }) => <Result row={original} />,
  },
  {
    id: 'links',
    header: Messages.columns.open,
    size: 132,
    grow: false,
    // Clear of the chat button that floats over the bottom right corner, as in the runs list.
    muiTableHeadCellProps: { sx: { px: 1, pr: 7 } },
    muiTableBodyCellProps: { sx: { px: 1, pr: 7 } },
    Cell: ({ row: { original } }) => <Links row={original} />,
  },
];

const uniq = (values: string[]) => [...new Set(values.filter(Boolean))].sort();

const actionText = (key: string) =>
  key.startsWith('data:')
    ? DataMessages.kind[key.slice(5) as DataActionKind]
    : actionLabel(key);

/** Data actions and changes in one table: what agents did with data, and what was done to agents. */
export const AuditPage: FC = () => {
  const [params, setParams] = useSearchParams();
  const rangeParam = params.get('range');
  const range = isRange(rangeParam) ? rangeParam : '7d';
  const hours = RANGES[range];
  const typeParam = params.get('type');
  const type: TrailType | '' =
    typeParam === 'data' || typeParam === 'change' ? typeParam : '';
  const agent = params.get('agent') ?? '';
  const action = params.get('action') ?? '';
  const person = params.get('person') ?? '';
  const [query, setQuery] = useUrlText('q');
  const audit = useAuditRows(AUDIT_LIMIT);
  const data = useDataActions(hours);
  const all = useMemo(
    () => toTrailRows(data.data?.actions ?? [], audit.data ?? []),
    [data.data, audit.data]
  );
  const sinceMs = Math.floor(Date.now() / 60_000) * 60_000 - hours * 3_600_000;
  const inView = useMemo(
    () => all.filter((r) => r.time >= sinceMs && (!type || r.type === type)),
    [all, type, sinceMs]
  );
  const rows = useMemo(
    () => filterTrail(all, { type, sinceMs, agent, action, person, query }),
    [all, type, sinceMs, agent, action, person, query]
  );
  const t = data.data?.totals;
  const changes = all.filter(
    (r) => r.type === 'change' && r.time >= sinceMs
  ).length;
  const set = (key: string, value: string, fallback = '') => {
    const next = new URLSearchParams(params);
    if (value && value !== fallback) {
      next.set(key, value);
    } else {
      next.delete(key);
    }
    setParams(next, { replace: true });
  };
  // Data kinds first, in the order of the data, then the changes by name.
  const actionOptions = uniq(inView.map((r) => r.actionKey)).sort(
    (a, b) =>
      Number(b.startsWith('data:')) - Number(a.startsWith('data:')) ||
      actionText(a).localeCompare(actionText(b))
  );
  const select = (
    key: 'agent' | 'action' | 'person',
    value: string,
    options: string[],
    label: string,
    any: string,
    text: (v: string) => string
  ) => (
    <TextField
      select
      size="small"
      label={label}
      value={options.includes(value) ? value : ''}
      onChange={(e) => set(key, e.target.value)}
      sx={{ width: 180 }}
      slotProps={{
        select: { displayEmpty: true },
        inputLabel: { shrink: true },
      }}
      data-testid={`ai-audit-${key}`}
    >
      <MenuItem value="">{any}</MenuItem>
      {options.map((v) => (
        <MenuItem key={v} value={v}>
          {text(v)}
        </MenuItem>
      ))}
    </TextField>
  );
  const name = (v: string) => (v === '*' ? Messages.allAgents : v);

  return (
    <AiPage title={Messages.title}>
      <Stack sx={{ gap: 2.5, minWidth: 0 }} data-testid="ai-audit">
        <PageIntro>{Messages.intro}</PageIntro>
        <Stack
          direction="row"
          sx={{ gap: 1.5, flexWrap: 'wrap', alignItems: 'center' }}
        >
          <ToggleButtonGroup
            size="small"
            exclusive
            value={type}
            onChange={(_, v: TrailType | '' | null) =>
              v !== null && set('type', v)
            }
            aria-label={Messages.trail.type}
            data-testid="ai-audit-type"
          >
            <ToggleButton value="" sx={{ px: 1.75 }}>
              {Messages.trail.all}
            </ToggleButton>
            <ToggleButton
              value="data"
              sx={{ px: 1.75 }}
              data-testid="ai-audit-type-data"
            >
              {Messages.trail.data}
            </ToggleButton>
            <ToggleButton
              value="change"
              sx={{ px: 1.75 }}
              data-testid="ai-audit-type-change"
            >
              {Messages.trail.changes}
            </ToggleButton>
          </ToggleButtonGroup>
          <RangeToggle value={range} onChange={(v) => set('range', v, '7d')} />
          {select(
            'agent',
            agent,
            uniq(inView.map((r) => r.agent)),
            Messages.filters.agent,
            Messages.filters.allAgents,
            name
          )}
          {select(
            'action',
            action,
            actionOptions,
            Messages.filters.action,
            Messages.filters.allActions,
            actionText
          )}
          {select(
            'person',
            person,
            uniq(inView.map((r) => r.person)),
            Messages.trail.person,
            Messages.filters.anyone,
            name
          )}
          <TextField
            size="small"
            placeholder={Messages.filters.search}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            sx={{ width: 200 }}
            slotProps={{
              input: {
                startAdornment: (
                  <InputAdornment position="start">
                    <SearchIcon fontSize="small" />
                  </InputAdornment>
                ),
              },
              htmlInput: { 'aria-label': Messages.filters.search },
            }}
          />
        </Stack>
        <KpiGrid min={140}>
          <KpiTile
            label={DataMessages.totals.reads}
            value={formatCount(t?.reads)}
            loading={data.isLoading}
            testId="ai-audit-reads"
          />
          <KpiTile
            label={DataMessages.totals.writes}
            value={formatCount(t?.writes)}
            loading={data.isLoading}
          />
          <KpiTile
            label={DataMessages.totals.ddl}
            value={formatCount(t?.ddl)}
            loading={data.isLoading}
          />
          <KpiTile
            label={DataMessages.totals.pending}
            value={formatCount(t?.pending)}
            tone={t?.pending ? 'warning' : undefined}
            to={PMM_AI_APPROVALS_PATH}
            loading={data.isLoading}
          />
          <KpiTile
            label={DataMessages.totals.rejected}
            value={formatCount(t?.rejected)}
            tone={t?.rejected ? 'error' : undefined}
            loading={data.isLoading}
          />
          <KpiTile
            label={Messages.trail.changesKpi}
            value={formatCount(changes)}
            loading={audit.isLoading}
            testId="ai-audit-changes"
          />
        </KpiGrid>
        <Stack
          direction="row"
          sx={{
            gap: 2,
            alignItems: 'center',
            justifyContent: 'space-between',
            flexWrap: 'wrap',
          }}
        >
          <Typography
            variant="caption"
            sx={{ color: 'text.secondary', maxWidth: 760 }}
            data-testid="ai-audit-export-help"
          >
            {Messages.exportHelp(Messages.ranges[range])}
          </Typography>
          <Stack direction="row" sx={{ gap: 1 }}>
            {(['csv', 'json'] as const).map((format) => (
              <Button
                key={format}
                variant="outlined"
                size="small"
                startIcon={<FileDownloadOutlined />}
                href={auditExportUrl(format, hours)}
                download
                data-testid={`ai-audit-export-${format}`}
              >
                {Messages.export[format]}
              </Button>
            ))}
          </Stack>
        </Stack>
        {audit.error && <GovernanceErrorAlert error={audit.error} />}
        {data.error && <GovernanceErrorAlert error={data.error} />}
        <Table
          tableName="ai-agents-audit-trail"
          columns={COLUMNS}
          data={rows}
          getRowId={(r) => r.key}
          state={{ isLoading: audit.isLoading || data.isLoading }}
          layoutMode="grid"
          enableTopToolbar={false}
          enableColumnActions={false}
          enableColumnFilters={false}
          enableGlobalFilter={false}
          enableSorting={false}
          initialState={{ pagination: { pageIndex: 0, pageSize: 50 } }}
          enableRowHoverAction
          hideExpandAllIcon
          rowHoverAction={(row) => row.toggleExpanded()}
          displayColumnDefOptions={{ 'mrt-row-expand': { size: 44 } }}
          renderDetailPanel={({ row: { original } }) => (
            <Box sx={{ py: 1 }} data-testid="ai-audit-detail">
              <Typography
                variant="caption"
                sx={{ color: 'text.secondary', display: 'block', mb: 0.5 }}
              >
                {original.type === 'data'
                  ? Messages.trail.statement
                  : Messages.detail.full}
              </Typography>
              <Box
                component="pre"
                sx={{
                  m: 0,
                  p: 1.5,
                  maxHeight: 320,
                  overflow: 'auto',
                  bgcolor: 'action.hover',
                  border: 1,
                  borderColor: 'divider',
                  borderRadius: 1,
                  fontFamily: 'Roboto Mono, monospace',
                  fontSize: 13.5,
                  whiteSpace: 'pre-wrap',
                  wordBreak: 'break-word',
                }}
              >
                {original.type === 'data'
                  ? original.data.statement
                  : prettyDetail(original.change.detail)}
              </Box>
            </Box>
          )}
          emptyState={
            <EmptyState
              size="small"
              illustration="nothing-found"
              title={all.length ? Messages.noMatch : Messages.empty}
              description={all.length ? undefined : Messages.emptyHint}
            />
          }
        />
      </Stack>
    </AiPage>
  );
};

import FileDownloadOutlined from '@mui/icons-material/FileDownloadOutlined';
import SearchIcon from '@mui/icons-material/Search';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import InputAdornment from '@mui/material/InputAdornment';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { EmptyState, Table, type MRT_ColumnDef } from '@percona/peak-ui';
import { auditExportUrl } from 'api/aiControlPlane';
import { AiPage } from '../shared/AiPage';
import { useAuditRows } from 'hooks/api/useAiGovernance';
import { format } from 'date-fns';
import { type FC, useMemo } from 'react';
import { useSearchParams } from 'react-router-dom';
import type { AuditRow } from 'types/aiGovernance.types';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { isRange, PageIntro, RANGES, RangeToggle } from '../shared/components';
import { useUrlText } from '../shared/useUrlText';
import { Messages } from './audit.messages';
import {
  actionLabel,
  prettyDetail,
  resultLabel,
  summarizeDetail,
} from './audit.utils';

const AUDIT_LIMIT = 1000;

const oneLine = {
  overflow: 'hidden',
  textOverflow: 'ellipsis',
  whiteSpace: 'nowrap',
} as const;

const COLUMNS: MRT_ColumnDef<AuditRow>[] = [
  {
    accessorKey: 'ts',
    header: Messages.columns.ts,
    size: 130,
    grow: false,
    Cell: ({ row: { original } }) => (
      <Typography
        variant="body2"
        sx={{ fontVariantNumeric: 'tabular-nums', whiteSpace: 'nowrap' }}
      >
        {format(new Date(original.ts * 1000), 'MMM d, HH:mm:ss')}
      </Typography>
    ),
  },
  {
    id: 'who',
    accessorFn: (r) => `${r.agent} ${r.actor}`,
    header: Messages.columns.who,
    size: 180,
    grow: false,
    Cell: ({ row: { original } }) => (
      <Box sx={{ minWidth: 0 }}>
        <Typography
          variant="body2"
          sx={{ fontWeight: 600, wordBreak: 'break-word' }}
        >
          {original.agent === '*' ? Messages.allAgents : original.agent || '—'}
        </Typography>
        {original.actor && original.actor !== original.agent && (
          <Typography
            variant="caption"
            sx={{
              color: 'text.secondary',
              display: 'block',
              wordBreak: 'break-word',
            }}
          >
            {Messages.doneBy(original.actor)}
          </Typography>
        )}
      </Box>
    ),
  },
  {
    accessorKey: 'action',
    header: Messages.columns.action,
    size: 200,
    grow: false,
    Cell: ({ row: { original } }) => (
      <Box sx={{ minWidth: 0 }} title={original.action}>
        <Typography variant="body2">{actionLabel(original.action)}</Typography>
        {original.tool && (
          <Typography
            variant="caption"
            sx={{ color: 'text.secondary', display: 'block', ...oneLine }}
          >
            {original.tool}
          </Typography>
        )}
      </Box>
    ),
  },
  {
    accessorKey: 'result',
    header: Messages.columns.result,
    size: 130,
    grow: false,
    Cell: ({ row: { original } }) => (
      <Typography variant="body2">
        {resultLabel(original.result) || '—'}
      </Typography>
    ),
  },
  {
    accessorKey: 'detail',
    header: Messages.columns.detail,
    size: 260,
    grow: true,
    // Clear of the chat button that floats over the bottom right corner, as in the runs list.
    muiTableHeadCellProps: { sx: { pr: 7 } },
    muiTableBodyCellProps: { sx: { pr: 7 } },
    Cell: ({ row: { original } }) => (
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
        {summarizeDetail(original.detail)}
      </Typography>
    ),
  },
];

const uniq = (rows: AuditRow[], key: 'agent' | 'action' | 'actor') =>
  [...new Set(rows.map((r) => r[key]).filter(Boolean))].sort();

export const AuditPage: FC = () => {
  const [params, setParams] = useSearchParams();
  const rangeParam = params.get('range');
  const range = isRange(rangeParam) ? rangeParam : '7d';
  const hours = RANGES[range];
  const agent = params.get('agent') ?? '';
  const action = params.get('action') ?? '';
  const actor = params.get('actor') ?? '';
  const [query, setQuery] = useUrlText('q');
  const { data, isLoading, error } = useAuditRows(AUDIT_LIMIT);
  const rows = useMemo(() => data ?? [], [data]);
  const since = Math.floor(Date.now() / 60_000) * 60 - hours * 3600;
  const filtered = useMemo(
    () =>
      rows.filter(
        (r) =>
          r.ts >= since &&
          (!agent || r.agent === agent) &&
          (!action || r.action === action) &&
          (!actor || r.actor === actor) &&
          (!query ||
            `${r.detail} ${r.tool} ${r.result}`
              .toLowerCase()
              .includes(query.toLowerCase()))
      ),
    [rows, since, agent, action, actor, query]
  );
  const set = (key: string, value: string, fallback = '') => {
    const next = new URLSearchParams(params);
    if (value && value !== fallback) {
      next.set(key, value);
    } else {
      next.delete(key);
    }
    setParams(next, { replace: true });
  };
  const select = (
    key: 'agent' | 'action' | 'actor',
    value: string,
    label: string,
    all: string
  ) => (
    <TextField
      select
      size="small"
      label={label}
      value={uniq(rows, key).includes(value) ? value : ''}
      onChange={(e) => set(key, e.target.value)}
      sx={{ width: 180 }}
      slotProps={{
        select: { displayEmpty: true },
        inputLabel: { shrink: true },
      }}
      data-testid={`ai-audit-${key}`}
    >
      <MenuItem value="">{all}</MenuItem>
      {uniq(rows, key).map((v) => (
        <MenuItem key={v} value={v}>
          {key === 'action'
            ? actionLabel(v)
            : v === '*'
              ? Messages.allAgents
              : v}
        </MenuItem>
      ))}
    </TextField>
  );

  return (
    <AiPage title={Messages.title}>
      <Stack sx={{ gap: 2.5, minWidth: 0 }} data-testid="ai-audit">
        <PageIntro>{Messages.intro}</PageIntro>
        <Stack
          direction="row"
          sx={{ gap: 1.5, flexWrap: 'wrap', alignItems: 'center' }}
        >
          <RangeToggle value={range} onChange={(v) => set('range', v, '7d')} />
          {select(
            'agent',
            agent,
            Messages.filters.agent,
            Messages.filters.allAgents
          )}
          {select(
            'action',
            action,
            Messages.filters.action,
            Messages.filters.allActions
          )}
          {select(
            'actor',
            actor,
            Messages.filters.actor,
            Messages.filters.anyone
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
          <Box sx={{ flex: 1 }} />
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
        <Typography
          variant="caption"
          sx={{ color: 'text.secondary', mt: -1.5 }}
        >
          {Messages.exportHelp(Messages.ranges[range])}
        </Typography>
        {error && <GovernanceErrorAlert error={error} />}
        <Table
          tableName="ai-agents-audit"
          columns={COLUMNS}
          data={filtered}
          state={{ isLoading }}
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
          renderDetailPanel={({ row }) => (
            <Box sx={{ py: 1 }} data-testid="ai-audit-detail">
              <Typography
                variant="caption"
                sx={{ color: 'text.secondary', display: 'block', mb: 0.5 }}
              >
                {Messages.detail.full}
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
                {prettyDetail(row.original.detail)}
              </Box>
            </Box>
          )}
          emptyState={
            <EmptyState
              size="small"
              illustration="nothing-found"
              title={rows.length ? Messages.noMatch : Messages.empty}
              description={rows.length ? undefined : Messages.emptyHint}
            />
          }
        />
      </Stack>
    </AiPage>
  );
};

import FileDownloadOutlined from '@mui/icons-material/FileDownloadOutlined';
import SearchIcon from '@mui/icons-material/Search';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import InputAdornment from '@mui/material/InputAdornment';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import {
  EmptyState,
  Table,
  Tooltip,
  type MRT_ColumnDef,
} from '@percona/peak-ui';
import { auditExportUrl } from 'api/aiControlPlane';
import { Page } from 'components/page';
import { useAuditRows } from 'hooks/api/useAiGovernance';
import { format } from 'date-fns';
import { type FC, useMemo } from 'react';
import { useSearchParams } from 'react-router-dom';
import type { AuditRow } from 'types/aiGovernance.types';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { isRange, PageIntro, RANGES, RangeToggle } from '../shared/components';
import { Messages } from './audit.messages';

const AUDIT_LIMIT = 1000;

const oneLine = {
  overflow: 'hidden',
  textOverflow: 'ellipsis',
  whiteSpace: 'nowrap',
} as const;

const TextCell: FC<{ text: string }> = ({ text }) => (
  <Typography variant="body2" sx={oneLine} title={text}>
    {text || '—'}
  </Typography>
);

const COLUMNS: MRT_ColumnDef<AuditRow>[] = [
  {
    accessorKey: 'ts',
    header: Messages.columns.ts,
    size: 140,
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
    accessorKey: 'actor',
    header: Messages.columns.actor,
    size: 116,
    grow: false,
    Cell: ({ row: { original } }) => <TextCell text={original.actor} />,
  },
  {
    accessorKey: 'agent',
    header: Messages.columns.agent,
    size: 130,
    grow: false,
    Cell: ({ row: { original } }) => (
      <TextCell
        text={original.agent === '*' ? Messages.allAgents : original.agent}
      />
    ),
  },
  {
    accessorKey: 'action',
    header: Messages.columns.action,
    size: 140,
    grow: false,
    Cell: ({ row: { original } }) => (
      <Box sx={{ minWidth: 0 }}>
        <TextCell text={original.action} />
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
    size: 100,
    grow: false,
    Cell: ({ row: { original } }) => (
      <TextCell text={original.result.replace(/_/g, ' ')} />
    ),
  },
  {
    accessorKey: 'detail',
    header: Messages.columns.detail,
    size: 230,
    grow: true,
    Cell: ({ row: { original } }) => (
      <Tooltip title={original.detail.slice(0, 2000)}>
        <Box
          sx={{
            fontFamily: 'Roboto Mono, monospace',
            fontSize: 12,
            color: 'text.secondary',
            wordBreak: 'break-all',
            display: '-webkit-box',
            WebkitLineClamp: 2,
            WebkitBoxOrient: 'vertical',
            overflow: 'hidden',
          }}
        >
          {original.detail}
        </Box>
      </Tooltip>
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
  const query = params.get('q') ?? '';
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
          {v}
        </MenuItem>
      ))}
    </TextField>
  );

  return (
    <Page title={Messages.title} maxWidth="full" surface="canvas">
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
            onChange={(e) => set('q', e.target.value)}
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
    </Page>
  );
};

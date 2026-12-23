import AddIcon from '@mui/icons-material/Add';
import SearchIcon from '@mui/icons-material/Search';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import InputAdornment from '@mui/material/InputAdornment';
import Link from '@mui/material/Link';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import Typography from '@mui/material/Typography';
import { EmptyState, Table, type MRT_ColumnDef } from '@percona/peak-ui';
import { useUser } from 'contexts/user';
import { useInventory } from 'hooks/api/useAiControlPlane';
import { useIdentities } from 'hooks/api/useAiGovernance';
import { aiAgentUrl, PMM_AI_SETTINGS_PATH } from 'lib/constants';
import { type FC, useMemo, useState } from 'react';
import {
  Link as RouterLink,
  useNavigate,
  useSearchParams,
} from 'react-router-dom';
import type {
  AgentKind,
  InventoryAgent,
  InventoryStatus,
} from 'types/aiControlPlane.types';
import type { AgentHarness, NewAgent } from 'types/aiGovernance.types';
import { AddAgentDialog } from '../components/AddAgentDialog';
import { RemoveAgentDialog } from '../components/RemoveAgentDialog';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import {
  DoorChip,
  KindChip,
  numberColumn,
  PageIntro,
  Section,
  StatusChip,
} from '../shared/components';
import {
  formatAgoShort,
  formatCount,
  formatPercent,
  formatUsd,
} from '../shared/format';
import { useUrlText } from '../shared/useUrlText';
import { Messages } from './agents.messages';

const STATUSES: InventoryStatus[] = ['active', 'blocked', 'idle'];

const twoLines = {
  display: '-webkit-box',
  WebkitLineClamp: 2,
  WebkitBoxOrient: 'vertical',
  overflow: 'hidden',
} as const;

const ellipsis = {
  overflow: 'hidden',
  textOverflow: 'ellipsis',
  whiteSpace: 'nowrap',
} as const;

const matches = (a: InventoryAgent, q: string) =>
  !q ||
  [a.name, a.owner, a.team, a.framework, a.description, ...a.models]
    .join(' ')
    .toLowerCase()
    .includes(q.toLowerCase());

/** Claiming an observed agent adds it under the same name, so PMM governs the agent it already sees. */
const claimAsAgent = (a: InventoryAgent): Partial<NewAgent> => {
  const harness: AgentHarness =
    a.framework === 'Claude Code'
      ? 'claude-code'
      : /openai/i.test(a.framework)
        ? 'openai-sdk'
        : 'other';
  return {
    name: a.name,
    harness,
    description: a.description,
    team: a.team,
    model: harness === 'claude-code' ? 'anthropic/*' : undefined,
  };
};

/** Every AI agent PMM sees, as the AI agents tab of Inventory. */
export const AgentsList: FC = () => {
  const { user } = useUser();
  const isAdmin = !!user?.isPMMAdmin;
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const kindParam = params.get('kind');
  const kind: AgentKind | '' =
    kindParam === 'governed' || kindParam === 'observed' ? kindParam : '';
  const statusParam = params.get('status') as InventoryStatus | null;
  const status =
    statusParam && STATUSES.includes(statusParam) ? statusParam : '';
  const [query, setQuery] = useUrlText('q');
  const [adding, setAdding] = useState(false);
  const [claiming, setClaiming] = useState<InventoryAgent | null>(null);
  const [removing, setRemoving] = useState<string | null>(null);
  const { data, isLoading, error } = useInventory();
  const identities = useIdentities();
  const discovered = (identities.data?.identities ?? []).filter(
    (i) => i.status === 'discovered'
  ).length;
  const agents = useMemo(() => data ?? [], [data]);
  const filtered = useMemo(
    () =>
      agents
        .filter(
          (a) =>
            (!kind || a.kind === kind) &&
            (!status || a.status === status) &&
            matches(a, query)
        )
        .sort((a, b) => b.runs - a.runs || a.name.localeCompare(b.name)),
    [agents, kind, status, query]
  );
  const governed = agents.filter((a) => a.kind === 'governed').length;

  const set = (key: string, value: string) => {
    const next = new URLSearchParams(params);
    if (value) {
      next.set(key, value);
    } else {
      next.delete(key);
    }
    setParams(next, { replace: true });
  };

  const columns = useMemo<MRT_ColumnDef<InventoryAgent>[]>(
    () => [
      {
        accessorKey: 'name',
        header: Messages.columns.name,
        size: 160,
        grow: true,
        Cell: ({ row: { original } }) => (
          <Box sx={{ minWidth: 0 }} title={original.description || undefined}>
            <Link
              component={RouterLink}
              to={aiAgentUrl(original.name)}
              onClick={(e) => e.stopPropagation()}
              sx={{ fontWeight: 600, display: 'block', ...ellipsis }}
              title={original.name}
              data-testid={`ai-agent-link-${original.name}`}
            >
              {original.name}
            </Link>
            <Stack
              direction="row"
              sx={{ gap: 0.75, alignItems: 'center', minWidth: 0, mt: 0.25 }}
            >
              <KindChip
                dense
                kind={original.kind}
                testId={`ai-agent-kind-${original.name}`}
              />
              <Typography
                variant="caption"
                sx={{ color: 'text.secondary', minWidth: 0, ...ellipsis }}
                data-testid={`ai-agent-owner-${original.name}`}
              >
                {[original.owner || Messages.noOwner, original.team]
                  .filter(Boolean)
                  .join(' · ')}
              </Typography>
            </Stack>
          </Box>
        ),
      },
      {
        id: 'doors',
        accessorFn: (a) => Number(a.doors.gateway) + Number(a.doors.database),
        header: Messages.columns.doors,
        size: 174,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Stack sx={{ gap: 0.5, alignItems: 'flex-start' }}>
            <DoorChip
              dense
              door="gateway"
              on={original.doors.gateway}
              testId={`ai-door-gateway-${original.name}`}
            />
            <DoorChip
              dense
              door="database"
              on={original.doors.database}
              testId={`ai-door-database-${original.name}`}
            />
          </Stack>
        ),
      },
      {
        id: 'framework',
        accessorFn: (a) => a.framework,
        header: Messages.columns.framework,
        size: 180,
        grow: true,
        Cell: ({ row: { original } }) => (
          <Box sx={{ minWidth: 0 }}>
            <Typography
              variant="body2"
              sx={twoLines}
              title={original.framework}
            >
              {original.framework || Messages.noFramework}
            </Typography>
            {original.models.length > 0 && (
              <Typography
                variant="caption"
                sx={{
                  color: 'text.secondary',
                  ...twoLines,
                  wordBreak: 'break-word',
                }}
                title={original.models.join(', ')}
              >
                {original.models.join(', ')}
              </Typography>
            )}
          </Box>
        ),
      },
      numberColumn<InventoryAgent>({
        accessorKey: 'runs',
        header: Messages.columns.runs,
        size: 70,
        Cell: ({ row: { original } }) => formatCount(original.runs),
      }),
      numberColumn<InventoryAgent>({
        accessorKey: 'errorRate',
        header: Messages.columns.errorRate,
        size: 70,
        Cell: ({ row: { original } }) => (
          <Box
            component="span"
            sx={{ color: original.errorRate >= 0.1 ? 'error.main' : undefined }}
          >
            {formatPercent(original.errorRate)}
          </Box>
        ),
      }),
      numberColumn<InventoryAgent>({
        accessorKey: 'costUsd',
        header: Messages.columns.cost,
        size: 100,
        Cell: ({ row: { original } }) => (
          <Box>
            {formatUsd(original.costUsd)}
            {original.costSource && (
              <Typography
                variant="caption"
                sx={{
                  color: 'text.secondary',
                  display: 'block',
                  whiteSpace: 'nowrap',
                }}
                title={Messages.costSourceHelp[original.costSource]}
              >
                {Messages.costSource[original.costSource] ??
                  original.costSource}
              </Typography>
            )}
          </Box>
        ),
      }),
      {
        accessorKey: 'status',
        header: Messages.columns.status,
        size: 96,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Stack sx={{ gap: 0.25, alignItems: 'flex-start' }}>
            <StatusChip
              status={original.status}
              testId={`ai-agent-status-${original.name}`}
            />
            <Typography
              variant="caption"
              sx={{ color: 'text.secondary', whiteSpace: 'nowrap' }}
            >
              {original.lastSeen
                ? formatAgoShort(original.lastSeen)
                : Messages.neverSeen}
            </Typography>
          </Stack>
        ),
      },
    ],
    []
  );

  return (
    <>
      <Stack sx={{ gap: 2.5, minWidth: 0 }} data-testid="ai-agents-inventory">
        <Stack
          direction="row"
          sx={{
            gap: 2,
            alignItems: 'flex-start',
            justifyContent: 'space-between',
          }}
        >
          <PageIntro>{Messages.intro}</PageIntro>
          {isAdmin && (
            <Button
              variant="contained"
              startIcon={<AddIcon />}
              onClick={() => setAdding(true)}
              sx={{ flexShrink: 0 }}
              data-testid="ai-add-agent"
            >
              {Messages.add}
            </Button>
          )}
        </Stack>

        {isAdmin && discovered > 0 && (
          <Alert
            severity="info"
            action={
              <Button
                component={RouterLink}
                to={`${PMM_AI_SETTINGS_PATH}#identity`}
                size="small"
                color="inherit"
              >
                {Messages.reviewIdentities}
              </Button>
            }
            data-testid="ai-agents-identities"
          >
            {Messages.identities(discovered)}
          </Alert>
        )}

        <Stack
          direction="row"
          sx={{ gap: 1.5, flexWrap: 'wrap', alignItems: 'center' }}
        >
          <ToggleButtonGroup
            size="small"
            exclusive
            value={kind}
            onChange={(_, v: AgentKind | '' | null) =>
              v !== null && set('kind', v)
            }
            aria-label={Messages.filters.kind}
            data-testid="ai-agents-kind"
          >
            <ToggleButton value="" sx={{ px: 1.75 }}>
              {Messages.filters.all}
            </ToggleButton>
            <ToggleButton
              value="governed"
              sx={{ px: 1.75 }}
              data-testid="ai-agents-kind-governed"
            >
              {Messages.kind.governed}
            </ToggleButton>
            <ToggleButton
              value="observed"
              sx={{ px: 1.75 }}
              data-testid="ai-agents-kind-observed"
            >
              {Messages.kind.observed}
            </ToggleButton>
          </ToggleButtonGroup>
          <TextField
            select
            size="small"
            label={Messages.filters.status}
            value={status}
            onChange={(e) => set('status', e.target.value)}
            sx={{ width: 160 }}
            slotProps={{
              select: { displayEmpty: true },
              inputLabel: { shrink: true },
            }}
            data-testid="ai-agents-status"
          >
            <MenuItem value="">{Messages.filters.anyStatus}</MenuItem>
            {STATUSES.map((s) => (
              <MenuItem key={s} value={s}>
                {Messages.status[s]}
              </MenuItem>
            ))}
          </TextField>
          <TextField
            size="small"
            placeholder={Messages.filters.search}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            sx={{ width: 220 }}
            slotProps={{
              input: {
                startAdornment: (
                  <InputAdornment position="start">
                    <SearchIcon fontSize="small" />
                  </InputAdornment>
                ),
              },
              htmlInput: {
                'aria-label': Messages.filters.search,
                'data-testid': 'ai-agents-search',
              },
            }}
          />
          <Typography
            variant="body2"
            sx={{ color: 'text.secondary', ml: { md: 1 } }}
            data-testid="ai-agents-counts"
          >
            {data &&
              Messages.counts(
                agents.length,
                governed,
                agents.length - governed
              )}
          </Typography>
        </Stack>

        {error && <GovernanceErrorAlert error={error} />}

        {!isLoading && !error && !agents.length ? (
          <Section>
            <EmptyState
              illustration="radar"
              title={Messages.empty.title}
              description={Messages.empty.description}
              data-testid="ai-agents-empty"
              actions={
                isAdmin ? (
                  <Button
                    variant="contained"
                    startIcon={<AddIcon />}
                    onClick={() => setAdding(true)}
                  >
                    {Messages.add}
                  </Button>
                ) : undefined
              }
            />
          </Section>
        ) : (
          <Table
            tableName="ai-agents-inventory"
            columns={columns}
            data={filtered}
            getRowId={(a) => a.name}
            state={{ isLoading }}
            layoutMode="grid"
            enableTopToolbar={false}
            enableColumnActions={false}
            enableColumnFilters={false}
            enableGlobalFilter={false}
            enableSorting={false}
            initialState={{ pagination: { pageIndex: 0, pageSize: 25 } }}
            enableRowHoverAction
            rowHoverAction={(row) => navigate(aiAgentUrl(row.original.name))}
            enableRowActions={isAdmin}
            renderRowActions={({ row }) =>
              row.original.kind === 'observed' && !row.original.registered ? (
                <Button
                  size="small"
                  variant="text"
                  onClick={(e) => {
                    e.stopPropagation();
                    setClaiming(row.original);
                  }}
                  data-testid={`ai-agent-claim-${row.original.name}`}
                >
                  {Messages.claim}
                </Button>
              ) : (
                <Button
                  size="small"
                  variant="text"
                  color="error"
                  onClick={(e) => {
                    e.stopPropagation();
                    setRemoving(row.original.name);
                  }}
                  data-testid={`ai-agent-remove-${row.original.name}`}
                >
                  {Messages.remove}
                </Button>
              )
            }
            displayColumnDefOptions={{ 'mrt-row-actions': { size: 84 } }}
            emptyState={
              <EmptyState
                size="small"
                illustration="nothing-found"
                title={Messages.noMatch}
                actions={
                  <Button
                    variant="outlined"
                    onClick={() =>
                      setParams(new URLSearchParams(), { replace: true })
                    }
                  >
                    {Messages.clearFilters}
                  </Button>
                }
              />
            }
          />
        )}
      </Stack>
      {adding && <AddAgentDialog open onClose={() => setAdding(false)} />}
      {claiming && (
        <AddAgentDialog
          open
          onClose={() => setClaiming(null)}
          initial={claimAsAgent(claiming)}
        />
      )}
      {removing && (
        <RemoveAgentDialog name={removing} onClose={() => setRemoving(null)} />
      )}
    </>
  );
};

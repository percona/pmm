import ExtensionOutlined from '@mui/icons-material/ExtensionOutlined';
import MenuBookOutlined from '@mui/icons-material/MenuBookOutlined';
import SmartToyOutlined from '@mui/icons-material/SmartToyOutlined';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import FormControlLabel from '@mui/material/FormControlLabel';
import LinearProgress from '@mui/material/LinearProgress';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { alpha, useTheme } from '@mui/material/styles';
import { AiPage } from '../shared/AiPage';
import { format, isToday } from 'date-fns';
import {
  RUN_RANGES,
  RUNS_LIMIT,
  useAgentRuns,
  useUntracedAgents,
} from 'hooks/api/useAgentRuns';
import { AI_DASHBOARD_UIDS, agentRunUrl, aiDashboardUrl } from 'lib/constants';
import { type FC, type KeyboardEvent, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import type { AgentRunSummary } from 'types/agentRuns.types';
import { Messages } from './AgentRuns.messages';
import { Kpi, KpiRow } from './components/Kpi';
import { RunStatusPill } from './components/RunStatusPill';
import {
  formatCost,
  formatDuration,
  formatTokens,
  parseMcpToolName,
  toolChipName,
} from './runs.utils';
import { breakableEmail, DashboardLink, PageIntro } from '../shared/components';
import { Shared } from '../shared/shared.messages';
import { formatAgoShort } from '../shared/format';
import { AgentAvatar, hue, Pill } from './runs.styles';

const PAGE_SIZE = 50;
const MAX_CHIPS = 4;

const needsAttention = (run: AgentRunSummary) =>
  run.status !== 'ok' && run.status !== 'running';

// The chat button floats over the bottom right corner, so the last column keeps clear of it.
const COLUMNS =
  '88px minmax(132px, 1.1fr) minmax(136px, 1.6fr) minmax(104px, 1.1fr) 136px 72px 140px';
const ROW_PX = { pl: 2, pr: 7 };

/** Who the run was for: the end user an agent acted for, or the developer driving a coding agent. */
const runUser = (run: AgentRunSummary) => run.actingFor || run.person;

export const AgentRunsPage: FC = () => {
  const [params, setParams] = useSearchParams();
  const requested = params.get('range') ?? '';
  const range = RUN_RANGES[requested] ? requested : '24h';
  const agent = params.get('agent') ?? '';
  const actingFor = params.get('for') ?? params.get('person') ?? '';
  const onlyProblems = params.get('problems') === '1';
  const [shown, setShown] = useState(PAGE_SIZE);
  const { data: runs = [], isLoading, isFetching, error } = useAgentRuns(range);
  const { data: untraced = [] } = useUntracedAgents(range);

  const setParam = (key: string, value: string) => {
    const next = new URLSearchParams(params);

    if (value) {
      next.set(key, value);
    } else {
      next.delete(key);
    }

    setParams(next, { replace: true });
    setShown(PAGE_SIZE);
  };

  const agents = useMemo(
    () => [...new Set(runs.map((r) => r.agent))].sort(),
    [runs]
  );
  const users = useMemo(
    () => [...new Set(runs.map(runUser).filter(Boolean))].sort(),
    [runs]
  );
  const filtered = useMemo(
    () =>
      runs.filter(
        (r) =>
          (!agent || r.agent === agent) &&
          (!actingFor || runUser(r) === actingFor) &&
          (!onlyProblems || needsAttention(r))
      ),
    [runs, agent, actingFor, onlyProblems]
  );
  const maxDuration = Math.max(1, ...filtered.map((r) => r.durationMs));
  const priced = filtered.filter((r) => r.cost !== null);
  const theme = useTheme();

  return (
    <AiPage title={Messages.list.title}>
      <Stack sx={{ gap: 2.5, minWidth: 0 }}>
        <PageIntro
          links={
            <DashboardLink
              to={aiDashboardUrl(AI_DASHBOARD_UIDS.overview)}
              testId="runs-dashboard-link"
            >
              {Shared.dashboards.overview}
            </DashboardLink>
          }
        >
          {Messages.list.subtitle}
        </PageIntro>

        <Stack
          direction="row"
          sx={{ gap: 1.5, flexWrap: 'wrap', alignItems: 'center' }}
        >
          <TextField
            select
            size="small"
            label={Messages.list.range}
            value={range}
            onChange={(e) =>
              setParam('range', e.target.value === '24h' ? '' : e.target.value)
            }
            sx={{ width: 150 }}
            data-testid="runs-range"
          >
            {Object.keys(RUN_RANGES).map((key) => (
              <MenuItem key={key} value={key}>
                {Messages.ranges[key]}
              </MenuItem>
            ))}
          </TextField>
          <TextField
            select
            size="small"
            label={Messages.list.agent}
            value={agents.includes(agent) ? agent : ''}
            onChange={(e) => setParam('agent', e.target.value)}
            sx={{ width: 190 }}
            data-testid="runs-agent"
            slotProps={{
              select: { displayEmpty: true },
              inputLabel: { shrink: true },
            }}
          >
            <MenuItem value="">{Messages.list.allAgents}</MenuItem>
            {agents.map((a) => (
              <MenuItem key={a} value={a}>
                {a}
              </MenuItem>
            ))}
          </TextField>
          <TextField
            select
            size="small"
            label={Messages.list.actingFor}
            value={users.includes(actingFor) ? actingFor : ''}
            onChange={(e) => {
              const next = new URLSearchParams(params);
              next.delete('person');
              if (e.target.value) {
                next.set('for', e.target.value);
              } else {
                next.delete('for');
              }
              setParams(next, { replace: true });
              setShown(PAGE_SIZE);
            }}
            sx={{ width: 240 }}
            data-testid="runs-acting-for"
            slotProps={{
              select: { displayEmpty: true },
              inputLabel: { shrink: true },
            }}
          >
            <MenuItem value="">{Messages.list.allUsers}</MenuItem>
            {users.map((u) => (
              <MenuItem key={u} value={u}>
                {u}
              </MenuItem>
            ))}
          </TextField>
          <FormControlLabel
            control={
              <Switch
                checked={onlyProblems}
                onChange={(e) =>
                  setParam('problems', e.target.checked ? '1' : '')
                }
                data-testid="runs-problems"
              />
            }
            label={Messages.list.onlyProblems}
          />
        </Stack>

        <KpiRow min={128}>
          <Kpi
            label={Messages.list.kpis.runs}
            value={
              runs.length >= RUNS_LIMIT
                ? `${filtered.length}+`
                : filtered.length
            }
            hint={
              runs.length >= RUNS_LIMIT
                ? Messages.list.limited(RUNS_LIMIT)
                : undefined
            }
            testId="runs-kpi-runs"
          />
          <Kpi
            label={Messages.list.kpis.modelCalls}
            value={filtered
              .reduce((n, r) => n + r.modelCalls, 0)
              .toLocaleString('en-US')}
          />
          <Kpi
            label={Messages.list.kpis.toolCalls}
            value={filtered
              .reduce((n, r) => n + r.toolCalls, 0)
              .toLocaleString('en-US')}
          />
          <Kpi
            label={Messages.list.kpis.tokens}
            value={formatTokens(
              filtered.reduce((n, r) => n + r.inputTokens + r.outputTokens, 0)
            )}
            hint="Input and output tokens; tokens read from a prompt cache are not counted"
          />
          <Kpi
            label={Messages.list.kpis.cost}
            value={
              priced.length
                ? formatCost(priced.reduce((n, r) => n + (r.cost ?? 0), 0))
                : '—'
            }
            hint="Known for runs whose model calls go through the PMM LLM gateway"
          />
          <Kpi
            label={Messages.list.kpis.problems}
            value={filtered.filter(needsAttention).length}
            color={
              filtered.some(needsAttention) ? hue(theme, 'error') : undefined
            }
            testId="runs-kpi-problems"
          />
        </KpiRow>

        {untraced.length > 0 && (
          <Alert severity="info" data-testid="runs-untraced">
            {Messages.list.untraced(untraced)}
          </Alert>
        )}

        {error && (
          <Alert severity="error" data-testid="runs-error">
            {Messages.list.loadError}: {error.message}
          </Alert>
        )}

        <Box
          sx={{
            borderRadius: 2,
            border: 1,
            borderColor: 'divider',
            bgcolor: 'background.paper',
            overflow: 'hidden',
            position: 'relative',
          }}
        >
          {isFetching && (
            <LinearProgress
              sx={{
                position: 'absolute',
                top: 0,
                left: 0,
                right: 0,
                height: 2,
              }}
            />
          )}
          <Box
            role="row"
            sx={{
              display: 'grid',
              gridTemplateColumns: COLUMNS,
              gap: 1,
              ...ROW_PX,
              py: 1.5,
              borderBottom: 1,
              borderColor: 'divider',
              color: 'text.primary',
              fontSize: 15,
              fontWeight: 500,
            }}
          >
            <span>{Messages.list.columns.when}</span>
            <span>{Messages.list.columns.agent}</span>
            <span>{Messages.list.columns.actingFor}</span>
            <span>{Messages.list.columns.activity}</span>
            <span>{Messages.list.columns.model}</span>
            <span>{Messages.list.columns.duration}</span>
            <span>{Messages.list.columns.outcome}</span>
          </Box>

          {!isLoading && !filtered.length && (
            <Box sx={{ p: 5, textAlign: 'center' }} data-testid="runs-empty">
              <Typography sx={{ fontWeight: 600 }}>
                {runs.length ? Messages.list.noMatch : Messages.list.empty}
              </Typography>
              {!runs.length && (
                <Typography
                  variant="body2"
                  sx={{ color: 'text.secondary', mt: 0.5 }}
                >
                  {Messages.list.emptyHint}
                </Typography>
              )}
            </Box>
          )}

          {filtered.slice(0, shown).map((run) => (
            <RunRow key={run.traceId} run={run} maxDuration={maxDuration} />
          ))}

          {filtered.length > shown && (
            <Box
              sx={{
                p: 1.5,
                textAlign: 'center',
                borderTop: 1,
                borderColor: 'divider',
              }}
            >
              <Button
                onClick={() => setShown(shown + PAGE_SIZE)}
                data-testid="runs-more"
              >
                {Messages.list.showMore(
                  Math.min(PAGE_SIZE, filtered.length - shown)
                )}
              </Button>
            </Box>
          )}
        </Box>
      </Stack>
    </AiPage>
  );
};

const ellipsis = {
  overflow: 'hidden',
  textOverflow: 'ellipsis',
  whiteSpace: 'nowrap',
} as const;

const RunRow: FC<{ run: AgentRunSummary; maxDuration: number }> = ({
  run,
  maxDuration,
}) => {
  const navigate = useNavigate();
  const theme = useTheme();
  const start = new Date(run.startMs);
  const open = () => navigate(agentRunUrl(run.traceId));
  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      open();
    }
  };
  const problem = needsAttention(run);
  const chips = run.tools.slice(0, MAX_CHIPS);
  const hidden = run.tools.length - chips.length;
  const mcpColor = hue(theme, 'mcp');
  const toolColor = hue(theme, 'tool');
  const subagentColor = hue(theme, 'subagent');
  const tokens = run.inputTokens + run.outputTokens;

  return (
    <Box
      role="link"
      tabIndex={0}
      onClick={open}
      onKeyDown={onKey}
      data-testid={`run-row-${run.traceId}`}
      sx={{
        display: 'grid',
        gridTemplateColumns: COLUMNS,
        gap: 1,
        alignItems: 'center',
        ...ROW_PX,
        py: 1.5,
        cursor: 'pointer',
        borderBottom: 1,
        borderColor: 'divider',
        boxShadow: problem
          ? `inset 3px 0 0 ${hue(theme, run.status === 'error' || run.status === 'blocked' ? 'error' : 'wait')}`
          : 'none',
        '&:last-of-type': { borderBottom: 0 },
        '&:hover': { bgcolor: 'action.hover' },
        '&:focus-visible': {
          outline: `2px solid ${theme.palette.primary.main}`,
          outlineOffset: -2,
        },
      }}
    >
      <Box sx={{ minWidth: 0 }}>
        <Typography
          variant="body2"
          sx={{ fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}
        >
          {format(start, isToday(start) ? 'HH:mm:ss' : 'MMM d, HH:mm')}
        </Typography>
        <Typography
          variant="caption"
          sx={{
            color: 'text.secondary',
            display: 'block',
            whiteSpace: 'nowrap',
          }}
        >
          {formatAgoShort(run.startMs)}
        </Typography>
      </Box>

      <Stack
        direction="row"
        sx={{ gap: 1.25, alignItems: 'center', minWidth: 0 }}
      >
        <AgentAvatar kind={run.kind} size={30} />
        <Box sx={{ minWidth: 0 }}>
          <Typography
            variant="body2"
            sx={{ fontWeight: 600, ...ellipsis }}
            title={run.agent}
          >
            {run.agent}
          </Typography>
          <Typography
            variant="caption"
            sx={{ color: 'text.secondary', ...ellipsis, display: 'block' }}
          >
            {Messages.kinds[run.kind]}
          </Typography>
        </Box>
      </Stack>

      <Box sx={{ minWidth: 0 }} data-testid={`run-acting-for-${run.traceId}`}>
        <Typography
          variant="body2"
          sx={{ color: runUser(run) ? undefined : 'text.secondary' }}
          title={runUser(run)}
        >
          {breakableEmail(runUser(run)) || '—'}
        </Typography>
        <Typography
          variant="caption"
          sx={{ color: 'text.secondary', ...ellipsis, display: 'block' }}
          title={[run.repo, run.team && `team ${run.team}`]
            .filter(Boolean)
            .join(' · ')}
        >
          {[run.repo, run.team && `team ${run.team}`]
            .filter(Boolean)
            .join(' · ')}
        </Typography>
      </Box>

      <Stack
        direction="row"
        sx={{
          gap: 0.5,
          flexWrap: 'wrap',
          minWidth: 0,
          maxHeight: 50,
          overflow: 'hidden',
        }}
      >
        {run.subagents.map((s, i) => (
          <Pill
            key={`sub-${s}-${i}`}
            label={s}
            icon={SmartToyOutlined}
            color={subagentColor}
            title={`Subagent ${s}`}
          />
        ))}
        {run.skills.map((s) => (
          <Pill
            key={`skill-${s}`}
            label={s}
            icon={MenuBookOutlined}
            color={toolColor}
            title={`Skill ${s}`}
          />
        ))}
        {chips.map(({ name, count }) => {
          const mcp = parseMcpToolName(name);
          return (
            <Pill
              key={name}
              label={`${toolChipName(name)}${count > 1 ? ` ×${count}` : ''}`}
              icon={mcp ? ExtensionOutlined : undefined}
              color={mcp ? mcpColor : toolColor}
              title={mcp ? `MCP ${mcp.server}: ${mcp.tool}` : name}
              outlined
            />
          );
        })}
        {hidden > 0 && (
          <Pill
            label={Messages.list.more(hidden)}
            color={theme.palette.text.secondary}
            title={run.tools
              .slice(MAX_CHIPS)
              .map((t) => `${t.name} ×${t.count}`)
              .join(', ')}
            outlined
          />
        )}
        {!run.tools.length && !run.subagents.length && (
          <Typography variant="caption" sx={{ color: 'text.secondary' }}>
            {Messages.list.noTools}
          </Typography>
        )}
      </Stack>

      <Box sx={{ minWidth: 0 }}>
        <Typography variant="body2" sx={{ fontVariantNumeric: 'tabular-nums' }}>
          {Messages.list.calls(run.modelCalls)}
        </Typography>
        <Typography
          variant="caption"
          sx={{
            color: 'text.secondary',
            display: 'block',
            fontVariantNumeric: 'tabular-nums',
          }}
          title={run.models.join(', ')}
        >
          {[tokens ? `${formatTokens(tokens)} tok` : '', formatCost(run.cost)]
            .filter(Boolean)
            .join(' · ') ||
            run.models[0] ||
            '—'}
        </Typography>
      </Box>

      <Box sx={{ minWidth: 0 }}>
        <Typography variant="body2" sx={{ fontVariantNumeric: 'tabular-nums' }}>
          {formatDuration(run.durationMs)}
        </Typography>
        <Box
          sx={{
            mt: 0.5,
            height: 4,
            borderRadius: 2,
            bgcolor: alpha(theme.palette.text.primary, 0.08),
          }}
        >
          <Box
            sx={{
              height: 4,
              borderRadius: 2,
              // Run lengths span seconds to an hour, so a log scale keeps short runs visible.
              width: `${Math.max(2, (Math.log1p(run.durationMs) / Math.log1p(maxDuration)) * 100)}%`,
              bgcolor: alpha(theme.palette.primary.main, 0.7),
            }}
          />
        </Box>
      </Box>

      <Stack sx={{ gap: 0.5, alignItems: 'flex-start', minWidth: 0 }}>
        <RunStatusPill status={run.status} />
        {(run.errors > 1 || (run.errors > 0 && run.status !== 'error')) && (
          <Typography variant="caption" sx={{ color: hue(theme, 'error') }}>
            {run.errors} {run.errors === 1 ? 'error' : 'errors'}
          </Typography>
        )}
        {run.waitedMs >= 1000 && (
          <Typography
            variant="caption"
            sx={{ color: 'text.secondary', ...ellipsis }}
          >
            waited {formatDuration(run.waitedMs)}
          </Typography>
        )}
      </Stack>
    </Box>
  );
};

import ArrowBack from '@mui/icons-material/ArrowBack';
import ContentCopy from '@mui/icons-material/ContentCopy';
import OpenInNew from '@mui/icons-material/OpenInNew';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import IconButton from '@mui/material/IconButton';
import Link from '@mui/material/Link';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { useTheme } from '@mui/material/styles';
import { isTraceId } from 'api/agentRuns';
import { Page } from 'components/page';
import { format } from 'date-fns';
import { useAgentRunSpans } from 'hooks/api/useAgentRuns';
import { agentTraceDashboardUrl, PMM_AI_AGENT_RUNS_PATH } from 'lib/constants';
import { type FC, useMemo, useState } from 'react';
import { Link as RouterLink, useParams } from 'react-router-dom';
import type { RunDetail, RunStep } from 'types/agentRuns.types';
import { Messages } from './AgentRuns.messages';
import { Kpi, KpiRow } from './components/Kpi';
import { RunStatusPill } from './components/RunStatusPill';
import { StepPanel } from './components/StepPanel';
import { StepTimeline } from './components/StepTimeline';
import {
  buildRun,
  flattenSteps,
  formatCost,
  formatDuration,
  formatTokens,
  timeBreakdown,
  toolsUsed,
} from './runs.utils';
import { AgentAvatar, hue, Pill, stepColor, stepIcon } from './runs.styles';

export const AgentRunPage: FC = () => {
  const { traceId } = useParams<{ traceId: string }>();
  const valid = isTraceId(traceId);
  const { data: spans, isLoading, error } = useAgentRunSpans(traceId);
  const run = useMemo(
    () => (spans && traceId ? buildRun(traceId, spans) : null),
    [spans, traceId]
  );
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const selected = useMemo(
    () =>
      run && selectedId
        ? (flattenSteps(run.steps).find((s) => s.id === selectedId) ?? null)
        : null,
    [run, selectedId]
  );

  return (
    <Page
      title={run ? `${run.agent} run` : Messages.run.title}
      maxWidth="full"
      surface="canvas"
      hideTitle
    >
      <Stack sx={{ gap: 2, minWidth: 0 }}>
        <Link
          component={RouterLink}
          to={PMM_AI_AGENT_RUNS_PATH}
          underline="hover"
          sx={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: 0.5,
            alignSelf: 'flex-start',
            fontSize: 14,
          }}
          data-testid="run-back"
        >
          <ArrowBack sx={{ fontSize: 18 }} />
          {Messages.run.back}
        </Link>

        {!valid && <Alert severity="error">{Messages.run.badId}</Alert>}
        {error && (
          <Alert severity="error" data-testid="run-error">
            {Messages.run.loadError}: {error.message}
          </Alert>
        )}
        {valid && isLoading && <Skeleton variant="rounded" height={220} />}
        {valid && !isLoading && !error && !run && (
          <Alert severity="info" data-testid="run-not-found">
            <strong>{Messages.run.notFound}</strong> {Messages.run.notFoundHint}
          </Alert>
        )}

        {run && (
          <>
            <RunHeader run={run} />
            {!run.hasRoot && (
              <Alert severity="info">{Messages.run.noRoot}</Alert>
            )}
            <Box
              sx={{
                display: 'grid',
                gap: 2,
                alignItems: 'start',
                gridTemplateColumns: selected
                  ? 'minmax(0, 1fr) minmax(320px, 400px)'
                  : 'minmax(0, 1fr)',
              }}
            >
              <StepTimeline
                run={run}
                selectedId={selected?.id ?? null}
                onSelect={(step: RunStep) =>
                  setSelectedId(step.id === selectedId ? null : step.id)
                }
              />
              {selected && (
                <StepPanel
                  step={selected}
                  run={run}
                  onClose={() => setSelectedId(null)}
                />
              )}
            </Box>
          </>
        )}
      </Stack>
    </Page>
  );
};

const RunHeader: FC<{ run: RunDetail }> = ({ run }) => {
  const theme = useTheme();
  const split = timeBreakdown(run);
  const tools = toolsUsed(run.steps);
  const start = new Date(run.startUs / 1000);
  const durationMs = (run.endUs - run.startUs) / 1000;
  const segments = [
    { key: 'model', share: split.model, color: hue(theme, 'model') },
    { key: 'tools', share: split.tools, color: hue(theme, 'tool') },
    { key: 'wait', share: split.wait, color: hue(theme, 'wait') },
    {
      key: 'other',
      share: split.other,
      color: theme.palette.action.disabledBackground,
    },
  ] as const;

  return (
    <Box
      sx={{
        borderRadius: 2,
        border: 1,
        borderColor: 'divider',
        bgcolor: 'background.paper',
        p: 2.5,
      }}
      data-testid="run-header"
    >
      <Stack direction="row" sx={{ gap: 2, alignItems: 'flex-start' }}>
        <AgentAvatar kind={run.kind} size={44} />
        <Box sx={{ minWidth: 0, flex: 1 }}>
          <Stack
            direction="row"
            sx={{ gap: 1.25, alignItems: 'center', flexWrap: 'wrap' }}
          >
            <Typography
              variant="h5"
              sx={{ fontWeight: 600 }}
              data-testid="run-agent"
            >
              {run.agent}
            </Typography>
            <RunStatusPill status={run.status} />
          </Stack>
          <Typography
            variant="body2"
            sx={{ color: 'text.secondary', mt: 0.5 }}
            data-testid="run-meta"
          >
            {[
              Messages.kinds[run.kind],
              run.person,
              run.repo,
              run.team && `team ${run.team}`,
              `${Messages.run.started} ${format(start, 'MMM d, HH:mm:ss')}`,
            ]
              .filter(Boolean)
              .join(' · ')}
          </Typography>
        </Box>
        <Stack
          direction="row"
          sx={{ alignItems: 'center', gap: 0.5, flexShrink: 0 }}
        >
          <Typography
            variant="caption"
            sx={{ color: 'text.secondary', fontFamily: 'monospace' }}
          >
            {Messages.run.traceId} {run.traceId.slice(0, 12)}…
          </Typography>
          <Tooltip title={Messages.run.copy}>
            <IconButton
              size="small"
              aria-label={Messages.run.copy}
              onClick={() => navigator.clipboard?.writeText(run.traceId)}
            >
              <ContentCopy sx={{ fontSize: 16 }} />
            </IconButton>
          </Tooltip>
          <Tooltip title={Messages.run.rawTrace}>
            <IconButton
              size="small"
              component={RouterLink}
              to={agentTraceDashboardUrl(run.traceId)}
              aria-label={Messages.run.rawTrace}
            >
              <OpenInNew sx={{ fontSize: 16 }} />
            </IconButton>
          </Tooltip>
        </Stack>
      </Stack>

      <Box sx={{ mt: 2.5 }}>
        <KpiRow min={100}>
          <Kpi
            label={Messages.run.kpis.duration}
            value={formatDuration(durationMs)}
            testId="run-kpi-duration"
          />
          <Kpi
            label={Messages.run.kpis.modelCalls}
            value={run.modelCalls}
            testId="run-kpi-model"
          />
          <Kpi
            label={Messages.run.kpis.toolCalls}
            value={run.toolCalls}
            testId="run-kpi-tools"
          />
          {run.subagents > 0 && (
            <Kpi label={Messages.run.kpis.subagents} value={run.subagents} />
          )}
          <Kpi
            label={Messages.run.kpis.tokens}
            value={formatTokens(run.inputTokens + run.outputTokens)}
            hint={Messages.run.tokensHint(
              run.inputTokens.toLocaleString('en-US'),
              run.outputTokens.toLocaleString('en-US'),
              run.cacheReadTokens
                ? run.cacheReadTokens.toLocaleString('en-US')
                : ''
            )}
            testId="run-kpi-tokens"
          />
          <Kpi
            label={Messages.run.kpis.cost}
            value={formatCost(run.cost) || '—'}
            testId="run-kpi-cost"
          />
          {run.waitedMs >= 1000 && (
            <Kpi
              label={Messages.run.kpis.waited}
              hint={Messages.run.waitedHint}
              value={formatDuration(run.waitedMs)}
              color={hue(theme, 'wait')}
            />
          )}
          <Kpi
            label={Messages.run.kpis.errors}
            value={run.errors}
            color={run.errors ? hue(theme, 'error') : undefined}
            testId="run-kpi-errors"
          />
        </KpiRow>
      </Box>

      <Box
        sx={{
          mt: 2.5,
          display: 'grid',
          gap: 3,
          gridTemplateColumns: {
            xs: '1fr',
            md: 'minmax(260px, 1fr) minmax(0, 1.6fr)',
          },
        }}
      >
        <Box>
          <Typography
            variant="caption"
            sx={{ color: 'text.secondary', fontWeight: 600 }}
          >
            {Messages.run.timeSplit}
          </Typography>
          <Box
            sx={{
              display: 'flex',
              height: 10,
              borderRadius: 5,
              overflow: 'hidden',
              mt: 1,
            }}
          >
            {segments.map(
              (s) =>
                s.share > 0 && (
                  <Box
                    key={s.key}
                    sx={{ width: `${s.share * 100}%`, bgcolor: s.color }}
                  />
                )
            )}
          </Box>
          <Stack direction="row" sx={{ gap: 2, mt: 1, flexWrap: 'wrap' }}>
            {segments.map(
              (s) =>
                s.share >= 0.005 && (
                  <Stack
                    key={s.key}
                    direction="row"
                    sx={{ gap: 0.75, alignItems: 'center' }}
                  >
                    <Box
                      sx={{
                        width: 8,
                        height: 8,
                        borderRadius: '50%',
                        bgcolor: s.color,
                      }}
                    />
                    <Typography
                      variant="caption"
                      sx={{ color: 'text.secondary' }}
                    >
                      {Messages.run.split[s.key]}{' '}
                      <Box
                        component="span"
                        sx={{ color: 'text.primary', fontWeight: 600 }}
                      >
                        {Math.round(s.share * 100)}%
                      </Box>
                    </Typography>
                  </Stack>
                )
            )}
          </Stack>
        </Box>
        {tools.length > 0 && (
          <Box sx={{ minWidth: 0 }}>
            <Typography
              variant="caption"
              sx={{ color: 'text.secondary', fontWeight: 600 }}
            >
              {Messages.run.toolsUsed}
            </Typography>
            <Stack
              direction="row"
              sx={{ gap: 0.75, mt: 1, flexWrap: 'wrap' }}
              data-testid="run-tools"
            >
              {tools.map((t) => (
                <Pill
                  key={t.label}
                  label={`${t.label}${t.count > 1 ? ` ×${t.count}` : ''}`}
                  icon={stepIcon({ kind: t.kind, label: t.label })}
                  color={stepColor(theme, {
                    kind: t.kind,
                    label: t.label,
                    error: null,
                  })}
                />
              ))}
            </Stack>
          </Box>
        )}
      </Box>

      {run.facts.length > 0 && (
        <Stack
          direction="row"
          sx={{ gap: 3, mt: 2, flexWrap: 'wrap' }}
          data-testid="run-facts"
        >
          {run.facts.map((f) => (
            <Typography
              key={f.label}
              variant="body2"
              sx={{ color: 'text.secondary' }}
            >
              {f.label}:{' '}
              <Box component="span" sx={{ color: 'text.primary' }}>
                {f.value}
              </Box>
            </Typography>
          ))}
        </Stack>
      )}
    </Box>
  );
};

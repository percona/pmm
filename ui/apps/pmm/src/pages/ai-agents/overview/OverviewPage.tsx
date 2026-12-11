import AddIcon from '@mui/icons-material/Add';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTheme } from '@mui/material/styles';
import { EmptyState } from '@percona/peak-ui';
import { Page } from 'components/page';
import { useUser } from 'contexts/user';
import { useAlerts, useOverview } from 'hooks/api/useAiControlPlane';
import { useApprovals } from 'hooks/api/useAiGovernance';
import {
  aiAgentUrl,
  PMM_AI_ALERTS_PATH,
  PMM_AI_DATA_PATH,
  PMM_AI_INVENTORY_PATH,
  PMM_AI_AGENT_RUNS_PATH,
} from 'lib/constants';
import { type FC, type ReactNode, useState } from 'react';
import { Link as RouterLink, useSearchParams } from 'react-router-dom';
import type { TopAgent } from 'types/aiControlPlane.types';
import { describeApproval } from '../aiAgents.utils';
import { AddAgentDialog } from '../components/AddAgentDialog';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { hue } from '../runs/runs.styles';
import {
  isRange,
  KindChip,
  PageIntro,
  RANGES,
  RangeToggle,
  Section,
  SeverityChip,
} from '../shared/components';
import {
  formatAgo,
  formatCount,
  formatDateTime,
  formatPercent,
  formatUsd,
  formatUsdShort,
} from '../shared/format';
import { TimeChart } from '../shared/TimeChart';
import { KpiGrid, KpiTile, SimpleTable } from '../shared/Tiles';
import { Messages } from './overview.messages';

const MAX_LIST = 5;

export const OverviewPage: FC = () => {
  const [params, setParams] = useSearchParams();
  const rangeParam = params.get('range');
  const range = isRange(rangeParam) ? rangeParam : '24h';
  const hours = RANGES[range];
  const { user } = useUser();
  const isAdmin = !!user?.isPMMAdmin;
  const theme = useTheme();
  const [adding, setAdding] = useState(false);
  const { data, isLoading, error } = useOverview(hours);
  const alerts = useAlerts('firing');
  const approvals = useApprovals();
  const pending = (approvals.data ?? [])
    .filter((a) => a.status === 'pending')
    .sort((a, b) => b.createdAt - a.createdAt);
  const firing = alerts.data ?? [];
  const noAgents =
    !!data && !data.agents.governed && !data.agents.observed && !data.runs;
  const bucketMs = hours <= 48 ? 3_600_000 : 24 * 3_600_000;

  return (
    <Page title={Messages.title} maxWidth="full" surface="canvas">
      <Stack sx={{ gap: 2.5, minWidth: 0 }} data-testid="ai-overview">
        <Stack
          direction="row"
          sx={{
            gap: 2,
            alignItems: 'center',
            justifyContent: 'space-between',
            flexWrap: 'wrap',
          }}
        >
          <PageIntro>{Messages.intro}</PageIntro>
          <RangeToggle
            value={range}
            onChange={(v) => {
              const next = new URLSearchParams(params);
              if (v === '24h') {
                next.delete('range');
              } else {
                next.set('range', v);
              }
              setParams(next, { replace: true });
            }}
          />
        </Stack>

        {error && <GovernanceErrorAlert error={error} />}

        {error && !data ? null : noAgents ? (
          <Section>
            <EmptyState
              illustration="radar"
              title={Messages.empty.title}
              description={Messages.empty.description}
              data-testid="ai-overview-empty"
              actions={
                isAdmin ? (
                  <Button
                    variant="contained"
                    startIcon={<AddIcon />}
                    onClick={() => setAdding(true)}
                  >
                    {Messages.empty.add}
                  </Button>
                ) : undefined
              }
            />
          </Section>
        ) : (
          <>
            <KpiGrid>
              <KpiTile
                label={Messages.kpis.agents}
                value={
                  data
                    ? formatCount(data.agents.governed + data.agents.observed)
                    : '—'
                }
                sub={
                  data &&
                  Messages.kpis.agentsSub(
                    data.agents.governed,
                    data.agents.observed
                  )
                }
                to={PMM_AI_INVENTORY_PATH}
                loading={isLoading}
                testId="ai-kpi-agents"
              />
              <KpiTile
                label={Messages.kpis.runs}
                value={data ? formatCount(data.runs) : '—'}
                sub={
                  data &&
                  Messages.kpis.dataActions(
                    data.dataActions.reads,
                    data.dataActions.writes
                  )
                }
                to={PMM_AI_AGENT_RUNS_PATH}
                loading={isLoading}
                testId="ai-kpi-runs"
              />
              <KpiTile
                label={Messages.kpis.errors}
                value={data ? formatCount(data.errors) : '—'}
                sub={
                  data &&
                  Messages.kpis.errorRate(
                    formatPercent(data.runs ? data.errors / data.runs : 0)
                  )
                }
                tone={
                  data && data.runs && data.errors / data.runs >= 0.1
                    ? 'error'
                    : undefined
                }
                loading={isLoading}
                testId="ai-kpi-errors"
              />
              <KpiTile
                label={Messages.kpis.cost}
                value={data ? formatUsd(data.costUsd) : '—'}
                sub={
                  data &&
                  data.costGatewayUsd !== null &&
                  data.costReportedUsd !== null
                    ? Messages.kpis.costSplit(
                        formatUsd(data.costGatewayUsd),
                        formatUsd(data.costReportedUsd)
                      )
                    : undefined
                }
                loading={isLoading}
                testId="ai-kpi-cost"
              />
              <KpiTile
                label={Messages.kpis.alerts}
                value={data ? formatCount(data.firingAlerts) : '—'}
                sub={Messages.kpis.alertsSub}
                tone={data?.firingAlerts ? 'error' : undefined}
                to={PMM_AI_ALERTS_PATH}
                loading={isLoading}
                testId="ai-kpi-alerts"
              />
              <KpiTile
                label={Messages.kpis.approvals}
                value={data ? formatCount(data.pendingApprovals) : '—'}
                sub={Messages.kpis.approvalsSub}
                tone={data?.pendingApprovals ? 'warning' : undefined}
                to={`${PMM_AI_DATA_PATH}/approvals`}
                loading={isLoading}
                testId="ai-kpi-approvals"
              />
            </KpiGrid>

            <Section
              title={Messages.chart.title}
              subtitle={Messages.chart.subtitle(Messages.ranges[range])}
              testId="ai-overview-chart"
            >
              {data && data.series.length ? (
                <TimeChart
                  testId="ai-overview-timechart"
                  times={data.series.map((p) => p.t)}
                  bucketMs={bucketMs}
                  rows={[
                    {
                      key: 'cost',
                      label: Messages.chart.cost,
                      kind: 'area',
                      color: theme.palette.primary.main,
                      values: data.series.map((p) => p.costUsd),
                      format: formatUsdShort,
                    },
                    {
                      key: 'runs',
                      label: Messages.chart.runs,
                      kind: 'bar',
                      color: hue(theme, 'mcp'),
                      values: data.series.map((p) => p.runs),
                      format: (v) => formatCount(Math.round(v)),
                      part: {
                        label: Messages.chart.errors,
                        color: hue(theme, 'error'),
                        values: data.series.map((p) => p.errors),
                      },
                    },
                  ]}
                />
              ) : (
                <Typography
                  variant="body2"
                  sx={{ color: 'text.secondary', py: 4, textAlign: 'center' }}
                >
                  {isLoading ? Messages.loading : Messages.chart.empty}
                </Typography>
              )}
            </Section>

            <Box
              sx={{
                display: 'grid',
                gap: 2.5,
                gridTemplateColumns: {
                  xs: '1fr',
                  lg: 'minmax(0, 3fr) minmax(0, 2fr)',
                },
                alignItems: 'start',
              }}
            >
              <Section
                title={Messages.top.title}
                flush
                action={
                  <Link
                    component={RouterLink}
                    to={PMM_AI_INVENTORY_PATH}
                    variant="body2"
                  >
                    {Messages.top.all}
                  </Link>
                }
              >
                <SimpleTable<TopAgent>
                  testId="ai-overview-top-agents"
                  rows={data?.topAgents ?? []}
                  rowKey={(a) => a.name}
                  empty={
                    <Typography
                      variant="body2"
                      sx={{ color: 'text.secondary' }}
                    >
                      {Messages.top.empty}
                    </Typography>
                  }
                  columns={[
                    {
                      key: 'name',
                      header: Messages.top.agent,
                      render: (a) => (
                        <Link
                          component={RouterLink}
                          to={aiAgentUrl(a.name)}
                          sx={{ fontWeight: 600 }}
                        >
                          {a.name}
                        </Link>
                      ),
                    },
                    {
                      key: 'kind',
                      header: Messages.top.kind,
                      width: 110,
                      render: (a) => <KindChip kind={a.kind} />,
                    },
                    {
                      key: 'runs',
                      header: Messages.top.runs,
                      numeric: true,
                      width: 90,
                      render: (a) => formatCount(a.runs),
                    },
                    {
                      key: 'errors',
                      header: Messages.top.errorRate,
                      numeric: true,
                      width: 90,
                      render: (a) => (
                        <Box
                          component="span"
                          sx={{
                            color:
                              a.errorRate >= 0.1 ? 'error.main' : undefined,
                          }}
                        >
                          {formatPercent(a.errorRate)}
                        </Box>
                      ),
                    },
                    {
                      key: 'cost',
                      header: Messages.top.cost,
                      numeric: true,
                      width: 100,
                      render: (a) => formatUsd(a.costUsd),
                    },
                  ]}
                />
              </Section>

              <Stack sx={{ gap: 2.5, minWidth: 0 }}>
                <Section
                  title={Messages.alerts.title}
                  flush
                  testId="ai-overview-alerts"
                  action={
                    <Link
                      component={RouterLink}
                      to={PMM_AI_ALERTS_PATH}
                      variant="body2"
                    >
                      {Messages.alerts.all}
                    </Link>
                  }
                >
                  {alerts.error ? (
                    <Box sx={{ px: 2, pb: 2 }}>
                      <GovernanceErrorAlert error={alerts.error} />
                    </Box>
                  ) : firing.length ? (
                    firing
                      .slice(0, MAX_LIST)
                      .map((a) => (
                        <ListRow
                          key={a.id}
                          left={<SeverityChip severity={a.severity} />}
                          title={a.title}
                          meta={[
                            a.agent,
                            Messages.alerts.since(formatAgo(a.startedAt)),
                          ]
                            .filter(Boolean)
                            .join(' · ')}
                          to={
                            a.agent ? aiAgentUrl(a.agent) : PMM_AI_ALERTS_PATH
                          }
                        />
                      ))
                  ) : (
                    <EmptyLine>
                      {alerts.isLoading
                        ? Messages.loading
                        : Messages.alerts.empty}
                    </EmptyLine>
                  )}
                </Section>

                <Section
                  title={Messages.approvals.title}
                  flush
                  testId="ai-overview-approvals"
                  action={
                    <Link
                      component={RouterLink}
                      to={`${PMM_AI_DATA_PATH}/approvals`}
                      variant="body2"
                    >
                      {isAdmin
                        ? Messages.approvals.review
                        : Messages.approvals.all}
                    </Link>
                  }
                >
                  {approvals.error ? (
                    <Box sx={{ px: 2, pb: 2 }}>
                      <GovernanceErrorAlert error={approvals.error} />
                    </Box>
                  ) : pending.length ? (
                    pending
                      .slice(0, MAX_LIST)
                      .map((a) => (
                        <ListRow
                          key={a.id}
                          title={
                            describeApproval(a).sql ||
                            describeApproval(a).reason
                          }
                          mono
                          meta={[
                            a.agent,
                            a.actingFor &&
                              Messages.approvals.actingFor(a.actingFor),
                            formatDateTime(a.createdAt * 1000),
                          ]
                            .filter(Boolean)
                            .join(' · ')}
                          to={`${PMM_AI_DATA_PATH}/approvals`}
                        />
                      ))
                  ) : (
                    <EmptyLine>
                      {approvals.isLoading
                        ? Messages.loading
                        : Messages.approvals.empty}
                    </EmptyLine>
                  )}
                </Section>
              </Stack>
            </Box>
          </>
        )}
      </Stack>
      {adding && <AddAgentDialog open onClose={() => setAdding(false)} />}
    </Page>
  );
};

const EmptyLine: FC<{ children: string }> = ({ children }) => (
  <Typography variant="body2" sx={{ color: 'text.secondary', px: 2, pb: 2 }}>
    {children}
  </Typography>
);

const ListRow: FC<{
  left?: ReactNode;
  title: string;
  meta: string;
  to: string;
  mono?: boolean;
}> = ({ left, title, meta, to, mono }) => (
  <Box
    component={RouterLink}
    to={to}
    sx={{
      display: 'flex',
      gap: 1.5,
      alignItems: 'center',
      px: 2,
      py: 1.25,
      color: 'inherit',
      textDecoration: 'none',
      borderTop: 1,
      borderColor: 'divider',
      '&:hover': { bgcolor: 'action.hover' },
    }}
  >
    {left && <Box sx={{ flexShrink: 0, width: 72 }}>{left}</Box>}
    <Box sx={{ minWidth: 0 }}>
      <Typography
        variant="body2"
        sx={{
          fontWeight: 600,
          overflow: 'hidden',
          textOverflow: 'ellipsis',
          whiteSpace: 'nowrap',
          ...(mono && {
            fontFamily: 'Roboto Mono, monospace',
            fontSize: 12.5,
            fontWeight: 500,
          }),
        }}
        title={title}
      >
        {title}
      </Typography>
      <Typography
        variant="caption"
        sx={{
          color: 'text.secondary',
          display: 'block',
          overflow: 'hidden',
          textOverflow: 'ellipsis',
          whiteSpace: 'nowrap',
        }}
      >
        {meta}
      </Typography>
    </Box>
  </Box>
);

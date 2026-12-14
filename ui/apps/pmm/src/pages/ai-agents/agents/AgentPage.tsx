import ArrowBack from '@mui/icons-material/ArrowBack';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Link from '@mui/material/Link';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip, EmptyState, Tooltip } from '@percona/peak-ui';
import { AiPage } from '../shared/AiPage';
import {
  useDataActions,
  useDbRoles,
  useInventory,
} from 'hooks/api/useAiControlPlane';
import { useAgentRuns } from 'hooks/api/useAgentRuns';
import { useGovernedAgents, useIdentities } from 'hooks/api/useAiGovernance';
import {
  AI_DASHBOARD_UIDS,
  agentRunUrl,
  aiDashboardUrl,
  PMM_AI_AGENT_RUNS_PATH,
  PMM_INVENTORY_AI_AGENTS_PATH,
} from 'lib/constants';
import { type FC, type ReactNode, useMemo } from 'react';
import {
  Link as RouterLink,
  useParams,
  useSearchParams,
} from 'react-router-dom';
import type { AgentRunSummary } from 'types/agentRuns.types';
import type { InventoryAgent } from 'types/aiControlPlane.types';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { RcaTab } from '../components/RcaTab';
import { ActionsTable } from '../data/ActionsTable';
import { RoleCard } from '../data/DbRolesTab';
import { RunStatusPill } from '../runs/components/RunStatusPill';
import { formatDuration } from '../runs/runs.utils';
import { AgentAvatar } from '../runs/runs.styles';
import {
  DashboardLink,
  DoorChips,
  KindChip,
  PageTabs,
  Section,
  StatusChip,
} from '../shared/components';
import {
  formatAgo,
  formatAgoShort,
  formatCount,
  formatDateTime,
  formatPercent,
  formatUsd,
} from '../shared/format';
import { Shared } from '../shared/shared.messages';
import { KpiGrid, KpiTile, SimpleTable } from '../shared/Tiles';
import { Messages } from './agent.messages';
import { AgentControls } from './AgentControls';
import { AgentPeople } from './AgentPeople';

const TABS = [
  'activity',
  'controls',
  'people',
  'data',
  'rca',
  'identity',
] as const;

type AgentTab = (typeof TABS)[number];

const RECENT_RUNS = 10;

const ChipList: FC<{ title: string; items: string[]; testId: string }> = ({
  title,
  items,
  testId,
}) => (
  <Section title={title} testId={testId}>
    {items.length ? (
      <Stack direction="row" sx={{ gap: 0.75, flexWrap: 'wrap' }}>
        {items.map((i) => (
          <Chip key={i} size="small" variant="outlined" label={i} />
        ))}
      </Stack>
    ) : (
      <Typography variant="body2" sx={{ color: 'text.secondary' }}>
        {Messages.activity.noneSeen}
      </Typography>
    )}
  </Section>
);

const Activity: FC<{ agent: InventoryAgent }> = ({ agent }) => {
  const { data, isLoading, error } = useAgentRuns('7d');
  const runs = (data ?? [])
    .filter((r) => r.agent === agent.name)
    .slice(0, RECENT_RUNS);
  const A = Messages.activity;

  return (
    <Stack sx={{ gap: 2.5 }}>
      <Section
        title={A.runs}
        flush
        testId="ai-agent-runs"
        action={
          <Link
            component={RouterLink}
            to={`${PMM_AI_AGENT_RUNS_PATH}?agent=${encodeURIComponent(agent.name)}&range=7d`}
            variant="body2"
          >
            {A.allRuns}
          </Link>
        }
      >
        {error ? (
          <Box sx={{ px: 2, pb: 2 }}>
            <Alert severity="error">{A.runsError}</Alert>
          </Box>
        ) : isLoading ? (
          <Box sx={{ px: 2, pb: 2 }}>
            <Skeleton height={120} variant="rounded" />
          </Box>
        ) : (
          <SimpleTable<AgentRunSummary>
            rows={runs}
            rowKey={(r) => r.traceId}
            empty={
              <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                {A.noRuns}
              </Typography>
            }
            columns={[
              {
                key: 'when',
                header: A.columns.when,
                width: 140,
                render: (r) => (
                  <Link
                    component={RouterLink}
                    to={agentRunUrl(r.traceId)}
                    sx={{ fontWeight: 600 }}
                  >
                    {formatDateTime(r.startMs)}
                  </Link>
                ),
              },
              {
                key: 'for',
                header: A.columns.actingFor,
                render: (r) => r.actingFor || r.person || '—',
              },
              {
                key: 'calls',
                header: A.columns.calls,
                numeric: true,
                width: 100,
                render: (r) => formatCount(r.modelCalls),
              },
              {
                key: 'duration',
                header: A.columns.duration,
                numeric: true,
                width: 90,
                render: (r) => formatDuration(r.durationMs),
              },
              {
                key: 'cost',
                header: A.columns.cost,
                numeric: true,
                width: 90,
                render: (r) => formatUsd(r.cost),
              },
              {
                key: 'outcome',
                header: A.columns.outcome,
                width: 168,
                render: (r) => <RunStatusPill status={r.status} />,
              },
            ]}
          />
        )}
      </Section>
      <Box
        sx={{
          display: 'grid',
          gap: 2.5,
          gridTemplateColumns: { xs: '1fr', md: 'repeat(3, minmax(0, 1fr))' },
        }}
      >
        <ChipList
          title={A.models}
          items={agent.models}
          testId="ai-agent-models"
        />
        <ChipList title={A.tools} items={agent.tools} testId="ai-agent-tools" />
        <ChipList
          title={A.mcp}
          items={agent.mcpServers}
          testId="ai-agent-mcp"
        />
      </Box>
    </Stack>
  );
};

const DataAccess: FC<{ agent: InventoryAgent }> = ({ agent }) => {
  const { data, isLoading, error } = useDataActions(168, agent.name);
  const roles = useDbRoles();
  const mine = (roles.data ?? []).filter((r) => r.agent === agent.name);

  return (
    <Stack sx={{ gap: 2.5 }}>
      {mine.map((r) => (
        <RoleCard key={`${r.role}-${r.database}`} role={r} />
      ))}
      <Typography variant="subtitle1" component="h2" sx={{ fontWeight: 600 }}>
        {Messages.data.actions}
      </Typography>
      {error && <GovernanceErrorAlert error={error} />}
      <ActionsTable
        tableName="ai-agent-data-actions"
        actions={data?.actions ?? []}
        isLoading={isLoading}
        hideAgent
      />
    </Stack>
  );
};

const Fact: FC<{ label: string; children: ReactNode; help?: string }> = ({
  label,
  children,
  help,
}) => (
  <Box
    sx={{
      display: 'grid',
      gridTemplateColumns: '180px minmax(0, 1fr)',
      gap: 2,
      py: 1,
      borderTop: 1,
      borderColor: 'divider',
      '&:first-of-type': { borderTop: 0 },
    }}
  >
    <Typography variant="body2" sx={{ color: 'text.secondary' }}>
      {label}
    </Typography>
    <Box sx={{ minWidth: 0 }}>
      <Typography variant="body2" sx={{ wordBreak: 'break-word' }}>
        {children}
      </Typography>
      {help && (
        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
          {help}
        </Typography>
      )}
    </Box>
  </Box>
);

const Identity: FC<{ agent: InventoryAgent }> = ({ agent }) => {
  const governed = useGovernedAgents();
  const identities = useIdentities();
  const identity = governed.data?.find((a) => a.name === agent.name)?.identity;
  const adopted = (identities.data?.identities ?? []).filter(
    (i) => i.agent === agent.name && i.status === 'adopted'
  );
  const platform = (iss: string) =>
    identities.data?.platforms.find((p) => p.issuer === iss)?.name ?? iss;
  const I = Messages.identity;

  return (
    <Stack sx={{ gap: 2.5 }} data-testid="ai-agent-identity">
      <Section>
        <Fact label={I.telemetry} help={I.telemetryHelp}>
          <Box
            component="code"
            sx={{
              fontFamily: 'Roboto Mono, monospace',
              fontSize: 14,
              color: 'text.primary',
            }}
          >
            {agent.name}
          </Box>
        </Fact>
        {identity ? (
          <>
            <Fact label={I.platform}>{platform(identity.iss)}</Fact>
            <Fact label={I.subject}>{identity.sub}</Fact>
            <Fact label={I.lastToken}>
              {formatAgo(identity.lastSeen * 1000)}
            </Fact>
          </>
        ) : (
          <Fact label={I.verified}>
            <Box component="span" sx={{ color: 'text.secondary' }}>
              {I.none}
            </Box>
          </Fact>
        )}
      </Section>
      {adopted.length > 0 && (
        <Section title={I.adopted} flush>
          <SimpleTable
            rows={adopted}
            rowKey={(i) => String(i.id)}
            empty={null}
            columns={[
              { key: 'sub', header: I.subject, render: (i) => i.sub },
              {
                key: 'iss',
                header: I.platform,
                render: (i) => platform(i.iss),
              },
              {
                key: 'seen',
                header: I.lastToken,
                width: 140,
                render: (i) => formatAgo(i.lastSeen * 1000),
              },
            ]}
          />
        </Section>
      )}
    </Stack>
  );
};

const Header: FC<{ agent: InventoryAgent }> = ({ agent }) => (
  <Box
    sx={{
      borderRadius: 2,
      border: 1,
      borderColor: 'divider',
      bgcolor: 'background.paper',
      p: 2.5,
    }}
    data-testid="ai-agent-header"
  >
    <Stack direction="row" sx={{ gap: 2, alignItems: 'flex-start' }}>
      <AgentAvatar
        kind={agent.framework === 'Claude Code' ? 'claude-code' : 'agent'}
        size={44}
      />
      <Box sx={{ minWidth: 0, flex: 1 }}>
        <Stack
          direction="row"
          sx={{ gap: 1.25, alignItems: 'center', flexWrap: 'wrap' }}
        >
          <Typography
            variant="h5"
            sx={{ fontWeight: 600 }}
            data-testid="ai-agent-name"
          >
            {agent.name}
          </Typography>
          <KindChip kind={agent.kind} testId="ai-agent-kind" />
          <StatusChip status={agent.status} testId="ai-agent-header-status" />
          {agent.verified ? (
            <Tooltip title={Messages.verifiedHelp}>
              <Chip
                size="small"
                variant="outlined"
                color="success"
                label={Messages.verified}
                data-testid="ai-agent-verified"
              />
            </Tooltip>
          ) : (
            <Typography variant="caption" sx={{ color: 'text.secondary' }}>
              {Messages.notVerified}
            </Typography>
          )}
        </Stack>
        {agent.description && (
          <Typography variant="body2" sx={{ mt: 0.5 }}>
            {agent.description}
          </Typography>
        )}
        <Typography
          variant="body2"
          sx={{ color: 'text.secondary', mt: 0.5 }}
          data-testid="ai-agent-meta"
        >
          {[
            agent.owner
              ? `${Messages.owner}: ${agent.owner}`
              : Messages.noOwner,
            agent.team && `${Messages.team}: ${agent.team}`,
            agent.framework && `${Messages.framework}: ${agent.framework}`,
          ]
            .filter(Boolean)
            .map((part, i) => (
              <Box component="span" key={part} sx={{ whiteSpace: 'nowrap' }}>
                {i > 0 && ' · '}
                {part}
              </Box>
            ))}
        </Typography>
      </Box>
      <Box sx={{ flexShrink: 0, display: { xs: 'none', md: 'block' } }}>
        <DoorChips doors={agent.doors} name={agent.name} />
      </Box>
    </Stack>
  </Box>
);

export const AgentPage: FC = () => {
  const { name = '' } = useParams<{ name: string }>();
  const [params, setParams] = useSearchParams();
  const tabParam = params.get('tab') as AgentTab | null;
  const tab: AgentTab =
    tabParam && TABS.includes(tabParam) ? tabParam : 'activity';
  const { data, isLoading, error } = useInventory();
  const agent = useMemo(() => data?.find((a) => a.name === name), [data, name]);
  const used =
    agent && agent.budgetUsd && agent.spendUsd != null
      ? agent.spendUsd / agent.budgetUsd
      : null;

  return (
    <AiPage title={agent?.name ?? name} hideTitle>
      <Stack sx={{ gap: 2.5, minWidth: 0 }} data-testid="ai-agent-page">
        <Stack
          direction="row"
          sx={{ alignItems: 'center', justifyContent: 'space-between', gap: 2 }}
        >
          <Button
            component={RouterLink}
            to={PMM_INVENTORY_AI_AGENTS_PATH}
            startIcon={<ArrowBack />}
            size="small"
            variant="text"
          >
            {Messages.back}
          </Button>
          <DashboardLink
            to={aiDashboardUrl(AI_DASHBOARD_UIDS.details, { agent: name })}
            testId="ai-agent-dashboard-link"
          >
            {Shared.dashboards.agentDetails}
          </DashboardLink>
        </Stack>
        {error && <GovernanceErrorAlert error={error} />}
        {isLoading && <Skeleton variant="rounded" height={120} />}
        {!isLoading && !error && !agent && (
          <Section>
            <EmptyState
              illustration="nothing-found"
              title={Messages.notFound(name)}
              description={Messages.notFoundHint}
              data-testid="ai-agent-not-found"
            />
          </Section>
        )}
        {agent && (
          <>
            <Header agent={agent} />
            <KpiGrid min={128}>
              <KpiTile
                label={Messages.kpis.runs}
                value={formatCount(agent.runs)}
                testId="ai-agent-kpi-runs"
              />
              <KpiTile
                label={Messages.kpis.failed}
                value={formatPercent(agent.errorRate)}
                sub={Messages.kpis.failedRuns(agent.errors)}
                tone={agent.errorRate >= 0.1 ? 'error' : undefined}
              />
              <KpiTile
                label={Messages.kpis.cost}
                value={formatUsd(agent.costUsd)}
              />
              <KpiTile
                label={Messages.kpis.budget}
                value={used !== null ? formatPercent(used) : '—'}
                sub={
                  used !== null
                    ? Messages.kpis.budgetSub(
                        formatUsd(agent.spendUsd),
                        formatUsd(agent.budgetUsd)
                      )
                    : agent.doors.gateway
                      ? Messages.kpis.noBudget
                      : Messages.kpis.noGateway
                }
                tone={
                  used !== null && used >= 1
                    ? 'error'
                    : used !== null && used >= 0.8
                      ? 'warning'
                      : undefined
                }
              />
              <KpiTile
                label={Messages.kpis.people}
                value={formatCount(agent.actingForUsers)}
                sub={Messages.kpis.peopleSub}
              />
              <KpiTile
                label={Messages.kpis.lastSeen}
                value={formatAgoShort(agent.lastSeen)}
              />
            </KpiGrid>
            <PageTabs<AgentTab>
              testId="ai-agent-tabs"
              value={tab}
              onChange={(v) =>
                setParams(v === 'activity' ? {} : { tab: v }, { replace: true })
              }
              tabs={TABS.map((value) => ({
                value,
                label: Messages.tabs[value],
              }))}
            />
            {tab === 'activity' && <Activity agent={agent} />}
            {tab === 'controls' && <AgentControls agent={agent} />}
            {tab === 'people' && <AgentPeople agent={agent} />}
            {tab === 'data' && <DataAccess agent={agent} />}
            {tab === 'rca' && <RcaTab agent={agent.name} />}
            {tab === 'identity' && <Identity agent={agent} />}
          </>
        )}
      </Stack>
    </AiPage>
  );
};

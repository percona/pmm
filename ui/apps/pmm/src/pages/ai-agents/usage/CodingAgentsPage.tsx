import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import Typography from '@mui/material/Typography';
import { useTheme } from '@mui/material/styles';
import { EmptyState, Table, type MRT_ColumnDef } from '@percona/peak-ui';
import { Page } from 'components/page';
import { useCodingUsage } from 'hooks/api/useAiControlPlane';
import { type FC, useMemo } from 'react';
import { useSearchParams } from 'react-router-dom';
import type { UsagePerson } from 'types/aiControlPlane.types';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { hue } from '../runs/runs.styles';
import { numberColumn, PageIntro, Section } from '../shared/components';
import {
  formatCompact,
  formatCount,
  formatMinutes,
  formatUsd,
  formatUsdShort,
} from '../shared/format';
import { TimeChart } from '../shared/TimeChart';
import { BarList, KpiGrid, KpiTile, SimpleTable } from '../shared/Tiles';
import { Messages } from './usage.messages';

const DAYS = [7, 30, 90];

const TOP = 8;

export const CodingAgentsPage: FC = () => {
  const [params, setParams] = useSearchParams();
  const daysParam = Number(params.get('days'));
  const days = DAYS.includes(daysParam) ? daysParam : 30;
  const { data, isLoading, error } = useCodingUsage(days);
  const theme = useTheme();
  const people = useMemo(
    () => [...(data?.people ?? [])].sort((a, b) => b.costUsd - a.costUsd),
    [data]
  );
  const sum = (f: (p: UsagePerson) => number) =>
    people.reduce((n, p) => n + f(p), 0);
  const empty =
    !!data && !people.length && !data.series.some((p) => p.sessions);

  const columns = useMemo<MRT_ColumnDef<UsagePerson>[]>(
    () => [
      {
        accessorKey: 'user',
        header: Messages.people.person,
        size: 220,
        grow: true,
        Cell: ({ row: { original } }) => (
          <Typography
            variant="body2"
            sx={{
              fontWeight: 600,
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
            }}
            title={original.user}
          >
            {original.user}
          </Typography>
        ),
      },
      {
        accessorKey: 'team',
        header: Messages.people.team,
        size: 130,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Typography
            variant="body2"
            sx={{
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
            }}
            title={original.team}
          >
            {original.team || '—'}
          </Typography>
        ),
      },
      numberColumn<UsagePerson>({
        accessorKey: 'sessions',
        header: Messages.people.sessions,
        size: 84,
        Cell: ({ row: { original } }) => formatCount(original.sessions),
      }),
      numberColumn<UsagePerson>({
        accessorKey: 'activeMinutes',
        header: Messages.people.active,
        size: 80,
        Cell: ({ row: { original } }) => formatMinutes(original.activeMinutes),
      }),
      numberColumn<UsagePerson>({
        accessorKey: 'tokens',
        header: Messages.people.tokens,
        size: 84,
        Cell: ({ row: { original } }) => formatCompact(original.tokens),
      }),
      numberColumn<UsagePerson>({
        accessorKey: 'linesAdded',
        header: Messages.people.lines,
        size: 120,
        Cell: ({ row: { original } }) => formatCount(original.linesAdded),
      }),
      numberColumn<UsagePerson>({
        accessorKey: 'commits',
        header: Messages.people.commits,
        size: 84,
        Cell: ({ row: { original } }) => formatCount(original.commits),
      }),
      numberColumn<UsagePerson>({
        accessorKey: 'costUsd',
        header: Messages.people.cost,
        size: 96,
        Cell: ({ row: { original } }) => formatUsd(original.costUsd),
      }),
    ],
    []
  );

  return (
    <Page title={Messages.title} maxWidth="full" surface="canvas">
      <Stack sx={{ gap: 2.5, minWidth: 0 }} data-testid="ai-coding-agents">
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
          <ToggleButtonGroup
            size="small"
            exclusive
            value={days}
            onChange={(_, v: number | null) =>
              v &&
              setParams(v === 30 ? {} : { days: String(v) }, { replace: true })
            }
            aria-label={Messages.range}
            data-testid="ai-usage-days"
          >
            {DAYS.map((d) => (
              <ToggleButton key={d} value={d} sx={{ px: 1.75 }}>
                {Messages.days(d)}
              </ToggleButton>
            ))}
          </ToggleButtonGroup>
        </Stack>

        {error && <GovernanceErrorAlert error={error} />}

        {empty ? (
          <Section>
            <EmptyState
              illustration="radar"
              title={Messages.empty.title}
              description={Messages.empty.description}
              data-testid="ai-usage-empty"
            />
          </Section>
        ) : (
          <>
            <KpiGrid>
              <KpiTile
                label={Messages.kpis.cost}
                value={formatUsd(sum((p) => p.costUsd))}
                loading={isLoading}
                testId="ai-usage-cost"
              />
              <KpiTile
                label={Messages.kpis.people}
                value={formatCount(people.length)}
                sub={Messages.kpis.teams(data?.teams.length ?? 0)}
                loading={isLoading}
              />
              <KpiTile
                label={Messages.kpis.sessions}
                value={formatCount(sum((p) => p.sessions))}
                loading={isLoading}
              />
              <KpiTile
                label={Messages.kpis.active}
                value={formatMinutes(sum((p) => p.activeMinutes))}
                loading={isLoading}
              />
              <KpiTile
                label={Messages.kpis.lines}
                value={formatCount(sum((p) => p.linesAdded))}
                loading={isLoading}
              />
              <KpiTile
                label={Messages.kpis.commits}
                value={formatCount(sum((p) => p.commits))}
                loading={isLoading}
              />
            </KpiGrid>

            <Section
              title={Messages.chart.title}
              subtitle={Messages.chart.subtitle}
            >
              {data?.series.length ? (
                <TimeChart
                  testId="ai-usage-chart"
                  times={data.series.map((p) => p.t)}
                  bucketMs={24 * 3_600_000}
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
                      key: 'sessions',
                      label: Messages.chart.sessions,
                      kind: 'bar',
                      color: hue(theme, 'mcp'),
                      values: data.series.map((p) => p.sessions),
                      format: (v) => formatCount(Math.round(v)),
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

            <Stack sx={{ gap: 1 }}>
              <Typography
                variant="subtitle1"
                component="h2"
                sx={{ fontWeight: 600 }}
              >
                {Messages.people.title}
              </Typography>
              <Table
                tableName="ai-usage-people"
                columns={columns}
                data={people}
                getRowId={(p) => p.user}
                state={{ isLoading }}
                layoutMode="grid"
                enableTopToolbar={false}
                enableColumnActions={false}
                enableColumnFilters={false}
                enableGlobalFilter={false}
                enableSorting={false}
                initialState={{ pagination: { pageIndex: 0, pageSize: 10 } }}
                noDataMessage={Messages.people.empty}
              />
            </Stack>

            <Box
              sx={{
                display: 'grid',
                gap: 2.5,
                gridTemplateColumns: { xs: '1fr', lg: '1fr 1fr' },
                alignItems: 'start',
              }}
            >
              <Section
                title={Messages.teams.title}
                flush
                testId="ai-usage-teams"
              >
                <SimpleTable
                  rows={data?.teams ?? []}
                  rowKey={(t) => t.team}
                  empty={
                    <Typography
                      variant="body2"
                      sx={{ color: 'text.secondary' }}
                    >
                      {Messages.teams.empty}
                    </Typography>
                  }
                  columns={[
                    {
                      key: 'team',
                      header: Messages.teams.team,
                      render: (t) => t.team || Messages.teams.none,
                    },
                    {
                      key: 'people',
                      header: Messages.teams.people,
                      numeric: true,
                      width: 90,
                      render: (t) => formatCount(t.people),
                    },
                    {
                      key: 'cost',
                      header: Messages.teams.cost,
                      numeric: true,
                      width: 110,
                      render: (t) => formatUsd(t.costUsd),
                    },
                  ]}
                />
              </Section>
              <Section
                title={Messages.repos.title}
                flush
                testId="ai-usage-repos"
              >
                <SimpleTable
                  rows={data?.repos ?? []}
                  rowKey={(r) => r.repo}
                  empty={
                    <Typography
                      variant="body2"
                      sx={{ color: 'text.secondary' }}
                    >
                      {Messages.repos.empty}
                    </Typography>
                  }
                  columns={[
                    {
                      key: 'repo',
                      header: Messages.repos.repo,
                      render: (r) => (
                        <Box
                          component="span"
                          sx={{
                            fontFamily: 'Roboto Mono, monospace',
                            fontSize: 13,
                          }}
                        >
                          {r.repo}
                        </Box>
                      ),
                    },
                    {
                      key: 'people',
                      header: Messages.repos.people,
                      numeric: true,
                      width: 90,
                      render: (r) => formatCount(r.people),
                    },
                    {
                      key: 'cost',
                      header: Messages.repos.cost,
                      numeric: true,
                      width: 110,
                      render: (r) => formatUsd(r.costUsd),
                    },
                  ]}
                />
              </Section>
            </Box>

            <Box
              sx={{
                display: 'grid',
                gap: 2.5,
                gridTemplateColumns: {
                  xs: '1fr',
                  md: 'repeat(2, minmax(0, 1fr))',
                  xl: 'repeat(4, minmax(0, 1fr))',
                },
                alignItems: 'start',
              }}
            >
              <Section title={Messages.models}>
                <BarList
                  empty={Messages.noneSeen}
                  items={(data?.models ?? []).slice(0, TOP).map((m) => ({
                    key: m.model,
                    name: m.model,
                    value: m.costUsd,
                    label: formatUsd(m.costUsd),
                  }))}
                />
              </Section>
              {(['tools', 'skills', 'mcp'] as const).map((k) => (
                <Section key={k} title={Messages[k]} testId={`ai-usage-${k}`}>
                  <BarList
                    empty={Messages.noneSeen}
                    color={hue(theme, k === 'mcp' ? 'mcp' : 'tool')}
                    items={(data?.[k] ?? []).slice(0, TOP).map((t) => ({
                      key: t.name,
                      name: t.name,
                      value: t.calls,
                      label: Messages.calls(t.calls),
                    }))}
                  />
                </Section>
              ))}
            </Box>
          </>
        )}
      </Stack>
    </Page>
  );
};

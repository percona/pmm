import CheckOutlined from '@mui/icons-material/CheckOutlined';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import Typography from '@mui/material/Typography';
import { Chip, EmptyState, Table, type MRT_ColumnDef } from '@percona/peak-ui';
import { AiPage } from '../shared/AiPage';
import { useUser } from 'contexts/user';
import { useAckAlert, useAlerts } from 'hooks/api/useAiControlPlane';
import { aiAgentUrl, PMM_AI_SETTINGS_PATH } from 'lib/constants';
import { enqueueSnackbar } from 'notistack';
import { type FC, useMemo } from 'react';
import { Link as RouterLink, useSearchParams } from 'react-router-dom';
import type { AgentAlert } from 'types/aiControlPlane.types';
import { governanceErrorMessage } from '../aiAgents.utils';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { AdminOnly, PageIntro, SeverityChip } from '../shared/components';
import { formatAgoShort, formatDateTime } from '../shared/format';
import { Messages } from './alerts.messages';

const SEVERITY_RANK = { critical: 0, warning: 1, info: 2 };

export const AlertsPage: FC = () => {
  const [params, setParams] = useSearchParams();
  // "all" is the earlier name of the resolved view.
  const view: 'firing' | 'resolved' = ['resolved', 'all'].includes(
    params.get('state') ?? ''
  )
    ? 'resolved'
    : 'firing';
  const { user } = useUser();
  const isAdmin = !!user?.isPMMAdmin;
  const { data, isLoading, error } = useAlerts(
    view === 'firing' ? 'firing' : 'all'
  );
  const { mutate, isPending } = useAckAlert();
  const rows = useMemo(
    () =>
      (data ?? [])
        .filter((a) => a.state === view)
        .sort((a, b) =>
          view === 'firing'
            ? b.startedAt - a.startedAt
            : (b.resolvedAt ?? 0) - (a.resolvedAt ?? 0)
        ),
    [data, view]
  );

  const columns = useMemo<MRT_ColumnDef<AgentAlert>[]>(
    () => [
      {
        id: 'severity',
        accessorFn: (a) => SEVERITY_RANK[a.severity],
        header: Messages.columns.severity,
        size: 96,
        grow: false,
        Cell: ({ row: { original } }) => (
          <SeverityChip severity={original.severity} />
        ),
      },
      {
        accessorKey: 'title',
        header: Messages.columns.alert,
        size: 230,
        grow: true,
        Cell: ({ row: { original } }) => (
          <Box sx={{ minWidth: 0 }}>
            <Typography variant="body2" sx={{ fontWeight: 600 }}>
              {original.title}
            </Typography>
            <Typography
              variant="caption"
              sx={{ color: 'text.secondary', display: 'block' }}
            >
              {[Messages.rules[original.rule], original.detail]
                .filter(Boolean)
                .join(' · ')}
            </Typography>
          </Box>
        ),
      },
      {
        accessorKey: 'agent',
        header: Messages.columns.agent,
        size: 140,
        grow: false,
        Cell: ({ row: { original } }) =>
          original.agent ? (
            <Link
              component={RouterLink}
              to={aiAgentUrl(original.agent)}
              variant="body2"
              sx={{ fontWeight: 600 }}
            >
              {original.agent}
            </Link>
          ) : (
            '—'
          ),
      },
      {
        accessorKey: 'startedAt',
        header: Messages.columns.started,
        size: 128,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Box>
            <Typography
              variant="body2"
              sx={{ fontVariantNumeric: 'tabular-nums', whiteSpace: 'nowrap' }}
            >
              {formatDateTime(original.startedAt)}
            </Typography>
            <Typography
              variant="caption"
              sx={{
                color: 'text.secondary',
                display: 'block',
                whiteSpace: 'nowrap',
              }}
            >
              {formatAgoShort(original.startedAt)}
            </Typography>
          </Box>
        ),
      },
      {
        accessorKey: 'state',
        header: Messages.columns.state,
        size: 120,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Box>
            <Chip
              size="small"
              variant={original.state === 'firing' ? 'filled' : 'outlined'}
              color={original.state === 'firing' ? 'error' : 'default'}
              label={Messages.state[original.state]}
            />
            {original.resolvedAt && (
              <Typography
                variant="caption"
                sx={{
                  color: 'text.secondary',
                  display: 'block',
                  whiteSpace: 'nowrap',
                }}
              >
                {formatDateTime(original.resolvedAt)}
              </Typography>
            )}
          </Box>
        ),
      },
      {
        id: 'ack',
        accessorFn: (a) => a.acknowledgedBy,
        header: Messages.columns.acknowledged,
        size: 150,
        grow: false,
        Cell: ({ row: { original } }) =>
          original.acknowledgedBy ? (
            <Stack
              direction="row"
              sx={{ gap: 0.5, alignItems: 'center', color: 'text.secondary' }}
            >
              <CheckOutlined sx={{ fontSize: 16 }} />
              <Typography variant="body2">
                {Messages.ackedBy(original.acknowledgedBy)}
              </Typography>
            </Stack>
          ) : isAdmin && original.state === 'firing' ? (
            <Button
              size="small"
              variant="outlined"
              disabled={isPending}
              data-testid={`ai-alert-ack-${original.id}`}
              onClick={() =>
                mutate(original.id, {
                  onSuccess: () =>
                    enqueueSnackbar(Messages.acked(original.title), {
                      variant: 'success',
                    }),
                  onError: (e) =>
                    enqueueSnackbar(governanceErrorMessage(e), {
                      variant: 'error',
                    }),
                })
              }
            >
              {Messages.ack}
            </Button>
          ) : (
            <Typography variant="body2" sx={{ color: 'text.secondary' }}>
              —
            </Typography>
          ),
      },
    ],
    [isAdmin, isPending, mutate]
  );

  return (
    <AiPage title={Messages.title}>
      <Stack sx={{ gap: 2.5, minWidth: 0 }} data-testid="ai-alerts">
        <PageIntro>{Messages.intro}</PageIntro>
        <Stack
          direction="row"
          sx={{ gap: 2, alignItems: 'center', flexWrap: 'wrap' }}
        >
          <ToggleButtonGroup
            size="small"
            exclusive
            value={view}
            onChange={(_, v: string | null) =>
              v &&
              setParams(v === 'firing' ? {} : { state: v }, { replace: true })
            }
            data-testid="ai-alerts-state"
          >
            <ToggleButton
              value="firing"
              sx={{ px: 1.75 }}
              data-testid="ai-alerts-firing"
            >
              {Messages.firing}
            </ToggleButton>
            <ToggleButton
              value="resolved"
              sx={{ px: 1.75 }}
              data-testid="ai-alerts-resolved"
            >
              {Messages.resolved}
            </ToggleButton>
          </ToggleButtonGroup>
          <Box sx={{ flex: 1 }} />
          {isAdmin ? (
            <Link
              component={RouterLink}
              to={`${PMM_AI_SETTINGS_PATH}#alerts`}
              variant="body2"
            >
              {Messages.thresholds}
            </Link>
          ) : (
            <AdminOnly>{Messages.viewer}</AdminOnly>
          )}
        </Stack>
        {error && <GovernanceErrorAlert error={error} />}
        <Table
          tableName="ai-alerts"
          columns={columns}
          data={rows}
          getRowId={(a) => a.id}
          state={{ isLoading }}
          layoutMode="grid"
          enableTopToolbar={false}
          enableColumnActions={false}
          enableColumnFilters={false}
          enableGlobalFilter={false}
          enableSorting={false}
          initialState={{ pagination: { pageIndex: 0, pageSize: 25 } }}
          emptyState={
            <EmptyState
              size="small"
              illustration="nothing-found"
              title={
                view === 'firing'
                  ? Messages.emptyFiring
                  : Messages.emptyResolved
              }
              description={Messages.emptyHint}
              data-testid="ai-alerts-empty"
            />
          }
        />
      </Stack>
    </AiPage>
  );
};

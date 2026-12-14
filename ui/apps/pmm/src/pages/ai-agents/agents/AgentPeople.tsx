import BlockOutlined from '@mui/icons-material/BlockOutlined';
import LockOpenOutlined from '@mui/icons-material/LockOpenOutlined';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip, Tooltip } from '@percona/peak-ui';
import { useUser } from 'contexts/user';
import {
  useAgentMembers,
  useGovernedAgents,
  useMemberAction,
} from 'hooks/api/useAiGovernance';
import { enqueueSnackbar } from 'notistack';
import type { FC } from 'react';
import type { InventoryAgent } from 'types/aiControlPlane.types';
import type { AgentMember } from 'types/aiGovernance.types';
import { governanceErrorMessage } from '../aiAgents.utils';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { AdminOnly, Section } from '../shared/components';
import {
  formatAgoShort,
  formatCount,
  formatDateTime,
  formatUsd,
} from '../shared/format';
import { SimpleTable, type SimpleColumn } from '../shared/Tiles';
import { Messages } from './agent.messages';

const M = Messages.people;

const StatusCell: FC<{ m: AgentMember; agentBlocked: boolean }> = ({
  m,
  agentBlocked,
}) => {
  if (m.blocked) {
    const chip = <Chip size="small" color="error" label={M.status.blocked} />;
    return m.changedBy ? (
      <Tooltip title={M.blockedBy(m.changedBy, formatDateTime(m.changedAt))}>
        <span>{chip}</span>
      </Tooltip>
    ) : (
      chip
    );
  }
  if (agentBlocked) {
    return <Chip size="small" color="warning" label={M.status.agentBlocked} />;
  }
  return (
    <Chip
      size="small"
      color={m.hasKey ? 'success' : 'default'}
      label={m.hasKey ? M.status.active : M.status.noKey}
    />
  );
};

export const AgentPeople: FC<{ agent: InventoryAgent }> = ({ agent }) => {
  const { user } = useUser();
  const isAdmin = !!user?.isPMMAdmin;
  const governed = useGovernedAgents();
  const record = governed.data?.find((a) => a.name === agent.name);
  const { data, isLoading, error } = useAgentMembers(agent.name);
  const { mutate, isPending, variables } = useMemberAction(agent.name);

  if (!governed.isLoading && !record) {
    return (
      <Alert severity="info" data-testid="ai-people-not-governed">
        {M.notGoverned}
      </Alert>
    );
  }

  const change = (email: string, blocked: boolean) =>
    mutate(
      { email, blocked },
      {
        onSuccess: ({ gateway }) =>
          gateway.startsWith('ok') || gateway.startsWith('n/a')
            ? enqueueSnackbar(
                blocked ? M.blockedDone(email) : M.unblockedDone(email),
                { variant: 'success' }
              )
            : enqueueSnackbar(M.gatewayFailed(gateway), { variant: 'warning' }),
        onError: (e) =>
          enqueueSnackbar(governanceErrorMessage(e), { variant: 'error' }),
      }
    );

  const columns: SimpleColumn<AgentMember>[] = [
    {
      key: 'email',
      header: M.columns.person,
      width: '32%',
      render: (m) => (
        <Typography variant="body2" noWrap title={m.email}>
          {m.email}
        </Typography>
      ),
    },
    {
      key: 'lastSeen',
      header: M.columns.lastSeen,
      render: (m) =>
        m.lastSeen ? (
          <Tooltip title={formatDateTime(m.lastSeen)}>
            <span>{formatAgoShort(m.lastSeen)}</span>
          </Tooltip>
        ) : (
          <Tooltip title={M.notSeen}>
            <span>—</span>
          </Tooltip>
        ),
    },
    {
      key: 'sessions',
      header: M.columns.sessions,
      numeric: true,
      render: (m) => formatCount(m.sessions),
    },
    {
      key: 'cost',
      header: M.columns.cost,
      numeric: true,
      render: (m) => formatUsd(m.costUsd),
    },
    {
      key: 'status',
      header: M.columns.status,
      render: (m) => <StatusCell m={m} agentBlocked={!!data?.agentBlocked} />,
    },
  ];
  if (isAdmin) {
    columns.push({
      key: 'action',
      header: '',
      width: 140,
      numeric: true,
      render: (m) => {
        const busy = isPending && variables?.email === m.email;
        return m.blocked ? (
          <Button
            size="small"
            variant="outlined"
            startIcon={<LockOpenOutlined />}
            disabled={busy}
            onClick={() => change(m.email, false)}
            data-testid={`ai-people-unblock-${m.email}`}
          >
            {M.unblock}
          </Button>
        ) : (
          <Button
            size="small"
            variant="outlined"
            color="error"
            startIcon={<BlockOutlined />}
            disabled={busy}
            onClick={() => change(m.email, true)}
            data-testid={`ai-people-block-${m.email}`}
          >
            {M.block}
          </Button>
        );
      },
    });
  }

  return (
    <Stack sx={{ gap: 2.5 }} data-testid="ai-people">
      {!isAdmin && <AdminOnly />}
      {error && <GovernanceErrorAlert error={error} />}
      {data?.agentBlocked && <Alert severity="warning">{M.agentBlocked}</Alert>}
      {data?.note && <Alert severity="info">{data.note}</Alert>}
      <Section
        flush
        title={M.title}
        subtitle={M.subtitle(data?.days ?? 30)}
        testId="ai-people-table"
      >
        {isLoading ? (
          <Skeleton variant="rounded" height={120} sx={{ m: 2 }} />
        ) : (
          <SimpleTable
            columns={columns}
            rows={data?.people ?? []}
            rowKey={(m) => m.email}
            empty={
              <Typography
                variant="body2"
                sx={{ color: 'text.secondary', p: 2 }}
              >
                {M.empty}
              </Typography>
            }
          />
        )}
      </Section>
      <Typography variant="caption" sx={{ color: 'text.secondary' }}>
        {M.how}
      </Typography>
    </Stack>
  );
};

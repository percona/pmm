import BlockOutlined from '@mui/icons-material/BlockOutlined';
import Button from '@mui/material/Button';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip, Tooltip } from '@percona/peak-ui';
import { useAgentKeys } from 'hooks/api/useAiGovernance';
import type { FC } from 'react';
import type { GatewayKey } from 'types/aiGovernance.types';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { Section } from '../shared/components';
import { formatAgoShort, formatDateTime, formatUsd } from '../shared/format';
import { SimpleTable, type SimpleColumn } from '../shared/Tiles';
import { Messages } from './agent.messages';

const M = Messages.keys;

const StatusCell: FC<{ k: GatewayKey; agentBlocked: boolean }> = ({
  k,
  agentBlocked,
}) => {
  if (k.blocked) {
    const chip = <Chip size="small" color="error" label={M.status.blocked} />;
    return k.blockedBy ? (
      <Tooltip title={M.blockedBy[k.blockedBy]}>
        <span>{chip}</span>
      </Tooltip>
    ) : (
      chip
    );
  }
  if (agentBlocked) {
    return (
      <Tooltip title={M.notBlocked}>
        <span>
          <Chip size="small" color="warning" label={M.status.notBlocked} />
        </span>
      </Tooltip>
    );
  }
  return <Chip size="small" color="success" label={M.status.active} />;
};

const columns = (agentBlocked: boolean): SimpleColumn<GatewayKey>[] => [
  {
    key: 'key',
    header: M.columns.key,
    width: '28%',
    render: (k) => (
      <Stack sx={{ minWidth: 0 }}>
        <Typography variant="body2" noWrap title={k.alias}>
          {k.alias || '—'}
        </Typography>
        <Typography
          variant="caption"
          noWrap
          sx={{ color: 'text.secondary', fontFamily: 'monospace' }}
        >
          {k.team ? `${k.name} · ${M.team(k.team)}` : k.name}
        </Typography>
      </Stack>
    ),
  },
  {
    key: 'person',
    header: M.columns.person,
    width: '24%',
    render: (k) => (
      <Typography
        variant="body2"
        noWrap
        title={k.person}
        sx={{ color: k.person ? 'text.primary' : 'text.secondary' }}
      >
        {k.person || M.agentItself}
      </Typography>
    ),
  },
  {
    key: 'madeBy',
    header: M.columns.madeBy,
    render: (k) => (
      <Tooltip title={M.madeByHelp[k.issuedBy]}>
        <span>
          <Chip
            size="small"
            variant="outlined"
            color={k.issuedBy === 'pmm' ? 'default' : 'info'}
            label={M.madeBy[k.issuedBy]}
          />
        </span>
      </Tooltip>
    ),
  },
  {
    key: 'lastUsed',
    header: M.columns.lastUsed,
    render: (k) =>
      k.lastUsed ? (
        <Tooltip title={formatDateTime(k.lastUsed)}>
          <span>{formatAgoShort(k.lastUsed)}</span>
        </Tooltip>
      ) : (
        <Tooltip title={M.neverUsed}>
          <span>—</span>
        </Tooltip>
      ),
  },
  {
    key: 'spend',
    header: M.columns.spend,
    numeric: true,
    render: (k) => formatUsd(k.spendUsd),
  },
  {
    key: 'status',
    header: M.columns.status,
    render: (k) => <StatusCell k={k} agentBlocked={agentBlocked} />,
  },
];

/** The agent's gateway keys, for admins: the list is read with the gateway's admin key. */
export const AgentKeys: FC<{
  name: string;
  agentBlocked: boolean;
  /** Blocks the agent again, which reaches keys made since the last block; absent when the agent cannot be blocked. */
  onBlockRest?: () => void;
  busy?: boolean;
}> = ({ name, agentBlocked, onBlockRest, busy }) => {
  const { data, isLoading, error } = useAgentKeys(name);
  const rest = agentBlocked && !!data?.some((k) => !k.blocked) && onBlockRest;

  return (
    <Stack sx={{ gap: 1 }}>
      <Section
        flush
        title={M.title}
        subtitle={M.subtitle}
        testId="ai-keys"
        action={
          rest ? (
            <Button
              size="small"
              variant="outlined"
              color="error"
              startIcon={<BlockOutlined />}
              disabled={busy}
              onClick={onBlockRest}
              data-testid="ai-keys-block-rest"
            >
              {M.blockRest}
            </Button>
          ) : undefined
        }
      >
        {error ? (
          <Stack sx={{ p: 2 }}>
            <GovernanceErrorAlert error={error} />
          </Stack>
        ) : isLoading ? (
          <Skeleton variant="rounded" height={96} sx={{ m: 2 }} />
        ) : (
          <SimpleTable
            testId="ai-keys-table"
            columns={columns(agentBlocked)}
            rows={data ?? []}
            rowKey={(k) => k.id}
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
        {M.how(name)}
      </Typography>
    </Stack>
  );
};

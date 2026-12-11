import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip } from '@percona/peak-ui';
import { useGovernedAgents, useIdentities } from 'hooks/api/useAiGovernance';
import type { FC } from 'react';
import type { WorkloadIdentity } from 'types/aiGovernance.types';
import { DiscoveredAgents } from '../components/DiscoveredAgents';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { Section } from '../shared/components';
import { formatAgo } from '../shared/format';
import { SimpleTable } from '../shared/Tiles';
import { Messages } from './settings.messages';

const I = Messages.identity;

const STATUS_COLOR = {
  discovered: 'warning',
  adopted: 'success',
  rejected: 'default',
} as const;

export const IdentitySettings: FC<{ isAdmin: boolean }> = ({ isAdmin }) => {
  const { data, isLoading, error } = useIdentities();
  const agents = useGovernedAgents();
  const platform = (iss: string) =>
    data?.platforms.find((p) => p.issuer === iss)?.name ?? iss;

  return (
    <Stack sx={{ gap: 2.5 }} data-testid="ai-settings-identity">
      <Typography
        variant="body2"
        sx={{ color: 'text.secondary', maxWidth: 900 }}
      >
        {I.intro}
      </Typography>
      {error && <GovernanceErrorAlert error={error} />}
      {isAdmin && (
        <DiscoveredAgents
          agents={(agents.data ?? []).map(({ name }) => name)}
        />
      )}
      <Section title={I.platforms}>
        {data?.platforms.length ? (
          <Stack direction="row" sx={{ gap: 0.75, flexWrap: 'wrap' }}>
            {data.platforms.map((p) => (
              <Chip
                key={p.issuer}
                size="small"
                variant="outlined"
                label={p.name}
                title={p.issuer}
              />
            ))}
          </Stack>
        ) : (
          <Typography variant="body2" sx={{ color: 'text.secondary' }}>
            {isLoading ? '…' : I.noPlatforms}
          </Typography>
        )}
      </Section>
      <Section title={I.identities} flush>
        <SimpleTable<WorkloadIdentity>
          rows={data?.identities ?? []}
          rowKey={(i) => String(i.id)}
          empty={
            <Typography variant="body2" sx={{ color: 'text.secondary' }}>
              {isLoading ? '…' : I.empty}
            </Typography>
          }
          columns={[
            { key: 'sub', header: I.columns.sub, render: (i) => i.sub },
            {
              key: 'platform',
              header: I.columns.platform,
              width: 200,
              render: (i) => platform(i.iss),
            },
            {
              key: 'agent',
              header: I.columns.agent,
              width: 160,
              render: (i) => i.agent ?? '—',
            },
            {
              key: 'status',
              header: I.columns.status,
              width: 170,
              render: (i) => (
                <Chip
                  size="small"
                  color={STATUS_COLOR[i.status]}
                  label={I.status[i.status]}
                />
              ),
            },
            {
              key: 'seen',
              header: I.columns.lastSeen,
              width: 130,
              render: (i) => formatAgo(i.lastSeen * 1000),
            },
          ]}
        />
      </Section>
    </Stack>
  );
};

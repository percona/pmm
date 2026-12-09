import Alert from '@mui/material/Alert';
import AlertTitle from '@mui/material/AlertTitle';
import Button from '@mui/material/Button';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { useIdentities, useIdentityDecision } from 'hooks/api/useAiGovernance';
import { enqueueSnackbar } from 'notistack';
import { type FC, useState } from 'react';
import type { WorkloadIdentity } from 'types/aiGovernance.types';
import { Messages } from '../AiAgentsPage.messages';
import { formatTime, governanceErrorMessage } from '../aiAgents.utils';

const DiscoveredRow: FC<{
  identity: WorkloadIdentity;
  platform: string;
  agents: string[];
}> = ({ identity, platform, agents }) => {
  const [picked, setAgent] = useState('');
  // the nickname is only a hint; it is preselected when it names a known agent
  const hint = identity.nickname ?? '';
  const agent = picked || (agents.includes(hint) ? hint : '');
  const { mutate, isPending } = useIdentityDecision();
  const notify = {
    onError: (e: unknown) =>
      enqueueSnackbar(governanceErrorMessage(e), { variant: 'error' }),
  };

  return (
    <Stack
      direction="row"
      sx={{ gap: 2, alignItems: 'center', flexWrap: 'wrap' }}
      data-testid={`ai-identity-${identity.id}`}
    >
      <Stack sx={{ minWidth: 320 }}>
        <Typography variant="body2" sx={{ fontWeight: 600 }}>
          {identity.sub}
        </Typography>
        <Typography variant="caption" color="text.secondary">
          {Messages.agents.discovered.platform(platform)},{' '}
          {Messages.agents.discovered.seen(
            identity.seen,
            formatTime(identity.firstSeen)
          )}
        </Typography>
      </Stack>
      <TextField
        select
        size="small"
        label={Messages.agents.discovered.adoptAs}
        value={agent}
        onChange={(e) => setAgent(e.target.value)}
        sx={{ width: 200 }}
        slotProps={{
          htmlInput: { 'data-testid': `ai-identity-agent-${identity.id}` },
        }}
      >
        {agents.map((name) => (
          <MenuItem key={name} value={name}>
            {name}
          </MenuItem>
        ))}
      </TextField>
      <Button
        variant="contained"
        size="small"
        disabled={!agent || isPending}
        onClick={() =>
          mutate(
            { type: 'adopt', id: identity.id, agent },
            {
              ...notify,
              onSuccess: () =>
                enqueueSnackbar(
                  Messages.agents.discovered.adopted(identity.sub, agent),
                  { variant: 'success' }
                ),
            }
          )
        }
        data-testid={`ai-identity-adopt-${identity.id}`}
      >
        {Messages.agents.discovered.adopt}
      </Button>
      <Button
        variant="outlined"
        color="error"
        size="small"
        disabled={isPending}
        onClick={() =>
          mutate(
            { type: 'reject', id: identity.id },
            {
              ...notify,
              onSuccess: () =>
                enqueueSnackbar(
                  Messages.agents.discovered.rejected(identity.sub),
                  { variant: 'success' }
                ),
            }
          )
        }
        data-testid={`ai-identity-reject-${identity.id}`}
      >
        {Messages.agents.discovered.reject}
      </Button>
    </Stack>
  );
};

/** Identities an agent platform vouched for that no admin has adopted or rejected yet. */
export const DiscoveredAgents: FC<{ agents: string[] }> = ({ agents }) => {
  const { data } = useIdentities();
  const discovered = (data?.identities ?? []).filter(
    (i) => i.status === 'discovered'
  );

  if (!discovered.length) {
    return null;
  }

  const platformName = (iss: string) =>
    data?.platforms.find((p) => p.issuer === iss)?.name ?? iss;

  return (
    <Alert severity="info" data-testid="ai-discovered-agents">
      <AlertTitle>
        {Messages.agents.discovered.title(discovered.length)}
      </AlertTitle>
      <Typography variant="body2" sx={{ mb: 1.5 }}>
        {Messages.agents.discovered.help}
      </Typography>
      <Stack sx={{ gap: 1.5 }}>
        {discovered.map((identity) => (
          <DiscoveredRow
            key={identity.id}
            identity={identity}
            platform={platformName(identity.iss)}
            agents={agents}
          />
        ))}
      </Stack>
    </Alert>
  );
};

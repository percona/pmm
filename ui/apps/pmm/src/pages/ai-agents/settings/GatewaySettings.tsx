import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { Chip, Tooltip } from '@percona/peak-ui';
import {
  useControlPlaneSettings,
  useUpdateControlPlaneSettings,
} from 'hooks/api/useAiControlPlane';
import { enqueueSnackbar } from 'notistack';
import { type FC, useState } from 'react';
import type { ControlPlaneSettings } from 'types/aiControlPlane.types';
import { governanceErrorMessage } from '../aiAgents.utils';
import { Section } from '../shared/components';
import { Messages } from './settings.messages';

const G = Messages.gateway;

const Form: FC<{ settings: ControlPlaneSettings; isAdmin: boolean }> = ({
  settings,
  isAdmin,
}) => {
  const [url, setUrl] = useState(settings.gateway.url);
  const [key, setKey] = useState('');
  const [tested, setTested] = useState<'ok' | 'failed' | null>(null);
  const [testing, setTesting] = useState(false);
  const { mutate, isPending } = useUpdateControlPlaneSettings();
  const query = useControlPlaneSettings();
  const dirty = url !== settings.gateway.url || !!key;
  const g = settings.gateway;
  const status = !g.url ? 'none' : g.reachable ? 'ok' : 'down';

  return (
    <Box sx={{ display: 'grid', gap: 2.5, gridTemplateColumns: { xs: '1fr', lg: 'minmax(0, 3fr) minmax(0, 2fr)' }, alignItems: 'start' }}>
      <Section title={G.title} subtitle={G.intro}>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            mutate(
              { gateway: { url: url.trim(), adminKey: key || undefined } },
              {
                onSuccess: () => {
                  setKey('');
                  setTested(null);
                  enqueueSnackbar(Messages.saved, { variant: 'success' });
                },
                onError: (err) => enqueueSnackbar(governanceErrorMessage(err), { variant: 'error' }),
              }
            );
          }}
        >
          <Stack sx={{ gap: 2.5, maxWidth: 560 }}>
            <TextField label={G.kind} value={G.litellm} disabled size="small" />
            <TextField
              label={G.url}
              helperText={G.urlHelp}
              value={url}
              disabled={!isAdmin}
              onChange={(e) => setUrl(e.target.value)}
              slotProps={{ htmlInput: { 'data-testid': 'ai-gateway-url' } }}
            />
            <TextField
              label={G.key}
              type="password"
              autoComplete="new-password"
              helperText={g.adminKeySet ? G.keySaved : G.keyHelp}
              value={key}
              disabled={!isAdmin}
              onChange={(e) => setKey(e.target.value)}
              slotProps={{ htmlInput: { 'data-testid': 'ai-gateway-key' } }}
            />
            {isAdmin && (
              <Stack direction="row" sx={{ gap: 1 }}>
                <Button type="submit" variant="contained" disabled={!dirty || !url.trim() || isPending} data-testid="ai-gateway-save">
                  {Messages.save}
                </Button>
                <Tooltip title={dirty ? G.testDirty : ''}>
                  <span>
                    <Button
                      variant="outlined"
                      disabled={dirty || !g.url || testing}
                      data-testid="ai-gateway-test"
                      onClick={async () => {
                        setTesting(true);
                        const { data } = await query.refetch();
                        setTesting(false);
                        setTested(data?.gateway.reachable ? 'ok' : 'failed');
                      }}
                    >
                      {G.test}
                    </Button>
                  </span>
                </Tooltip>
              </Stack>
            )}
            {tested && (
              <Alert severity={tested === 'ok' ? 'success' : 'error'} data-testid="ai-gateway-test-result">
                {tested === 'ok' ? G.testOk(g.models.length) : G.testFailed(g.error)}
              </Alert>
            )}
          </Stack>
        </form>
      </Section>
      <Section title={G.status} testId="ai-gateway-status">
        <Stack sx={{ gap: 2 }}>
          <Box>
            <Chip
              size="small"
              color={status === 'ok' ? 'success' : status === 'down' ? 'error' : 'default'}
              label={status === 'ok' ? G.reachable : status === 'down' ? G.unreachable : G.notSet}
            />
            {status === 'down' && g.error && (
              <Typography variant="body2" sx={{ color: 'text.secondary', mt: 1, wordBreak: 'break-word' }}>
                {g.error}
              </Typography>
            )}
          </Box>
          <Box>
            <Typography variant="subtitle2" sx={{ mb: 1 }}>
              {G.models}
            </Typography>
            {g.models.length ? (
              <Stack direction="row" sx={{ gap: 0.75, flexWrap: 'wrap' }}>
                {g.models.map((m) => (
                  <Chip key={m} size="small" variant="outlined" label={m} />
                ))}
              </Stack>
            ) : (
              <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                {G.noModels}
              </Typography>
            )}
          </Box>
        </Stack>
      </Section>
    </Box>
  );
};

export const GatewaySettings: FC<{ settings: ControlPlaneSettings; isAdmin: boolean }> = ({ settings, isAdmin }) => (
  <Form key={`${settings.gateway.url}-${settings.gateway.adminKeySet}`} settings={settings} isAdmin={isAdmin} />
);

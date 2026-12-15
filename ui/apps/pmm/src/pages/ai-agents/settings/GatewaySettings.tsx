import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import FormControlLabel from '@mui/material/FormControlLabel';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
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
import { formatAgo } from '../shared/format';
import { Messages } from './settings.messages';

const G = Messages.gateway;

const offers = (g: ControlPlaneSettings['gateway'], needed: string): boolean =>
  g.models.includes(needed) ||
  g.providers.some((p) => needed.startsWith(p.slice(0, -1)));

const Form: FC<{ settings: ControlPlaneSettings; isAdmin: boolean }> = ({
  settings,
  isAdmin,
}) => {
  const [url, setUrl] = useState(settings.gateway.url);
  const [publicUrl, setPublicUrl] = useState(settings.gateway.publicUrl);
  const [key, setKey] = useState('');
  const [saveError, setSaveError] = useState('');
  const [tested, setTested] = useState<'ok' | 'failed' | null>(null);
  const [testing, setTesting] = useState(false);
  const { mutate, isPending } = useUpdateControlPlaneSettings();
  const query = useControlPlaneSettings();
  const dirty =
    url !== settings.gateway.url ||
    publicUrl !== settings.gateway.publicUrl ||
    !!key;
  const g = settings.gateway;
  const missing = g.reachable
    ? g.neededModels.filter((m) => !offers(g, m))
    : [];
  const status = !g.url ? 'none' : g.reachable ? 'ok' : 'down';

  return (
    <Box
      sx={{
        display: 'grid',
        gap: 2.5,
        gridTemplateColumns: { xs: '1fr', lg: 'minmax(0, 3fr) minmax(0, 2fr)' },
        alignItems: 'start',
      }}
    >
      <Section title={G.title} subtitle={G.intro}>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            mutate(
              {
                gateway: {
                  url: url.trim(),
                  adminKey: key || undefined,
                  publicUrl: publicUrl.trim(),
                },
              },
              {
                onSuccess: () => {
                  setKey('');
                  setTested(null);
                  setSaveError('');
                  enqueueSnackbar(Messages.saved, { variant: 'success' });
                },
                // An unreachable gateway is refused with the reason, which belongs next to the fields.
                onError: (err) => setSaveError(governanceErrorMessage(err)),
              }
            );
          }}
        >
          <Stack sx={{ gap: 2.5, maxWidth: 560 }}>
            {g.source === 'environment' && (
              <Alert severity="info" data-testid="ai-gateway-env">
                {G.fromEnvironment}
              </Alert>
            )}
            <TextField label={G.kind} value={G.litellm} disabled />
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
            <TextField
              label={G.publicUrl}
              helperText={G.publicUrlHelp}
              value={publicUrl}
              disabled={!isAdmin}
              onChange={(e) => setPublicUrl(e.target.value)}
              slotProps={{
                htmlInput: { 'data-testid': 'ai-gateway-public-url' },
              }}
            />
            {saveError && (
              <Alert severity="error" data-testid="ai-gateway-save-error">
                {saveError}
              </Alert>
            )}
            {isAdmin && (
              <Stack direction="row" sx={{ gap: 1 }}>
                <Button
                  type="submit"
                  variant="contained"
                  disabled={!dirty || !url.trim() || isPending}
                  data-testid="ai-gateway-save"
                >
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
              <Alert
                severity={tested === 'ok' ? 'success' : 'error'}
                data-testid="ai-gateway-test-result"
              >
                {tested === 'ok'
                  ? G.testOk(g.models.length, g.providers.length)
                  : G.testFailed(g.error)}
              </Alert>
            )}
          </Stack>
        </form>
        <Box sx={{ mt: 3, maxWidth: 560 }} data-testid="ai-gateway-bypass">
          <FormControlLabel
            control={
              <Switch
                checked={g.outageBypass}
                disabled={!isAdmin || isPending}
                onChange={(e) => {
                  const on = e.target.checked;
                  mutate(
                    { gateway: { outageBypass: on } },
                    {
                      onSuccess: () =>
                        enqueueSnackbar(
                          on ? G.outageBypassOn : G.outageBypassOff,
                          { variant: 'success' }
                        ),
                      onError: (err) =>
                        enqueueSnackbar(governanceErrorMessage(err), {
                          variant: 'error',
                        }),
                    }
                  );
                }}
                slotProps={{
                  input: {
                    'data-testid': 'ai-gateway-bypass-switch',
                  } as object,
                }}
              />
            }
            label={
              <Typography sx={{ fontWeight: 600 }}>{G.outageBypass}</Typography>
            }
          />
          <Typography variant="body2" sx={{ color: 'text.secondary', mt: 0.5 }}>
            {G.outageBypassHelp}
          </Typography>
        </Box>
      </Section>
      <Section title={G.status} testId="ai-gateway-status">
        <Stack sx={{ gap: 2 }}>
          <Box>
            <Chip
              size="small"
              color={
                status === 'ok'
                  ? 'success'
                  : status === 'down'
                    ? 'error'
                    : 'default'
              }
              label={
                status === 'ok'
                  ? G.reachable
                  : status === 'down'
                    ? G.unreachable
                    : G.notSet
              }
            />
            {g.changedAt && (
              <Typography
                variant="caption"
                sx={{ color: 'text.secondary', ml: 1 }}
              >
                {G.changed(formatAgo(g.changedAt))}
              </Typography>
            )}
            {status === 'down' && g.error && (
              <Typography
                variant="body2"
                sx={{ color: 'text.secondary', mt: 1, wordBreak: 'break-word' }}
              >
                {g.error}
              </Typography>
            )}
          </Box>
          {g.agentUrl && (
            <Box>
              <Typography variant="subtitle2" sx={{ mb: 0.5 }}>
                {G.agentUrl}
              </Typography>
              <Typography
                variant="body2"
                sx={{
                  fontFamily: 'Roboto Mono, monospace',
                  fontSize: 14,
                  wordBreak: 'break-all',
                }}
                data-testid="ai-gateway-agent-url"
              >
                {g.agentUrl}
              </Typography>
            </Box>
          )}
          {missing.length > 0 && (
            <Alert severity="warning" data-testid="ai-gateway-missing">
              {G.missingModels(missing)}
            </Alert>
          )}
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
          {g.providers.length > 0 && (
            <Box data-testid="ai-gateway-providers">
              <Typography variant="subtitle2" sx={{ mb: 0.5 }}>
                {G.providers}
              </Typography>
              <Typography
                variant="body2"
                sx={{ color: 'text.secondary', mb: 1 }}
              >
                {G.providersHelp}
              </Typography>
              <Stack direction="row" sx={{ gap: 0.75, flexWrap: 'wrap' }}>
                {g.providers.map((p) => (
                  <Chip key={p} size="small" variant="outlined" label={p} />
                ))}
              </Stack>
            </Box>
          )}
        </Stack>
      </Section>
    </Box>
  );
};

export const GatewaySettings: FC<{
  settings: ControlPlaneSettings;
  isAdmin: boolean;
}> = ({ settings, isAdmin }) => (
  <Form
    key={`${settings.gateway.url}-${settings.gateway.publicUrl}-${settings.gateway.adminKeySet}`}
    settings={settings}
    isAdmin={isAdmin}
  />
);

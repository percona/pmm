import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import FormControlLabel from '@mui/material/FormControlLabel';
import Radio from '@mui/material/Radio';
import RadioGroup from '@mui/material/RadioGroup';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { Chip } from '@percona/peak-ui';
import {
  useGateway,
  useSetBuiltinGateway,
  useSetGateway,
} from 'hooks/api/useAiGovernance';
import { enqueueSnackbar } from 'notistack';
import { type FC, useState } from 'react';
import type {
  GatewayMode,
  GatewayState,
  GatewayUpdate,
} from 'types/aiGovernance.types';
import { Messages } from '../AiAgentsPage.messages';
import { formatTime, governanceErrorMessage } from '../aiAgents.utils';
import { GovernanceErrorAlert } from './GovernanceErrorAlert';

const URL_RE = /^https?:\/\/\S+$/;

const BUILTIN_STATE_COLOR: Record<string, 'success' | 'warning' | 'error'> = {
  running: 'success',
  starting: 'warning',
  backoff: 'error',
  fatal: 'error',
};

const BuiltinSwitch: FC<{ gateway: GatewayState }> = ({ gateway }) => {
  const { mutate, isPending, variables } = useSetBuiltinGateway();

  const toggle = (enabled: boolean) =>
    mutate(enabled, {
      onSuccess: () =>
        enqueueSnackbar(Messages.gateway.builtinSaved(enabled), {
          variant: 'success',
        }),
      onError: (e) =>
        enqueueSnackbar(governanceErrorMessage(e), { variant: 'error' }),
    });

  return (
    <Stack sx={{ gap: 0.5 }} data-testid="ai-gateway-builtin">
      <Stack direction="row" sx={{ gap: 1, alignItems: 'center' }}>
        <FormControlLabel
          control={
            <Switch
              checked={isPending ? !!variables : gateway.builtinEnabled}
              disabled={isPending}
              onChange={(_, v) => toggle(v)}
              data-testid="ai-gateway-builtin-switch"
            />
          }
          label={Messages.gateway.builtinSwitch}
        />
        <Chip
          size="small"
          color={
            isPending
              ? 'warning'
              : (BUILTIN_STATE_COLOR[gateway.builtinState] ?? 'default')
          }
          label={
            isPending
              ? Messages.gateway.builtinPending(!!variables)
              : Messages.gateway.builtinState(gateway.builtinState)
          }
          data-testid="ai-gateway-builtin-state"
        />
      </Stack>
      <Typography variant="caption" color="text.secondary">
        {Messages.gateway.builtinNote}
      </Typography>
    </Stack>
  );
};

const Status: FC<{ gateway: GatewayState }> = ({ gateway }) => {
  const missing = gateway.neededModels.filter(
    (m) => !gateway.models.includes(m)
  );

  return (
    <Stack sx={{ gap: 1 }} data-testid="ai-gateway-status">
      <Stack direction="row" sx={{ gap: 1, alignItems: 'center' }}>
        <Typography variant="subtitle2">
          {Messages.gateway.active(gateway.mode)}
        </Typography>
        <Chip
          size="small"
          color={gateway.reachable ? 'success' : 'error'}
          label={
            gateway.reachable
              ? Messages.gateway.reachable
              : Messages.gateway.unreachable
          }
        />
      </Stack>
      {!gateway.reachable && gateway.error && (
        <Alert severity="error">{gateway.error}</Alert>
      )}
      <Typography variant="body2" color="text.secondary">
        {Messages.gateway.agentUrl}{' '}
        <code data-testid="ai-gateway-agent-url">{gateway.agentUrl}</code>
      </Typography>
      {gateway.reachable && (
        <Typography variant="body2" color="text.secondary">
          {Messages.gateway.models(gateway.models)}
        </Typography>
      )}
      {gateway.reachable && missing.length > 0 && (
        <Alert severity="warning" data-testid="ai-gateway-missing-models">
          {Messages.gateway.missingModels(missing)}
        </Alert>
      )}
      {gateway.changedAt && (
        <Typography variant="caption" color="text.secondary">
          {Messages.gateway.changedAt(formatTime(gateway.changedAt))}
        </Typography>
      )}
    </Stack>
  );
};

const GatewayForm: FC<{ gateway: GatewayState }> = ({ gateway }) => {
  const [mode, setMode] = useState<GatewayMode>(gateway.mode);
  const [url, setUrl] = useState(gateway.externalUrl);
  const [publicUrl, setPublicUrl] = useState(gateway.externalPublicUrl);
  const [masterKey, setMasterKey] = useState('');
  const { mutate, isPending } = useSetGateway();

  const keySaved = gateway.hasMasterKey && url === gateway.externalUrl;
  const urlOk = URL_RE.test(url);
  const publicOk = !publicUrl || URL_RE.test(publicUrl);
  const canSave =
    mode === 'builtin'
      ? gateway.mode !== 'builtin' && gateway.builtinEnabled
      : urlOk && publicOk && (!!masterKey || keySaved);

  const save = () => {
    const update: GatewayUpdate =
      mode === 'builtin'
        ? { mode }
        : { mode, url, masterKey: masterKey || undefined, publicUrl };
    mutate(update, {
      onSuccess: (g) => {
        setMasterKey('');
        enqueueSnackbar(Messages.gateway.saved(g.mode), { variant: 'success' });
      },
      onError: (e) =>
        enqueueSnackbar(governanceErrorMessage(e), { variant: 'error' }),
    });
  };

  return (
    <Stack sx={{ gap: 2 }}>
      <RadioGroup
        value={mode}
        onChange={(_, v) => setMode(v as GatewayMode)}
        data-testid="ai-gateway-mode"
      >
        <FormControlLabel
          value="builtin"
          control={<Radio />}
          label={Messages.gateway.builtin(gateway.builtinUrl)}
        />
        <FormControlLabel
          value="external"
          control={<Radio />}
          label={Messages.gateway.external}
        />
      </RadioGroup>
      {mode === 'builtin' && !gateway.builtinEnabled && (
        <Alert severity="info" data-testid="ai-gateway-builtin-off">
          {Messages.gateway.builtinOff}
        </Alert>
      )}
      {mode === 'external' && (
        <Stack sx={{ gap: 2, maxWidth: 640 }}>
          <TextField
            label={Messages.gateway.url}
            helperText={Messages.gateway.urlHelp}
            value={url}
            error={!!url && !urlOk}
            onChange={(e) => setUrl(e.target.value.trim())}
            inputProps={{ 'data-testid': 'ai-gateway-url' }}
          />
          <TextField
            label={Messages.gateway.masterKey}
            helperText={
              keySaved
                ? Messages.gateway.masterKeySaved
                : Messages.gateway.masterKeyHelp
            }
            type="password"
            autoComplete="off"
            value={masterKey}
            onChange={(e) => setMasterKey(e.target.value)}
            inputProps={{ 'data-testid': 'ai-gateway-master-key' }}
          />
          <TextField
            label={Messages.gateway.publicUrl}
            helperText={Messages.gateway.publicUrlHelp}
            value={publicUrl}
            error={!publicOk}
            onChange={(e) => setPublicUrl(e.target.value.trim())}
            inputProps={{ 'data-testid': 'ai-gateway-public-url' }}
          />
          <Alert severity="info">{Messages.gateway.mcpNote}</Alert>
        </Stack>
      )}
      {mode !== gateway.mode && (
        <Alert severity="warning" data-testid="ai-gateway-switch-warning">
          {Messages.gateway.switchWarning}
        </Alert>
      )}
      <Stack direction="row">
        <Button
          variant="contained"
          disabled={!canSave || isPending}
          onClick={save}
          data-testid="ai-gateway-save"
        >
          {Messages.gateway.save}
        </Button>
      </Stack>
    </Stack>
  );
};

export const GatewayTab: FC = () => {
  const { data, error } = useGateway();

  return (
    <Stack sx={{ gap: 2 }} data-testid="ai-gateway-tab">
      <Typography variant="body2" color="text.secondary">
        {Messages.gateway.intro}
      </Typography>
      {error && <GovernanceErrorAlert error={error} />}
      {data && (
        <Card variant="outlined">
          <CardContent>
            <Stack sx={{ gap: 3 }}>
              <BuiltinSwitch gateway={data} />
              <Status gateway={data} />
              <GatewayForm
                key={`${data.mode}-${data.externalUrl}`}
                gateway={data}
              />
            </Stack>
          </CardContent>
        </Card>
      )}
    </Stack>
  );
};

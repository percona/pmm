import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Link from '@mui/material/Link';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import { Tooltip } from '@percona/peak-ui';
import {
  useTestExport,
  useUpdateControlPlaneSettings,
} from 'hooks/api/useAiControlPlane';
import { enqueueSnackbar } from 'notistack';
import { type FC, useState } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import { PMM_AI_ALERT_RULES_URL } from 'lib/constants';
import Typography from '@mui/material/Typography';
import type {
  ControlPlaneSettings,
  ExportFormat,
  ExportTestResult,
} from 'types/aiControlPlane.types';
import { governanceErrorMessage } from '../aiAgents.utils';
import { Section } from '../shared/components';
import { Messages } from './settings.messages';

const E = Messages.export;

const notify = {
  onSuccess: () => enqueueSnackbar(Messages.saved, { variant: 'success' }),
  onError: (err: unknown) =>
    enqueueSnackbar(governanceErrorMessage(err), { variant: 'error' }),
};

const Export: FC<{ settings: ControlPlaneSettings; isAdmin: boolean }> = ({
  settings,
  isAdmin,
}) => {
  const s = settings.export;
  const [url, setUrl] = useState(s.webhookUrl);
  const [format, setFormat] = useState<ExportFormat>(s.format);
  const [token, setToken] = useState('');
  const [result, setResult] = useState<ExportTestResult | null>(null);
  const { mutate, isPending } = useUpdateControlPlaneSettings();
  const test = useTestExport();
  const dirty = url !== s.webhookUrl || format !== s.format || !!token;

  return (
    <Section title={E.title} subtitle={E.intro} testId="ai-settings-export">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          mutate(
            {
              export: {
                webhookUrl: url.trim(),
                format,
                token: token || undefined,
              },
            },
            {
              ...notify,
              onSuccess: () => {
                setToken('');
                setResult(null);
                notify.onSuccess();
              },
            }
          );
        }}
      >
        <Stack sx={{ gap: 2.5, maxWidth: 640 }}>
          <TextField
            label={E.url}
            helperText={E.urlHelp}
            value={url}
            disabled={!isAdmin}
            onChange={(e) => setUrl(e.target.value)}
            slotProps={{ htmlInput: { 'data-testid': 'ai-export-url' } }}
          />
          <Box
            sx={{
              display: 'grid',
              gap: 2,
              gridTemplateColumns: { xs: '1fr', sm: '240px 1fr' },
            }}
          >
            <TextField
              select
              label={E.format}
              value={format}
              disabled={!isAdmin}
              onChange={(e) => setFormat(e.target.value as ExportFormat)}
              data-testid="ai-export-format"
            >
              {(Object.keys(E.formats) as ExportFormat[]).map((f) => (
                <MenuItem key={f} value={f}>
                  {E.formats[f]}
                </MenuItem>
              ))}
            </TextField>
            <TextField
              label={E.token}
              type="password"
              autoComplete="new-password"
              helperText={s.tokenSet ? E.tokenSaved : E.tokenHelp}
              value={token}
              disabled={!isAdmin}
              onChange={(e) => setToken(e.target.value)}
              slotProps={{ htmlInput: { 'data-testid': 'ai-export-token' } }}
            />
          </Box>
          {isAdmin && (
            <Stack direction="row" sx={{ gap: 1 }}>
              <Button
                type="submit"
                variant="contained"
                disabled={!dirty || isPending}
                data-testid="ai-export-save"
              >
                {Messages.save}
              </Button>
              <Tooltip title={dirty ? E.testDirty : ''}>
                <span>
                  <Button
                    variant="outlined"
                    disabled={dirty || !s.webhookUrl || test.isPending}
                    data-testid="ai-export-test"
                    onClick={() =>
                      test.mutate(undefined, {
                        onSuccess: setResult,
                        onError: (err) =>
                          setResult({
                            ok: false,
                            status: null,
                            error: governanceErrorMessage(err),
                          }),
                      })
                    }
                  >
                    {E.test}
                  </Button>
                </span>
              </Tooltip>
            </Stack>
          )}
          {result && (
            <Alert
              severity={result.ok ? 'success' : 'error'}
              data-testid="ai-export-test-result"
            >
              {result.ok
                ? E.testOk(result.status)
                : E.testFailed(result.error, result.status)}
            </Alert>
          )}
        </Stack>
      </form>
    </Section>
  );
};

/** Where PMM sends its audit events; AI agent alerts reach the SIEM through Grafana instead. */
export const ExportSettings: FC<{
  settings: ControlPlaneSettings;
  isAdmin: boolean;
}> = ({ settings, isAdmin }) => (
  <Stack sx={{ gap: 1.5 }}>
    <Export
      key={JSON.stringify(settings.export)}
      settings={settings}
      isAdmin={isAdmin}
    />
    <Typography
      variant="body2"
      sx={{ color: 'text.secondary' }}
      data-testid="ai-settings-alert-rules"
    >
      {E.alertsBefore}
      <Link component={RouterLink} to={PMM_AI_ALERT_RULES_URL}>
        {E.alertsLink}
      </Link>
      {E.alertsAfter}
    </Typography>
  </Stack>
);

import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Checkbox from '@mui/material/Checkbox';
import FormControlLabel from '@mui/material/FormControlLabel';
import FormGroup from '@mui/material/FormGroup';
import FormLabel from '@mui/material/FormLabel';
import InputAdornment from '@mui/material/InputAdornment';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import TextField from '@mui/material/TextField';
import { Tooltip } from '@percona/peak-ui';
import {
  useTestExport,
  useUpdateControlPlaneSettings,
} from 'hooks/api/useAiControlPlane';
import { enqueueSnackbar } from 'notistack';
import { type FC, useState } from 'react';
import type {
  ControlPlaneSettings,
  ExportFormat,
  ExportTestResult,
} from 'types/aiControlPlane.types';
import { governanceErrorMessage } from '../aiAgents.utils';
import { Section } from '../shared/components';
import { Messages } from './settings.messages';

const A = Messages.alerts;
const E = Messages.export;

const NumberField: FC<{
  label: string;
  help: string;
  unit: string;
  value: number;
  min: number;
  max: number;
  disabled: boolean;
  onChange: (v: number) => void;
  testId: string;
}> = ({ label, help, unit, value, min, max, disabled, onChange, testId }) => (
  <TextField
    label={label}
    helperText={help}
    type="number"
    value={Number.isFinite(value) ? value : ''}
    disabled={disabled}
    error={!(value >= min && value <= max)}
    onChange={(e) =>
      onChange(e.target.value === '' ? NaN : Number(e.target.value))
    }
    slotProps={{
      input: {
        endAdornment: <InputAdornment position="end">{unit}</InputAdornment>,
      },
      htmlInput: {
        min,
        max,
        'data-testid': testId,
        style: { textAlign: 'right' },
      },
    }}
  />
);

const notify = {
  onSuccess: () => enqueueSnackbar(Messages.saved, { variant: 'success' }),
  onError: (err: unknown) =>
    enqueueSnackbar(governanceErrorMessage(err), { variant: 'error' }),
};

const Thresholds: FC<{ settings: ControlPlaneSettings; isAdmin: boolean }> = ({
  settings,
  isAdmin,
}) => {
  const [a, setA] = useState(settings.alerts);
  const { mutate, isPending } = useUpdateControlPlaneSettings();
  const valid =
    a.budgetPercent >= 1 &&
    a.budgetPercent <= 100 &&
    a.errorRatePercent >= 1 &&
    a.errorRatePercent <= 100 &&
    a.minRuns >= 1 &&
    a.minRuns <= 10_000 &&
    a.windowMinutes >= 1 &&
    a.windowMinutes <= 1440;
  const dirty = JSON.stringify(a) !== JSON.stringify(settings.alerts);

  return (
    <Section title={A.title} subtitle={A.intro} testId="ai-settings-thresholds">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          mutate({ alerts: a }, notify);
        }}
      >
        <Stack sx={{ gap: 2.5 }}>
          <Box
            sx={{
              display: 'grid',
              gap: 2,
              gridTemplateColumns: 'repeat(auto-fill, minmax(200px, 1fr))',
            }}
          >
            <NumberField
              label={A.budget}
              help={A.budgetHelp}
              unit={A.percent}
              value={a.budgetPercent}
              min={1}
              max={100}
              disabled={!isAdmin}
              onChange={(v) => setA({ ...a, budgetPercent: v })}
              testId="ai-alerts-budget"
            />
            <NumberField
              label={A.errorRate}
              help={A.errorRateHelp}
              unit={A.percent}
              value={a.errorRatePercent}
              min={1}
              max={100}
              disabled={!isAdmin}
              onChange={(v) => setA({ ...a, errorRatePercent: v })}
              testId="ai-alerts-error-rate"
            />
            <NumberField
              label={A.minRuns}
              help={A.minRunsHelp}
              unit={A.runs}
              value={a.minRuns}
              min={1}
              max={10_000}
              disabled={!isAdmin}
              onChange={(v) => setA({ ...a, minRuns: v })}
              testId="ai-alerts-min-runs"
            />
            <NumberField
              label={A.window}
              help={A.windowHelp}
              unit={A.minutes}
              value={a.windowMinutes}
              min={1}
              max={1440}
              disabled={!isAdmin}
              onChange={(v) => setA({ ...a, windowMinutes: v })}
              testId="ai-alerts-window"
            />
          </Box>
          <Stack>
            <FormControlLabel
              control={
                <Switch
                  checked={a.newAgents}
                  disabled={!isAdmin}
                  onChange={(e) => setA({ ...a, newAgents: e.target.checked })}
                />
              }
              label={A.newAgents}
            />
            <FormControlLabel
              control={
                <Switch
                  checked={a.blockedCalls}
                  disabled={!isAdmin}
                  onChange={(e) =>
                    setA({ ...a, blockedCalls: e.target.checked })
                  }
                />
              }
              label={A.blockedCalls}
            />
          </Stack>
          {isAdmin && (
            <Box>
              <Button
                type="submit"
                variant="contained"
                disabled={!dirty || !valid || isPending}
                data-testid="ai-alerts-save"
              >
                {Messages.save}
              </Button>
            </Box>
          )}
        </Stack>
      </form>
    </Section>
  );
};

const Export: FC<{ settings: ControlPlaneSettings; isAdmin: boolean }> = ({
  settings,
  isAdmin,
}) => {
  const s = settings.export;
  const [url, setUrl] = useState(s.webhookUrl);
  const [format, setFormat] = useState<ExportFormat>(s.format);
  const [token, setToken] = useState('');
  const [events, setEvents] = useState(s.events);
  const [result, setResult] = useState<ExportTestResult | null>(null);
  const { mutate, isPending } = useUpdateControlPlaneSettings();
  const test = useTestExport();
  const dirty =
    url !== s.webhookUrl ||
    format !== s.format ||
    !!token ||
    JSON.stringify(events) !== JSON.stringify(s.events);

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
                events,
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
          <Box>
            <FormLabel sx={{ fontSize: 14 }}>{E.events}</FormLabel>
            <FormGroup row>
              <FormControlLabel
                control={
                  <Checkbox
                    checked={events.alerts}
                    disabled={!isAdmin}
                    onChange={(e) =>
                      setEvents({ ...events, alerts: e.target.checked })
                    }
                  />
                }
                label={E.alertEvents}
              />
              <FormControlLabel
                control={
                  <Checkbox
                    checked={events.audit}
                    disabled={!isAdmin}
                    onChange={(e) =>
                      setEvents({ ...events, audit: e.target.checked })
                    }
                  />
                }
                label={E.audit}
              />
            </FormGroup>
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

export const AlertsExportSettings: FC<{
  settings: ControlPlaneSettings;
  isAdmin: boolean;
}> = ({ settings, isAdmin }) => (
  <Stack sx={{ gap: 2.5 }}>
    <Thresholds
      key={JSON.stringify(settings.alerts)}
      settings={settings}
      isAdmin={isAdmin}
    />
    <Export
      key={JSON.stringify(settings.export)}
      settings={settings}
      isAdmin={isAdmin}
    />
  </Stack>
);

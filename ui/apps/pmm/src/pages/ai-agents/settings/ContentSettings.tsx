import AddIcon from '@mui/icons-material/Add';
import DeleteOutline from '@mui/icons-material/DeleteOutline';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import FormControlLabel from '@mui/material/FormControlLabel';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { useUpdateControlPlaneSettings } from 'hooks/api/useAiControlPlane';
import { enqueueSnackbar } from 'notistack';
import { type FC, useState } from 'react';
import type {
  ControlPlaneSettings,
  MaskingRule,
} from 'types/aiControlPlane.types';
import { governanceErrorMessage } from '../aiAgents.utils';
import { Section } from '../shared/components';
import { Messages } from './settings.messages';

const C = Messages.content;

export const DEFAULT_MASKING_RULES: MaskingRule[] = [
  {
    name: 'email',
    pattern: '[\\w.+-]+@[\\w-]+\\.[\\w.]+',
    replacement: '<email>',
    enabled: true,
  },
  {
    name: 'card number',
    pattern: '\\b(?:\\d[ -]?){13,19}\\b',
    replacement: '<card>',
    enabled: true,
  },
  {
    name: 'IBAN',
    pattern: '\\b[A-Z]{2}\\d{2}[A-Z0-9]{11,30}\\b',
    replacement: '<iban>',
    enabled: true,
  },
  {
    name: 'phone',
    pattern: '\\+?\\d[\\d ()-]{7,}\\d',
    replacement: '<phone>',
    enabled: true,
  },
];

const validPattern = (p: string) => {
  try {
    new RegExp(p);
    return p !== '';
  } catch {
    return false;
  }
};

const GRID =
  '56px minmax(120px, 1fr) minmax(200px, 2fr) minmax(110px, 1fr) 40px';

const Form: FC<{ settings: ControlPlaneSettings; isAdmin: boolean }> = ({
  settings,
  isAdmin,
}) => {
  const [store, setStore] = useState(settings.content.storeContent);
  const [rules, setRules] = useState<MaskingRule[]>(
    settings.content.maskingRules.length
      ? settings.content.maskingRules
      : DEFAULT_MASKING_RULES
  );
  const { mutate, isPending } = useUpdateControlPlaneSettings();
  const [saveError, setSaveError] = useState('');
  const editable = isAdmin && store;
  const valid = rules.every((r) => validPattern(r.pattern));
  const dirty =
    store !== settings.content.storeContent ||
    JSON.stringify(rules) !==
      JSON.stringify(
        settings.content.maskingRules.length
          ? settings.content.maskingRules
          : DEFAULT_MASKING_RULES
      );
  const update = (i: number, patch: Partial<MaskingRule>) =>
    setRules(rules.map((r, k) => (k === i ? { ...r, ...patch } : r)));

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        mutate(
          { content: { storeContent: store, maskingRules: rules } },
          {
            onSuccess: () => {
              setSaveError('');
              enqueueSnackbar(Messages.saved, { variant: 'success' });
            },
            // The server checks patterns with RE2, which can refuse one the browser accepts.
            onError: (err) => setSaveError(governanceErrorMessage(err)),
          }
        );
      }}
    >
      <Stack sx={{ gap: 2.5 }}>
        <Section title={C.title}>
          <Stack sx={{ gap: 1.5, maxWidth: 820 }}>
            <FormControlLabel
              control={
                <Switch
                  checked={store}
                  disabled={!isAdmin}
                  onChange={(e) => setStore(e.target.checked)}
                  slotProps={{
                    input: { 'data-testid': 'ai-content-store' } as object,
                  }}
                />
              }
              label={
                <Typography sx={{ fontWeight: 600 }}>{C.store}</Typography>
              }
            />
            <Alert
              severity={store ? 'warning' : 'info'}
              data-testid="ai-content-help"
            >
              {store ? C.onHelp : C.offHelp}
            </Alert>
          </Stack>
        </Section>

        <Section
          title={C.rules}
          subtitle={C.rulesHelp}
          testId="ai-masking-rules"
          action={
            editable && (
              <Stack direction="row" sx={{ gap: 1 }}>
                <Button
                  size="small"
                  variant="text"
                  onClick={() => setRules(DEFAULT_MASKING_RULES)}
                >
                  {C.reset}
                </Button>
                <Button
                  size="small"
                  variant="outlined"
                  startIcon={<AddIcon />}
                  onClick={() =>
                    setRules([
                      ...rules,
                      {
                        name: C.newRule,
                        pattern: '',
                        replacement: '<masked>',
                        enabled: true,
                      },
                    ])
                  }
                  data-testid="ai-masking-add"
                >
                  {C.add}
                </Button>
              </Stack>
            )
          }
        >
          {!store && (
            <Typography
              variant="body2"
              sx={{ color: 'text.secondary', mb: 1.5 }}
            >
              {C.rulesDisabled}
            </Typography>
          )}
          <Box sx={{ opacity: store ? 1 : 0.6, overflowX: 'auto' }}>
            <Box
              sx={{
                display: 'grid',
                gridTemplateColumns: GRID,
                gap: 1.5,
                px: 0.5,
                pb: 1,
                color: 'text.secondary',
                fontSize: 13,
                fontWeight: 600,
                minWidth: 640,
              }}
            >
              <span>{C.columns.on}</span>
              <span>{C.columns.name}</span>
              <span>{C.columns.pattern}</span>
              <span>{C.columns.replacement}</span>
              <span />
            </Box>
            <Stack sx={{ gap: 1, minWidth: 640 }}>
              {rules.map((r, i) => (
                <Box
                  key={i}
                  sx={{
                    display: 'grid',
                    gridTemplateColumns: GRID,
                    gap: 1.5,
                    alignItems: 'center',
                  }}
                  data-testid={`ai-masking-rule-${i}`}
                >
                  <Switch
                    size="small"
                    checked={r.enabled}
                    disabled={!editable}
                    onChange={(e) => update(i, { enabled: e.target.checked })}
                  />
                  <TextField
                    size="small"
                    value={r.name}
                    disabled={!editable}
                    onChange={(e) => update(i, { name: e.target.value })}
                    slotProps={{ htmlInput: { 'aria-label': C.columns.name } }}
                  />
                  <TextField
                    size="small"
                    value={r.pattern}
                    disabled={!editable}
                    error={editable && !validPattern(r.pattern)}
                    title={
                      editable && !validPattern(r.pattern)
                        ? C.badPattern
                        : undefined
                    }
                    onChange={(e) => update(i, { pattern: e.target.value })}
                    slotProps={{
                      htmlInput: {
                        'aria-label': C.columns.pattern,
                        style: {
                          fontFamily: 'Roboto Mono, monospace',
                          fontSize: 14,
                          height: '1.4375rem',
                        },
                      },
                    }}
                  />
                  <TextField
                    size="small"
                    value={r.replacement}
                    disabled={!editable}
                    onChange={(e) => update(i, { replacement: e.target.value })}
                    slotProps={{
                      htmlInput: {
                        'aria-label': C.columns.replacement,
                        style: {
                          fontFamily: 'Roboto Mono, monospace',
                          fontSize: 14,
                          height: '1.4375rem',
                        },
                      },
                    }}
                  />
                  {editable ? (
                    <IconButton
                      size="small"
                      aria-label={C.remove(r.name)}
                      onClick={() => setRules(rules.filter((_, k) => k !== i))}
                    >
                      <DeleteOutline fontSize="small" />
                    </IconButton>
                  ) : (
                    <span />
                  )}
                </Box>
              ))}
            </Stack>
          </Box>
        </Section>

        {saveError && (
          <Alert severity="error" data-testid="ai-content-save-error">
            {saveError}
          </Alert>
        )}
        {isAdmin && (
          <Box>
            <Button
              type="submit"
              variant="contained"
              disabled={!dirty || !valid || isPending}
              data-testid="ai-content-save"
            >
              {Messages.save}
            </Button>
          </Box>
        )}
      </Stack>
    </form>
  );
};

export const ContentSettings: FC<{
  settings: ControlPlaneSettings;
  isAdmin: boolean;
}> = ({ settings, isAdmin }) => (
  <Form
    key={JSON.stringify(settings.content)}
    settings={settings}
    isAdmin={isAdmin}
  />
);

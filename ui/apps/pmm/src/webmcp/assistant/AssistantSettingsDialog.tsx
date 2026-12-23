import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Dialog from '@mui/material/Dialog';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogTitle from '@mui/material/DialogTitle';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import { type FC, useState } from 'react';
import {
  ASSISTANT_EFFORTS,
  type AssistantConfig,
  type AssistantEffort,
  isValidBaseUrl,
} from './assistantConfig';
import { Messages } from './Assistant.messages';

interface Props {
  config: AssistantConfig;
  onClose: () => void;
  onSave: (config: AssistantConfig) => void;
}

// Mounted only while open, so the draft starts from the saved config each time.
export const AssistantSettingsDialog: FC<Props> = ({
  config,
  onClose,
  onSave,
}) => {
  const [draft, setDraft] = useState(config);
  const baseUrlValid = isValidBaseUrl(draft.baseUrl);
  const set = (key: keyof AssistantConfig) => (value: string) =>
    setDraft({ ...draft, [key]: value.trim() });

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>{Messages.dialog.title}</DialogTitle>
      <DialogContent>
        <Stack gap={2} sx={{ pt: 1 }}>
          <Alert severity="warning">{Messages.dialog.warning}</Alert>
          <TextField
            label={Messages.dialog.baseUrl}
            required
            value={draft.baseUrl}
            onChange={(e) => set('baseUrl')(e.target.value)}
            error={!baseUrlValid}
            helperText={
              baseUrlValid
                ? Messages.dialog.baseUrlHelp
                : Messages.dialog.baseUrlInvalid
            }
            slotProps={{ htmlInput: { 'data-testid': 'assistant-base-url' } }}
          />
          <TextField
            label={Messages.dialog.apiKey}
            type="password"
            autoComplete="off"
            value={draft.apiKey}
            onChange={(e) => set('apiKey')(e.target.value)}
            helperText={Messages.dialog.apiKeyHelp}
            slotProps={{ htmlInput: { 'data-testid': 'assistant-api-key' } }}
          />
          <TextField
            label={Messages.dialog.model}
            required
            value={draft.model}
            onChange={(e) => set('model')(e.target.value)}
            helperText={Messages.dialog.modelHelp}
            slotProps={{ htmlInput: { 'data-testid': 'assistant-model' } }}
          />
          <TextField
            select
            label={Messages.dialog.effort}
            value={draft.effort}
            onChange={(e) =>
              setDraft({ ...draft, effort: e.target.value as AssistantEffort })
            }
            slotProps={{
              select: { displayEmpty: true },
              inputLabel: { shrink: true },
            }}
          >
            {ASSISTANT_EFFORTS.map((effort) => (
              <MenuItem key={effort} value={effort}>
                {effort || Messages.dialog.effortDefault}
              </MenuItem>
            ))}
          </TextField>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button
          color="error"
          disabled={!config.apiKey}
          onClick={() => onSave({ ...draft, apiKey: '' })}
          sx={{ mr: 'auto' }}
        >
          {Messages.dialog.clear}
        </Button>
        <Button onClick={onClose}>{Messages.dialog.cancel}</Button>
        <Button
          variant="contained"
          disabled={!baseUrlValid || !draft.model}
          onClick={() => onSave(draft)}
          data-testid="assistant-settings-save"
        >
          {Messages.dialog.save}
        </Button>
      </DialogActions>
    </Dialog>
  );
};

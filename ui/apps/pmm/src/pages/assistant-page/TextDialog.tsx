import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import TextField from '@mui/material/TextField';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import { type FC, type SyntheticEvent, useId, useState } from 'react';
import { MAX_PAGE_TEXT } from 'webmcp/assistant/pages/pageContent';
import { Messages } from './AssistantPagePage.messages';

interface TextDialogProps {
  text: string;
  isPending: boolean;
  // Why the text can't be saved.
  error?: string;
  onSave: (text: string) => void;
  onClose: () => void;
}

export const TextDialog: FC<TextDialogProps> = ({
  text: currentText,
  isPending,
  error,
  onSave,
  onClose,
}) => {
  const titleId = useId();
  const [typed, setTyped] = useState(currentText);
  const text = typed.trim();

  const submit = (event: SyntheticEvent) => {
    event.preventDefault();
    if (text && !isPending) {
      onSave(text);
    }
  };

  return (
    <Dialog
      open
      onClose={onClose}
      aria-labelledby={titleId}
      maxWidth="md"
      fullWidth
    >
      <form onSubmit={submit}>
        <DialogTitle id={titleId} onClose={onClose}>
          {Messages.editText}
        </DialogTitle>
        <DialogContent>
          {error && (
            <Alert severity="error" sx={{ mb: 2 }}>
              {error}
            </Alert>
          )}
          <TextField
            autoFocus
            fullWidth
            multiline
            minRows={6}
            maxRows={20}
            label={Messages.textLabel}
            value={typed}
            onChange={(event) => setTyped(event.target.value)}
            slotProps={{
              inputLabel: { shrink: true },
              htmlInput: { maxLength: MAX_PAGE_TEXT },
            }}
            sx={{ mt: 1 }}
          />
        </DialogContent>
        <DialogActions>
          <Button variant="text" onClick={onClose}>
            {Messages.cancel}
          </Button>
          <Button
            type="submit"
            variant="contained"
            disabled={!text || isPending}
          >
            {Messages.save}
          </Button>
        </DialogActions>
      </form>
    </Dialog>
  );
};

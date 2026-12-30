import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import TextField from '@mui/material/TextField';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import { type FC, type SyntheticEvent, useId, useState } from 'react';
import { Messages } from './Assistant.messages';

interface RenameDialogProps {
  title: string;
  name: string;
  maxLength: number;
  isPending: boolean;
  onRename: (name: string) => void;
  onClose: () => void;
}

export const RenameDialog: FC<RenameDialogProps> = ({
  title,
  name: currentName,
  maxLength,
  isPending,
  onRename,
  onClose,
}) => {
  const titleId = useId();
  const [typed, setTyped] = useState(currentName);
  const name = typed.trim();

  const submit = (event: SyntheticEvent) => {
    event.preventDefault();
    if (name && !isPending) {
      onRename(name);
    }
  };

  return (
    <Dialog
      open
      onClose={onClose}
      aria-labelledby={titleId}
      maxWidth="xs"
      fullWidth
    >
      <form onSubmit={submit}>
        <DialogTitle id={titleId} onClose={onClose}>
          {title}
        </DialogTitle>
        <DialogContent>
          <TextField
            autoFocus
            fullWidth
            size="small"
            label={Messages.name}
            value={typed}
            onChange={(event) => setTyped(event.target.value)}
            onFocus={(event) => event.target.select()}
            slotProps={{
              inputLabel: { shrink: true },
              htmlInput: { maxLength },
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
            disabled={!name || isPending}
          >
            {Messages.save}
          </Button>
        </DialogActions>
      </form>
    </Dialog>
  );
};

import { FC, useEffect, useRef } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import CircularProgress from '@mui/material/CircularProgress';
import Dialog from '@mui/material/Dialog';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogTitle from '@mui/material/DialogTitle';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { CopyToClipboardButton } from '@percona/peak-ui';
import { useCreateShare } from 'hooks/api/useHome';
import { TimeWindow, View } from 'types/home.types';
import { resolveWindow } from '../home.utils';

interface ShareDialogProps {
  spec: View;
  window: TimeWindow;
  onClose: () => void;
}

// The share keeps a fixed window: the view's own range if it has one, else the page's.
export const ShareDialog: FC<ShareDialogProps> = ({
  spec,
  window: pageWindow,
  onClose,
}) => {
  const { mutate, data, error, isPending } = useCreateShare();
  const started = useRef(false);

  useEffect(() => {
    if (started.current) {
      return;
    }
    started.current = true;
    const effective = spec.range
      ? resolveWindow(spec.range, pageWindow.to)
      : pageWindow;
    mutate({ spec, window: effective });
  }, [mutate, spec, pageWindow]);

  const link = data ? `${window.location.origin}${data.url}` : '';

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>Share</DialogTitle>
      <DialogContent>
        {isPending && <CircularProgress size={20} />}
        {error && <Alert severity="error">{error.message}</Alert>}
        {data && (
          <Stack spacing={1}>
            <Typography variant="body2" color="text.secondary">
              Anyone with the link and access to PMM can see this answer as it
              is now.
            </Typography>
            <Stack direction="row" alignItems="center" spacing={1}>
              <Typography
                variant="body2"
                sx={{ flex: 1, wordBreak: 'break-all' }}
              >
                {link}
              </Typography>
              <CopyToClipboardButton
                textToCopy={link}
                copyCommand="Copy link"
              />
            </Stack>
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  );
};

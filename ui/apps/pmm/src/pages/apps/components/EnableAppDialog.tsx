import Button from '@mui/material/Button';
import Checkbox from '@mui/material/Checkbox';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogTitle from '@mui/material/DialogTitle';
import FormControlLabel from '@mui/material/FormControlLabel';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import CheckCircleOutline from '@mui/icons-material/CheckCircleOutline';
import { Dialog } from '@percona/peak-ui';
import { type FC, useState } from 'react';
import type { CatalogApp } from '../Apps.data';
import { Messages } from '../Apps.messages';
import { AppIcon } from './AppIcon';
import { PrivilegeMeter } from './PrivilegeMeter';

interface EnableAppDialogProps {
  app?: CatalogApp;
  busy: boolean;
  onCancel: () => void;
  onConfirm: (app: CatalogApp) => void;
}

export const EnableAppDialog: FC<EnableAppDialogProps> = ({
  app,
  busy,
  onCancel,
  onConfirm,
}) => {
  const [acknowledged, setAcknowledged] = useState(false);
  const needsAck = app?.privilege === 'high';

  const close = () => {
    setAcknowledged(false);
    onCancel();
  };

  return (
    <Dialog
      open={!!app}
      onClose={busy ? undefined : close}
      loading={busy}
      maxWidth="sm"
      fullWidth
      data-testid="enable-app-dialog"
    >
      {app && (
        <>
          <DialogTitle>
            <Stack direction="row" gap={1.5} alignItems="center">
              <AppIcon app={app} size="small" />
              {Messages.dialog.title(app.name)}
            </Stack>
          </DialogTitle>
          <DialogContent>
            <Stack gap={2}>
              <Typography variant="body1">{Messages.dialog.body}</Typography>
              <PrivilegeMeter privilege={app.privilege} />
              <Stack component="ul" gap={1.25} sx={{ m: 0, p: 0 }}>
                {app.access.map((item) => (
                  <Stack
                    component="li"
                    key={item.title}
                    direction="row"
                    gap={1.25}
                    sx={{ listStyle: 'none' }}
                  >
                    <CheckCircleOutline
                      fontSize="small"
                      sx={{ color: 'text.secondary', mt: 0.25 }}
                    />
                    <div>
                      <Typography variant="body1" fontWeight={500}>
                        {item.title}
                      </Typography>
                      <Typography variant="body2" color="text.secondary">
                        {item.description}
                      </Typography>
                    </div>
                  </Stack>
                ))}
              </Stack>
              {needsAck && (
                <FormControlLabel
                  sx={{
                    m: 0,
                    px: 1.5,
                    py: 1,
                    borderRadius: 1,
                    bgcolor: 'action.hover',
                    alignItems: 'flex-start',
                  }}
                  control={
                    <Checkbox
                      size="small"
                      checked={acknowledged}
                      onChange={(_, checked) => setAcknowledged(checked)}
                      sx={{ p: 0, mr: 1.25, mt: 0.25 }}
                    />
                  }
                  label={
                    <Typography variant="body2">
                      {Messages.dialog.confirm}
                    </Typography>
                  }
                />
              )}
            </Stack>
          </DialogContent>
          <DialogActions>
            <Button variant="text" onClick={close} disabled={busy}>
              {Messages.dialog.cancel}
            </Button>
            <Button
              variant="contained"
              disabled={busy || (needsAck && !acknowledged)}
              onClick={() => {
                setAcknowledged(false);
                onConfirm(app);
              }}
            >
              {app.state === 'available'
                ? Messages.actions.getApp
                : Messages.actions.enable}
            </Button>
          </DialogActions>
        </>
      )}
    </Dialog>
  );
};

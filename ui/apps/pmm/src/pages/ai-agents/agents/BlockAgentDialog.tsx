import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip, Dialog, DialogTitle } from '@percona/peak-ui';
import { useAgentKeys } from 'hooks/api/useAiGovernance';
import type { FC } from 'react';
import { governanceErrorMessage } from '../aiAgents.utils';
import { Messages } from './agent.messages';

const M = Messages.controls.blockDialog;
const K = Messages.keys;

export const BlockAgentDialog: FC<{
  name: string;
  busy: boolean;
  onClose: () => void;
  onConfirm: () => void;
}> = ({ name, busy, onClose, onConfirm }) => {
  const { data, isLoading, error } = useAgentKeys(name);
  const toBlock = (data ?? []).filter((k) => !k.blocked);
  const outside = toBlock.filter((k) => k.issuedBy === 'gateway').length;
  const titleId = `ai-agent-block-title-${name}`;

  return (
    <Dialog
      open
      onClose={onClose}
      maxWidth="sm"
      fullWidth
      aria-labelledby={titleId}
      data-testid="ai-agent-block-dialog"
    >
      <DialogTitle id={titleId} onClose={onClose}>
        {M.title(name)}
      </DialogTitle>
      <DialogContent>
        <Typography component="ul" variant="body2" sx={{ mt: 0, mb: 2, pl: 3 }}>
          {M.effects.map((effect) => (
            <li key={effect}>{effect}</li>
          ))}
        </Typography>
        {error ? (
          <Alert severity="warning">
            {M.listFailed(governanceErrorMessage(error))}
          </Alert>
        ) : isLoading ? (
          <Skeleton variant="rounded" height={72} />
        ) : (
          <Stack sx={{ gap: 1.5 }}>
            <Typography variant="subtitle2">{M.keys}</Typography>
            {toBlock.length ? (
              <Stack
                component="ul"
                data-testid="ai-agent-block-keys"
                sx={{ m: 0, p: 0, gap: 0.75, listStyle: 'none' }}
              >
                {toBlock.map((k) => (
                  <Stack
                    component="li"
                    key={k.id}
                    direction="row"
                    sx={{ gap: 1, alignItems: 'center', minWidth: 0 }}
                  >
                    <Typography variant="body2" noWrap sx={{ minWidth: 0 }}>
                      {k.alias || k.name}
                    </Typography>
                    <Typography
                      variant="caption"
                      noWrap
                      sx={{ color: 'text.secondary', fontFamily: 'monospace' }}
                    >
                      {k.name}
                    </Typography>
                    <Chip
                      size="small"
                      variant="outlined"
                      color={k.issuedBy === 'pmm' ? 'default' : 'info'}
                      label={K.madeBy[k.issuedBy]}
                      sx={{ ml: 'auto', flexShrink: 0 }}
                    />
                  </Stack>
                ))}
              </Stack>
            ) : (
              <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                {M.noKeys}
              </Typography>
            )}
            {outside > 0 && (
              <Alert severity="info" data-testid="ai-agent-block-outside">
                {M.outside(outside)}
              </Alert>
            )}
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button
          variant="text"
          onClick={onClose}
          data-testid="ai-agent-block-cancel"
        >
          {M.cancel}
        </Button>
        <Button
          variant="contained"
          color="error"
          onClick={onConfirm}
          disabled={busy}
          data-testid="ai-agent-block-confirm"
        >
          {M.confirm}
        </Button>
      </DialogActions>
    </Dialog>
  );
};

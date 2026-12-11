import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import { useClaimAgent } from 'hooks/api/useAiControlPlane';
import { enqueueSnackbar } from 'notistack';
import { type FC, useState } from 'react';
import type { InventoryAgent } from 'types/aiControlPlane.types';
import { governanceErrorMessage } from '../aiAgents.utils';
import { Messages } from './agents.messages';

export const ClaimDialog: FC<{
  agent: InventoryAgent;
  onClose: () => void;
}> = ({ agent, onClose }) => {
  const [owner, setOwner] = useState(agent.owner);
  const [team, setTeam] = useState(agent.team);
  const [description, setDescription] = useState(agent.description);
  const { mutate, isPending } = useClaimAgent();
  const titleId = `ai-claim-title-${agent.name}`;
  const M = Messages.claimDialog;

  return (
    <Dialog
      open
      onClose={onClose}
      maxWidth="sm"
      fullWidth
      aria-labelledby={titleId}
      data-testid="ai-claim-dialog"
    >
      <DialogTitle id={titleId} onClose={onClose}>
        {Messages.claimFor(agent.name)}
      </DialogTitle>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          mutate(
            {
              name: agent.name,
              claim: {
                owner: owner.trim(),
                team: team.trim(),
                description: description.trim(),
              },
            },
            {
              onSuccess: () => {
                enqueueSnackbar(M.done(agent.name), { variant: 'success' });
                onClose();
              },
              onError: (err) =>
                enqueueSnackbar(governanceErrorMessage(err), {
                  variant: 'error',
                }),
            }
          );
        }}
      >
        <DialogContent>
          <Stack sx={{ gap: 2.5, pt: 0.5 }}>
            <Typography variant="body2" sx={{ color: 'text.secondary' }}>
              {M.help}
            </Typography>
            <TextField
              autoFocus
              required
              label={M.owner}
              helperText={M.ownerHelp}
              value={owner}
              onChange={(e) => setOwner(e.target.value)}
              slotProps={{ htmlInput: { 'data-testid': 'ai-claim-owner' } }}
            />
            <TextField
              label={M.team}
              value={team}
              onChange={(e) => setTeam(e.target.value)}
              slotProps={{ htmlInput: { 'data-testid': 'ai-claim-team' } }}
            />
            <TextField
              label={M.description}
              value={description}
              multiline
              minRows={2}
              onChange={(e) => setDescription(e.target.value)}
              slotProps={{
                htmlInput: { 'data-testid': 'ai-claim-description' },
              }}
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button variant="text" onClick={onClose}>
            {M.cancel}
          </Button>
          <Button
            type="submit"
            variant="contained"
            disabled={!owner.trim() || isPending}
            data-testid="ai-claim-submit"
          >
            {M.save}
          </Button>
        </DialogActions>
      </form>
    </Dialog>
  );
};

import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import Typography from '@mui/material/Typography';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import { useRemoveAgent } from 'hooks/api/useAiGovernance';
import { enqueueSnackbar } from 'notistack';
import type { FC } from 'react';
import type { AgentRemoveResult } from 'types/aiGovernance.types';
import { Messages } from '../AiAgentsPage.messages';
import { governanceErrorMessage } from '../aiAgents.utils';

const removeProblems = ({
  gateway,
  telemetryToken,
}: AgentRemoveResult): string[] => [
  ...(gateway === 'ok' ? [] : [Messages.agents.remove.gatewayFailed(gateway)]),
  ...(telemetryToken === undefined || telemetryToken === 'ok'
    ? []
    : [Messages.agents.remove.telemetryFailed(telemetryToken)]),
];

export const RemoveAgentDialog: FC<{
  name: string;
  onClose: () => void;
  onRemoved?: () => void;
}> = ({ name, onClose, onRemoved }) => {
  const { mutate, isPending } = useRemoveAgent();
  const titleId = `ai-agent-remove-title-${name}`;

  const confirm = () =>
    mutate(name, {
      onSuccess: (result) => {
        const problems = removeProblems(result);
        if (problems.length) {
          enqueueSnackbar(Messages.agents.remove.partlyDone(name, problems), {
            variant: 'warning',
          });
        } else {
          enqueueSnackbar(Messages.agents.remove.done(name), {
            variant: 'success',
          });
        }
        onClose();
        onRemoved?.();
      },
      onError: (e) =>
        enqueueSnackbar(governanceErrorMessage(e), { variant: 'error' }),
    });

  return (
    <Dialog
      open
      onClose={onClose}
      maxWidth="sm"
      fullWidth
      aria-labelledby={titleId}
      data-testid="ai-agent-remove-dialog"
    >
      <DialogTitle id={titleId} onClose={onClose}>
        {Messages.agents.remove.title}
      </DialogTitle>
      <DialogContent>
        <Alert severity="warning" sx={{ mb: 2 }}>
          {Messages.agents.remove.warning}
        </Alert>
        <Typography data-testid="ai-agent-remove-message">
          {Messages.agents.remove.message(name)}
        </Typography>
        <Typography
          component="ul"
          variant="body2"
          color="text.secondary"
          sx={{ mt: 2, mb: 0, pl: 3 }}
        >
          {Messages.agents.remove.effects.map((effect) => (
            <li key={effect}>{effect}</li>
          ))}
        </Typography>
      </DialogContent>
      <DialogActions>
        <Button
          variant="text"
          onClick={onClose}
          data-testid="ai-agent-remove-cancel"
        >
          {Messages.agents.cancel}
        </Button>
        <Button
          variant="contained"
          color="error"
          onClick={confirm}
          disabled={isPending}
          data-testid="ai-agent-remove-confirm"
        >
          {Messages.agents.remove.confirm}
        </Button>
      </DialogActions>
    </Dialog>
  );
};

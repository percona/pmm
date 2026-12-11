import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import TextField from '@mui/material/TextField';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import { type FC, useState } from 'react';
import { Messages } from '../AiAgentsPage.messages';

export const BudgetDialog: FC<{
  agent: { name: string; maxBudget: number };
  onClose: () => void;
  onSubmit: (maxBudget: number) => void;
}> = ({ agent, onClose, onSubmit }) => {
  const [value, setValue] = useState(String(agent.maxBudget));
  const maxBudget = Number(value);
  const isValid = value !== '' && Number.isFinite(maxBudget) && maxBudget >= 0;
  const titleId = `ai-agent-budget-title-${agent.name}`;

  return (
    <Dialog
      open
      onClose={onClose}
      maxWidth="xs"
      fullWidth
      aria-labelledby={titleId}
      data-testid={`ai-agent-budget-dialog-${agent.name}`}
    >
      <DialogTitle id={titleId} onClose={onClose}>
        {Messages.agents.budgetTitle(agent.name)}
      </DialogTitle>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (isValid) {
            onSubmit(maxBudget);
          }
        }}
      >
        <DialogContent>
          <TextField
            autoFocus
            fullWidth
            type="number"
            label={Messages.agents.budget}
            value={value}
            onChange={(e) => setValue(e.target.value)}
            error={!isValid}
            helperText={Messages.agents.budgetHelp}
            slotProps={{
              htmlInput: {
                min: 0,
                step: 0.01,
                'data-testid': `ai-agent-budget-input-${agent.name}`,
              },
            }}
            sx={{ mt: 1 }}
          />
        </DialogContent>
        <DialogActions>
          <Button variant="text" onClick={onClose}>
            {Messages.agents.cancel}
          </Button>
          <Button
            type="submit"
            variant="contained"
            disabled={!isValid}
            data-testid={`ai-agent-budget-submit-${agent.name}`}
          >
            {Messages.agents.setBudget}
          </Button>
        </DialogActions>
      </form>
    </Dialog>
  );
};

import { FC } from 'react';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import CheckCircleIcon from '@mui/icons-material/CheckCircle';
import ErrorIcon from '@mui/icons-material/Error';
import { AssistantStep } from 'types/home.types';

interface StreamStepsProps {
  steps: AssistantStep[];
  running: boolean;
  onStop: () => void;
}

export const StreamSteps: FC<StreamStepsProps> = ({
  steps,
  running,
  onStop,
}) => (
  <Stack spacing={0.5}>
    {steps.map((step, i) => (
      <Stack key={i} direction="row" spacing={1} alignItems="center">
        {step.ok ? (
          <CheckCircleIcon fontSize="small" color="success" />
        ) : (
          <ErrorIcon fontSize="small" color="error" />
        )}
        <Typography variant="body2">{step.summary || step.tool}</Typography>
      </Stack>
    ))}
    {running && (
      <div>
        <Button size="small" variant="outlined" onClick={onStop}>
          Stop
        </Button>
      </div>
    )}
  </Stack>
);

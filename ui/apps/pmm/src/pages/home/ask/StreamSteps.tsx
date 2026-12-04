import { FC } from 'react';
import Box from '@mui/material/Box';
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
      <Stack key={i} direction="row" spacing={1} alignItems="flex-start">
        {step.ok ? (
          <CheckCircleIcon
            fontSize="small"
            color="success"
            titleAccess="Succeeded"
          />
        ) : (
          <ErrorIcon fontSize="small" color="error" titleAccess="Failed" />
        )}
        <Box sx={{ minWidth: 0 }}>
          <Typography variant="body2">{step.tool}</Typography>
          {step.summary && (
            <Typography
              variant="caption"
              color="text.secondary"
              sx={{ display: 'block', overflowWrap: 'anywhere' }}
            >
              {step.summary}
            </Typography>
          )}
        </Box>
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

import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { FC, ReactNode } from 'react';
import { StepIcon } from './StepIcon';
import { groupSteps, groupText, isToolStep } from './steps';
import { Messages } from './steps.messages';
import type { Step, StepState } from './steps.types';

const VISIBLE_GROUPS = 5;

const Line: FC<{ state: StepState; children: ReactNode }> = ({
  state,
  children,
}) => (
  <Stack component="li" direction="row" gap={1}>
    <StepIcon state={state} />
    <Typography
      variant="body2"
      component="span"
      color={state === 'running' ? 'text.primary' : 'text.secondary'}
      sx={{ minWidth: 0, overflowWrap: 'anywhere' }}
    >
      {children}
    </Typography>
  </Stack>
);

// What the assistant is doing, while the answer is written.
export const LiveSteps: FC<{ steps: Step[] }> = ({ steps }) => {
  const groups = groupSteps(steps.filter(isToolStep));
  const earlier = groups.length - VISIBLE_GROUPS;
  const last = steps.at(-1);

  return (
    <Stack component="ul" gap={0.5} data-testid="assistant-live-steps">
      {earlier > 0 && (
        <Typography component="li" variant="caption" color="text.secondary">
          {Messages.earlier(earlier)}
        </Typography>
      )}
      {groups.slice(-VISIBLE_GROUPS).map((group) => (
        <Line key={group.id} state={group.state}>
          {groupText(group)}
        </Line>
      ))}
      {last?.type === 'reasoning' && last.state === 'running' && (
        <Line state="running">{Messages.thinking}</Line>
      )}
    </Stack>
  );
};

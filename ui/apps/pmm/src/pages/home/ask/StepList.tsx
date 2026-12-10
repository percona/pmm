import { FC, useEffect, useState } from 'react';
import Button from '@mui/material/Button';
import CircularProgress from '@mui/material/CircularProgress';
import LinearProgress from '@mui/material/LinearProgress';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import AutorenewIcon from '@mui/icons-material/Autorenew';
import CheckCircleIcon from '@mui/icons-material/CheckCircle';
import ErrorIcon from '@mui/icons-material/Error';
import { AssistantStep } from 'types/home.types';
import { StepGroup, groupSteps } from './steps';

const VISIBLE_GROUPS = 5;

interface StepListProps {
  steps: AssistantStep[];
  titles: Record<string, string>;
  running: boolean;
  onStop?: () => void;
}

const GroupIcon: FC<{ group: StepGroup }> = ({ group }) => {
  if (!group.lastOk) {
    return <ErrorIcon fontSize="small" color="error" titleAccess="Failed" />;
  }
  if (group.failed > 0) {
    return (
      <AutorenewIcon fontSize="small" color="warning" titleAccess="Retried" />
    );
  }
  return (
    <CheckCircleIcon fontSize="small" color="success" titleAccess="Succeeded" />
  );
};

const groupText = (group: StepGroup) => {
  let text = group.label;
  if (group.count > 1) {
    text += ` ×${group.count}`;
  }
  if (group.failed > 0 && group.lastOk) {
    text += ` · ${group.failed} retried`;
  }
  return text;
};

export const StepList: FC<StepListProps> = ({
  steps,
  titles,
  running,
  onStop,
}) => {
  const [seconds, setSeconds] = useState(0);
  const [showAll, setShowAll] = useState(false);

  useEffect(() => {
    if (!running) {
      return undefined;
    }
    setSeconds(0);
    const timer = setInterval(() => setSeconds((s) => s + 1), 1000);
    return () => clearInterval(timer);
  }, [running]);

  const groups = groupSteps(steps, titles);
  const shown = showAll ? groups : groups.slice(-VISIBLE_GROUPS);
  const current = groups.at(-1);

  return (
    <Stack spacing={1}>
      {running && (
        <Stack spacing={0.5}>
          <Stack direction="row" spacing={1} alignItems="center">
            <CircularProgress size={14} />
            <Typography variant="body2">
              {current?.label ?? 'Starting'}
            </Typography>
            <Typography variant="caption" color="text.secondary">
              {`${steps.length} ${steps.length === 1 ? 'step' : 'steps'} · ${seconds} s`}
            </Typography>
            {onStop && (
              <Button size="small" variant="outlined" onClick={onStop}>
                Stop
              </Button>
            )}
          </Stack>
          <LinearProgress />
        </Stack>
      )}
      <Stack spacing={0.5}>
        {shown.map((group, i) => (
          <Stack key={i} spacing={0.25}>
            <Stack direction="row" spacing={1} alignItems="center">
              <GroupIcon group={group} />
              <Typography variant="body2">{groupText(group)}</Typography>
            </Stack>
            {showAll &&
              group.steps.map(
                (step, j) =>
                  step.summary && (
                    <Typography
                      key={j}
                      variant="caption"
                      color="text.secondary"
                      sx={{ pl: 3.5, overflowWrap: 'anywhere' }}
                    >
                      {step.summary}
                    </Typography>
                  )
              )}
          </Stack>
        ))}
      </Stack>
      {!showAll && groups.length > VISIBLE_GROUPS && (
        <div>
          <Button size="small" onClick={() => setShowAll(true)}>
            Show all steps
          </Button>
        </div>
      )}
    </Stack>
  );
};

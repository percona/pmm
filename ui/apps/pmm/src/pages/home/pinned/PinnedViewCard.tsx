import { FC, useState } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import CardActions from '@mui/material/CardActions';
import CardContent from '@mui/material/CardContent';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import {
  useAssistantStatus,
  useDeleteView,
  useUpdatePin,
} from 'hooks/api/useHome';
import { Pin, TimeWindow } from 'types/home.types';
import { PromptBox } from '../ask/PromptBox';
import { StepList } from '../ask/StepList';
import { stepTitles } from '../ask/steps';
import { useAssistantStream } from '../ask/useAssistantStream';
import { formatWrittenAt, isCompleteView } from '../home.utils';
import { ShareDialog } from '../share/ShareDialog';
import { ViewRenderer } from '../view/ViewRenderer';

interface PinnedViewCardProps {
  pin: Pin;
  window: TimeWindow;
  pageRange: string;
  refreshWindow: () => Date;
}

export const PinnedViewCard: FC<PinnedViewCardProps> = ({
  pin,
  window,
  pageRange,
  refreshWindow,
}) => {
  const { id, spec } = pin;
  const { data: hasModel } = useAssistantStatus();
  const [following, setFollowing] = useState(false);
  const [sharing, setSharing] = useState(false);
  const stream = useAssistantStream(spec);
  const { reset } = stream;
  const update = useUpdatePin();
  const remove = useDeleteView();

  const startFollowUp = () => {
    reset(spec);
    setFollowing(true);
  };

  const closeFollowUp = () => {
    reset();
    setFollowing(false);
  };

  const updatePin = () => {
    if (!isCompleteView(stream.view)) {
      return;
    }
    update.mutate({ id, spec: stream.view }, { onSuccess: closeFollowUp });
  };

  const running = stream.status === 'running';
  const complete = isCompleteView(stream.view);
  const changed = stream.view !== null && stream.view !== spec;
  const writtenAt = formatWrittenAt(spec.writtenAt);

  return (
    <Card variant="outlined">
      <CardContent>
        <Stack spacing={2}>
          <Stack spacing={0.5}>
            <Typography variant="h3">{spec.title}</Typography>
            {writtenAt && (
              <Typography variant="caption" color="text.secondary">
                {writtenAt}
              </Typography>
            )}
          </Stack>
          <ViewRenderer
            view={spec}
            window={window}
            onClearRange={() =>
              update.mutate({ id, spec: { ...spec, range: '' } })
            }
          />
          {following && (
            <Stack spacing={1}>
              {complete && (
                <PromptBox
                  label="Ask a follow-up"
                  buttonLabel="Send"
                  disabled={running}
                  onSubmit={(prompt) =>
                    stream.ask(prompt, pageRange, refreshWindow())
                  }
                />
              )}
              {(running || stream.steps.length > 0) && (
                <StepList
                  steps={stream.steps}
                  titles={stepTitles(stream.view?.blocks)}
                  running={running}
                  onStop={stream.stop}
                />
              )}
              {changed && stream.view && (
                <ViewRenderer view={stream.view} window={window} />
              )}
              {stream.message && (
                <Typography variant="body2">{stream.message}</Typography>
              )}
              {stream.error && <Alert severity="error">{stream.error}</Alert>}
              {update.error && (
                <Alert severity="error">{update.error.message}</Alert>
              )}
              <Stack direction="row" spacing={1}>
                <Button
                  variant="contained"
                  disabled={
                    !changed || !complete || running || update.isPending
                  }
                  onClick={updatePin}
                >
                  Update pin
                </Button>
                <Button onClick={closeFollowUp}>Cancel</Button>
              </Stack>
            </Stack>
          )}
        </Stack>
      </CardContent>
      <CardActions>
        {hasModel && !following && (
          <Button onClick={startFollowUp}>Ask a follow-up</Button>
        )}
        <Button onClick={() => setSharing(true)}>Share</Button>
        <Button
          color="error"
          disabled={remove.isPending}
          onClick={() => remove.mutate(id)}
        >
          Unpin
        </Button>
      </CardActions>
      {sharing && (
        <ShareDialog
          spec={spec}
          window={window}
          onClose={() => setSharing(false)}
        />
      )}
    </Card>
  );
};

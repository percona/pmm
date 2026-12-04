import { FC, useState } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import CardActions from '@mui/material/CardActions';
import CardContent from '@mui/material/CardContent';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useDeleteView, useUpdatePin } from 'hooks/api/useHome';
import { Pin, TimeWindow } from 'types/home.types';
import { PromptBox } from '../ask/PromptBox';
import { StreamSteps } from '../ask/StreamSteps';
import { useAssistantStream } from '../ask/useAssistantStream';
import { ShareDialog } from '../share/ShareDialog';
import { ViewRenderer } from '../view/ViewRenderer';

interface PinnedViewCardProps {
  pin: Pin;
  window: TimeWindow;
  pageRange: string;
}

export const PinnedViewCard: FC<PinnedViewCardProps> = ({
  pin,
  window,
  pageRange,
}) => {
  const { id, spec } = pin;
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
    if (!stream.view) {
      return;
    }
    update.mutate({ id, spec: stream.view }, { onSuccess: closeFollowUp });
  };

  const running = stream.status === 'running';
  const changed = stream.view !== null && stream.view !== spec;

  return (
    <Card variant="outlined">
      <CardContent>
        <Stack spacing={2}>
          <Typography variant="h3">{spec.title}</Typography>
          <ViewRenderer
            view={spec}
            window={window}
            onClearRange={() =>
              update.mutate({ id, spec: { ...spec, range: '' } })
            }
          />
          {following && (
            <Stack spacing={1}>
              <PromptBox
                label="Ask a follow-up"
                buttonLabel="Send"
                disabled={running}
                onSubmit={(prompt) => stream.ask(prompt, pageRange)}
              />
              {(running || stream.steps.length > 0) && (
                <StreamSteps
                  steps={stream.steps}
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
                  disabled={!changed || running || update.isPending}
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
        {!following && <Button onClick={startFollowUp}>Ask a follow-up</Button>}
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

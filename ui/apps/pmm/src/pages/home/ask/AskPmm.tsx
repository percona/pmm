import { FC, useCallback, useEffect, useRef, useState } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import {
  useAssistantStatus,
  usePinView,
  useUpdatePin,
} from 'hooks/api/useHome';
import { TimeWindow, View } from 'types/home.types';
import { formatWrittenAt, isCompleteView } from '../home.utils';
import { ShareDialog } from '../share/ShareDialog';
import { ViewRenderer } from '../view/ViewRenderer';
import { PromptBox } from './PromptBox';
import { StepList } from './StepList';
import { stepTitles } from './steps';
import { useAssistantStream } from './useAssistantStream';

export interface AskRequest {
  id: number;
  prompt: string;
}

interface AskPmmProps {
  pageRange: string;
  window: TimeWindow;
  refreshWindow: () => Date;
  request?: AskRequest | null;
}

// The pin made from the answer on show, and the version of the answer it holds.
interface PinnedAnswer {
  id: string;
  view: View;
}

export const NO_MODEL_TEXT =
  "Configure a model, or connect your own agent to PMM's MCP endpoint to pin answers to your Home.";

export const AskPmm: FC<AskPmmProps> = ({
  pageRange,
  window,
  refreshWindow,
  request,
}) => {
  const { data: hasModel, isLoading } = useAssistantStatus();
  const { status, steps, view, message, error, ask, stop, reset, clearRange } =
    useAssistantStream();
  const pin = usePinView();
  const update = useUpdatePin();
  const [pinned, setPinned] = useState<PinnedAnswer | null>(null);
  const [sharing, setSharing] = useState(false);
  const handled = useRef<number | null>(null);

  const { reset: resetPin } = pin;
  const { reset: resetUpdate } = update;
  const submit = useCallback(
    (prompt: string) => {
      reset();
      resetPin();
      resetUpdate();
      setPinned(null);
      ask(prompt, pageRange, refreshWindow());
    },
    [reset, resetPin, resetUpdate, ask, pageRange, refreshWindow]
  );

  useEffect(() => {
    if (!request || isLoading || handled.current === request.id) {
      return;
    }
    handled.current = request.id;
    if (hasModel) {
      submit(request.prompt);
    }
  }, [request, isLoading, hasModel, submit]);

  const running = status === 'running';

  if (isLoading) {
    return null;
  }

  if (!hasModel) {
    return (
      <Typography variant="body2" color="text.secondary">
        {NO_MODEL_TEXT}
      </Typography>
    );
  }

  const save = (answer: View) => {
    if (pinned) {
      update.mutate(
        { id: pinned.id, spec: answer },
        { onSuccess: () => setPinned({ id: pinned.id, view: answer }) }
      );
      return;
    }
    pin.mutate(answer, {
      onSuccess: ({ id }) => setPinned({ id, view: answer }),
    });
  };

  let pinLabel = 'Pin';
  if (pinned) {
    pinLabel = pinned.view === view ? 'Pinned' : 'Update pin';
  }
  const saveError = pin.error ?? update.error;

  return (
    <Stack spacing={2}>
      <PromptBox
        label="Ask PMM"
        buttonLabel="Ask"
        disabled={running}
        onSubmit={submit}
      />
      {(running || steps.length > 0) && (
        <StepList
          steps={steps}
          titles={stepTitles(view?.blocks)}
          running={running}
          onStop={stop}
        />
      )}
      {view && (
        <Stack spacing={1}>
          {view.title && <Typography variant="h3">{view.title}</Typography>}
          <ViewRenderer view={view} window={window} onClearRange={clearRange} />
        </Stack>
      )}
      {message && <Typography variant="body2">{message}</Typography>}
      {error && <Alert severity="error">{error}</Alert>}
      {isCompleteView(view) && !running && (
        <Stack spacing={1}>
          {formatWrittenAt(view.writtenAt) && (
            <Typography variant="caption" color="text.secondary">
              {formatWrittenAt(view.writtenAt)}
            </Typography>
          )}
          <PromptBox
            label="Ask a follow-up"
            buttonLabel="Send"
            onSubmit={(prompt) => {
              resetPin();
              resetUpdate();
              ask(prompt, pageRange, refreshWindow());
            }}
          />
          <Stack direction="row" spacing={1}>
            <Button
              variant="outlined"
              disabled={
                pin.isPending || update.isPending || pinLabel === 'Pinned'
              }
              onClick={() => save(view)}
            >
              {pinLabel}
            </Button>
            <Button variant="outlined" onClick={() => setSharing(true)}>
              Share
            </Button>
          </Stack>
          {saveError && <Alert severity="error">{saveError.message}</Alert>}
        </Stack>
      )}
      {sharing && isCompleteView(view) && (
        <ShareDialog
          spec={view}
          window={window}
          onClose={() => setSharing(false)}
        />
      )}
    </Stack>
  );
};

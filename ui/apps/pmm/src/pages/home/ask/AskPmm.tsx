import { FC, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useAssistantStatus, usePinView } from 'hooks/api/useHome';
import { TimeWindow } from 'types/home.types';
import { ShareDialog } from '../share/ShareDialog';
import { ViewRenderer } from '../view/ViewRenderer';
import { PromptBox } from './PromptBox';
import { StreamSteps } from './StreamSteps';
import { useAssistantStream } from './useAssistantStream';

export interface AskRequest {
  id: number;
  prompt: string;
}

interface AskPmmProps {
  pageRange: string;
  window: TimeWindow;
  request?: AskRequest | null;
}

export const NO_MODEL_TEXT =
  "Configure a model, or connect your own agent to PMM's MCP endpoint to pin answers to your Home.";

const formatWrittenAt = (writtenAt?: string) => {
  if (!writtenAt) {
    return '';
  }
  const date = new Date(writtenAt);
  if (Number.isNaN(date.getTime())) {
    return '';
  }
  return `written at ${date.toLocaleTimeString([], {
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })}`;
};

export const AskPmm: FC<AskPmmProps> = ({ pageRange, window, request }) => {
  const { data: hasModel, isLoading } = useAssistantStatus();
  const { status, steps, view, message, error, ask, stop, reset } =
    useAssistantStream();
  const pin = usePinView();
  const [rangeCleared, setRangeCleared] = useState(false);
  const [sharing, setSharing] = useState(false);
  const handled = useRef<number | null>(null);

  const { reset: resetPin } = pin;
  const submit = useCallback(
    (prompt: string) => {
      reset();
      setRangeCleared(false);
      resetPin();
      ask(prompt, pageRange);
    },
    [reset, resetPin, ask, pageRange]
  );

  useEffect(() => {
    if (!request || handled.current === request.id) {
      return;
    }
    handled.current = request.id;
    submit(request.prompt);
  }, [request, submit]);

  const shown = useMemo(
    () => (view && rangeCleared ? { ...view, range: undefined } : view),
    [view, rangeCleared]
  );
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

  return (
    <Stack spacing={2}>
      <PromptBox
        label="Ask PMM"
        buttonLabel="Ask"
        disabled={running}
        onSubmit={submit}
      />
      {(running || steps.length > 0) && (
        <StreamSteps steps={steps} running={running} onStop={stop} />
      )}
      {shown && (
        <ViewRenderer
          view={shown}
          window={window}
          onClearRange={() => setRangeCleared(true)}
        />
      )}
      {message && <Typography variant="body2">{message}</Typography>}
      {error && <Alert severity="error">{error}</Alert>}
      {shown && !running && (
        <Stack spacing={1}>
          {formatWrittenAt(shown.writtenAt) && (
            <Typography variant="caption" color="text.secondary">
              {formatWrittenAt(shown.writtenAt)}
            </Typography>
          )}
          <PromptBox
            label="Ask a follow-up"
            buttonLabel="Send"
            onSubmit={(prompt) => {
              resetPin();
              ask(prompt, pageRange);
            }}
          />
          <Stack direction="row" spacing={1}>
            <Button
              variant="outlined"
              disabled={pin.isPending || pin.isSuccess}
              onClick={() => pin.mutate(shown)}
            >
              {pin.isSuccess ? 'Pinned' : 'Pin'}
            </Button>
            <Button variant="outlined" onClick={() => setSharing(true)}>
              Share
            </Button>
          </Stack>
          {pin.error && <Alert severity="error">{pin.error.message}</Alert>}
        </Stack>
      )}
      {sharing && shown && (
        <ShareDialog
          spec={shown}
          window={window}
          onClose={() => setSharing(false)}
        />
      )}
    </Stack>
  );
};

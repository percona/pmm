import {
  FC,
  ReactNode,
  Ref,
  useCallback,
  useEffect,
  useRef,
  useState,
} from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { alpha } from '@mui/material/styles';
import AutoAwesomeIcon from '@mui/icons-material/AutoAwesome';
import PushPinOutlinedIcon from '@mui/icons-material/PushPinOutlined';
import ShareOutlinedIcon from '@mui/icons-material/ShareOutlined';
import {
  useAssistantStatus,
  usePinView,
  useUpdatePin,
} from 'hooks/api/useHome';
import { TimeWindow, View } from 'types/home.types';
import { formatWrittenAt, isCompleteView } from '../home.utils';
import { ShareDialog } from '../share/ShareDialog';
import { AnswerCard } from '../view/AnswerCard';
import { ASK_SUGGESTIONS, PromptBox } from './PromptBox';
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

const AskCard: FC<{ children: ReactNode; cardRef?: Ref<HTMLDivElement> }> = ({
  children,
  cardRef,
}) => (
  <Paper
    ref={cardRef}
    variant="outlined"
    sx={(theme) => ({
      borderColor: 'primary.main',
      bgcolor: alpha(theme.palette.primary.main, 0.04),
      borderRadius: 3,
      p: 2,
    })}
  >
    <Stack spacing={2}>
      <Stack direction="row" spacing={1} alignItems="center">
        <AutoAwesomeIcon sx={{ color: 'primary.main' }} />
        <Typography variant="h6" component="h2">
          Ask PMM
        </Typography>
        <Typography
          variant="caption"
          color="text.secondary"
          sx={{ ml: 'auto !important' }}
        >
          AI · answers with live data
        </Typography>
      </Stack>
      {children}
    </Stack>
  </Paper>
);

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
  const [prompt, setPrompt] = useState('');
  const [sharing, setSharing] = useState(false);
  const handled = useRef<number | null>(null);
  const card = useRef<HTMLDivElement>(null);

  const { reset: resetPin } = pin;
  const { reset: resetUpdate } = update;
  const submit = useCallback(
    (text: string) => {
      setPrompt(text);
      reset();
      resetPin();
      resetUpdate();
      setPinned(null);
      ask(text, pageRange, refreshWindow());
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
      card.current?.scrollIntoView?.({ block: 'start', behavior: 'smooth' });
    }
  }, [request, isLoading, hasModel, submit]);

  const running = status === 'running';

  if (isLoading) {
    return null;
  }

  if (!hasModel) {
    return (
      <AskCard cardRef={card}>
        <Typography variant="body2" color="text.secondary">
          {NO_MODEL_TEXT}
        </Typography>
      </AskCard>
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

  const complete = isCompleteView(view) && !running;
  const hasAnswer =
    running ||
    !!view ||
    !!message ||
    !!error ||
    steps.length > 0 ||
    status === 'stopped';

  const actions = complete && (
    <Stack direction="row" spacing={1}>
      <Button
        size="small"
        variant="outlined"
        startIcon={<PushPinOutlinedIcon />}
        disabled={pin.isPending || update.isPending || pinLabel === 'Pinned'}
        onClick={() => save(view)}
      >
        {pinLabel}
      </Button>
      <Button
        size="small"
        variant="outlined"
        startIcon={<ShareOutlinedIcon />}
        onClick={() => setSharing(true)}
      >
        Share
      </Button>
    </Stack>
  );

  const footer = complete && (
    <Stack spacing={1}>
      <PromptBox
        label="Ask a follow-up"
        buttonLabel="Send"
        onSubmit={(followUp) => {
          resetPin();
          resetUpdate();
          setPrompt(followUp);
          ask(followUp, pageRange, refreshWindow());
        }}
      />
      {saveError && <Alert severity="error">{saveError.message}</Alert>}
    </Stack>
  );

  return (
    <AskCard cardRef={card}>
      <PromptBox
        label="Ask PMM"
        buttonLabel="Ask"
        placeholder="Ask about your databases…"
        suggestions={!running && !view ? ASK_SUGGESTIONS : undefined}
        disabled={running}
        onSubmit={submit}
      />
      {hasAnswer && (
        <AnswerCard
          view={view}
          window={window}
          prompt={prompt}
          running={running}
          steps={steps}
          onStop={stop}
          message={message}
          error={error}
          meta={view ? formatWrittenAt(view.writtenAt) : undefined}
          onClearRange={clearRange}
          actions={actions || undefined}
          footer={footer || undefined}
        />
      )}
      {sharing && isCompleteView(view) && (
        <ShareDialog
          spec={view}
          window={window}
          onClose={() => setSharing(false)}
        />
      )}
    </AskCard>
  );
};

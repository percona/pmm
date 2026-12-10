import { FC, useEffect, useRef, useState } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import ChevronRight from '@mui/icons-material/ChevronRight';
import {
  useAssistantStatus,
  useDeleteView,
  useUpdatePin,
} from 'hooks/api/useHome';
import { Pin, TimeWindow } from 'types/home.types';
import { PromptBox } from '../ask/PromptBox';
import { useAssistantStream } from '../ask/useAssistantStream';
import {
  firstSentence,
  formatWrittenAt,
  isCompleteView,
  ownRange,
} from '../home.utils';
import { ShareDialog } from '../share/ShareDialog';
import { AnswerCard } from '../view/AnswerCard';
import { PinSparkline } from './PinSparkline';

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
  const [open, setOpen] = useState(false);
  const [following, setFollowing] = useState(false);
  const [sharing, setSharing] = useState(false);
  const [followUp, setFollowUp] = useState('');
  const openButton = useRef<HTMLButtonElement>(null);
  const title = useRef<HTMLElement>(null);
  const moveFocus = useRef(false);
  const stream = useAssistantStream(spec);
  const { reset } = stream;
  const update = useUpdatePin();
  const remove = useDeleteView();

  useEffect(() => {
    if (!moveFocus.current) {
      return;
    }
    moveFocus.current = false;
    (open ? title : openButton).current?.focus();
  }, [open]);

  const startFollowUp = () => {
    reset(spec);
    setFollowing(true);
  };

  const closeFollowUp = () => {
    reset();
    setFollowUp('');
    setFollowing(false);
  };

  const close = () => {
    moveFocus.current = true;
    closeFollowUp();
    setOpen(false);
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

  if (!open) {
    const text = spec.blocks.find((b) => b.type === 'text')?.text ?? '';
    const summary = firstSentence(text);
    return (
      <Paper variant="outlined" sx={{ borderRadius: 3, p: 2 }}>
        <Stack spacing={1.5}>
          <Box>
            <Typography variant="h6" component="h3">
              {spec.title}
            </Typography>
            <Typography variant="caption" color="text.secondary">
              {ownRange(spec) ? `Last ${ownRange(spec)}` : 'Home range'}
            </Typography>
          </Box>
          {summary && <Typography variant="body2">{summary}</Typography>}
          <PinSparkline
            view={spec}
            window={window}
            action={
              <Button
                ref={openButton}
                size="small"
                endIcon={<ChevronRight />}
                aria-label={`Open ${spec.title}`}
                onClick={() => {
                  moveFocus.current = true;
                  setOpen(true);
                }}
              >
                Open
              </Button>
            }
          />
        </Stack>
      </Paper>
    );
  }

  const showStream =
    running ||
    changed ||
    stream.steps.length > 0 ||
    !!stream.message ||
    !!stream.error;

  return (
    <Box sx={{ gridColumn: '1 / -1' }}>
      <AnswerCard
        view={spec}
        window={window}
        meta={writtenAt}
        titleRef={title}
        onClearRange={() => update.mutate({ id, spec: { ...spec, range: '' } })}
        actions={
          <Stack direction="row" spacing={1}>
            {hasModel && !following && (
              <Button size="small" onClick={startFollowUp}>
                Ask a follow-up
              </Button>
            )}
            <Button
              size="small"
              aria-label={`Share ${spec.title}`}
              onClick={() => setSharing(true)}
            >
              Share
            </Button>
            <Button
              size="small"
              color="error"
              aria-label={`Unpin ${spec.title}`}
              disabled={remove.isPending}
              onClick={() => remove.mutate(id)}
            >
              Unpin
            </Button>
            <Button
              size="small"
              aria-label={`Close ${spec.title}`}
              onClick={close}
            >
              Close
            </Button>
          </Stack>
        }
        footer={
          following && (
            <Stack spacing={1}>
              {complete && (
                <PromptBox
                  label="Ask a follow-up"
                  buttonLabel="Send"
                  disabled={running}
                  onSubmit={(text) => {
                    setFollowUp(text);
                    stream.ask(text, pageRange, refreshWindow());
                  }}
                />
              )}
              {showStream && (
                <AnswerCard
                  view={changed ? stream.view : null}
                  window={window}
                  prompt={followUp}
                  running={running}
                  steps={stream.steps}
                  onStop={stream.stop}
                  message={stream.message}
                  error={stream.error}
                />
              )}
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
          )
        }
      />
      {sharing && (
        <ShareDialog
          spec={spec}
          window={window}
          onClose={() => setSharing(false)}
        />
      )}
    </Box>
  );
};

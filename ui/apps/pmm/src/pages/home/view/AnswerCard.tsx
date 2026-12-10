import { ElementType, FC, ReactNode, Ref, useState } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Paper from '@mui/material/Paper';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { alpha } from '@mui/material/styles';
import AutoAwesomeIcon from '@mui/icons-material/AutoAwesome';
import CloseIcon from '@mui/icons-material/Close';
import { Chip } from '@percona/peak-ui';
import { AssistantStep, TimeWindow, View } from 'types/home.types';
import { StepList } from '../ask/StepList';
import { stepTitles } from '../ask/steps';
import { ownRange } from '../home.utils';
import { ViewRenderer } from './ViewRenderer';

export interface AnswerCardProps {
  view: View | null;
  window: TimeWindow;
  prompt?: string;
  running?: boolean;
  steps?: AssistantStep[];
  onStop?: () => void;
  message?: string;
  error?: string;
  meta?: string;
  actions?: ReactNode;
  banner?: ReactNode;
  footer?: ReactNode;
  shared?: boolean;
  titleComponent?: ElementType;
  titleRef?: Ref<HTMLElement>;
  onClearRange?: () => void;
  onEmptyChange?: (blockId: string, empty: boolean) => void;
}

export const AnswerCard: FC<AnswerCardProps> = ({
  view,
  window,
  prompt,
  running,
  steps,
  onStop,
  message,
  error,
  meta,
  actions,
  banner,
  footer,
  shared,
  titleComponent = 'h3',
  titleRef,
  onClearRange,
  onEmptyChange,
}) => {
  const [showSteps, setShowSteps] = useState(false);
  const [stepsFor, setStepsFor] = useState(prompt);
  if (stepsFor !== prompt) {
    setStepsFor(prompt);
    setShowSteps(false);
  }
  const range = view && !shared ? ownRange(view) : undefined;
  const hasBlocks = !!view && view.blocks.length > 0;
  const hasSteps = !!steps && steps.length > 0;

  let metaText = meta ?? '';
  if (hasSteps && !running) {
    metaText += `${metaText ? ' · ' : ''}${steps.length} ${steps.length === 1 ? 'step' : 'steps'}`;
  }

  return (
    <Paper
      variant="outlined"
      sx={(theme) => ({
        borderColor: alpha(theme.palette.primary.main, 0.45),
        borderRadius: 3,
        p: { xs: 2, md: 2.5 },
      })}
    >
      <Stack spacing={2}>
        {prompt && (running || !view) && (
          <Box>
            <Typography variant="caption" color="text.secondary">
              You asked
            </Typography>
            <Typography variant="body1">{prompt}</Typography>
          </Box>
        )}
        {view?.title && (
          <Stack
            direction="row"
            spacing={2}
            justifyContent="space-between"
            flexWrap="wrap"
            useFlexGap
          >
            <Box sx={{ minWidth: 0 }}>
              <Typography
                variant="h5"
                component={titleComponent}
                ref={titleRef}
                tabIndex={-1}
                sx={{ outline: 'none' }}
              >
                {view.title}
              </Typography>
              <Stack
                direction="row"
                spacing={1}
                alignItems="center"
                flexWrap="wrap"
                useFlexGap
                sx={{ mt: 0.5 }}
              >
                <Chip
                  size="small"
                  variant="outlined"
                  label={
                    <Stack direction="row" spacing={0.5} alignItems="center">
                      <AutoAwesomeIcon
                        sx={{ fontSize: 14, color: 'primary.main' }}
                      />
                      <span>AI answer</span>
                    </Stack>
                  }
                />
                {range && (
                  <Chip
                    size="small"
                    label={`Last ${range}`}
                    onDelete={onClearRange}
                    deleteIcon={
                      onClearRange ? (
                        <span role="button" aria-label="Clear range">
                          <CloseIcon fontSize="inherit" />
                        </span>
                      ) : undefined
                    }
                  />
                )}
                {metaText && (
                  <Typography variant="caption" color="text.secondary">
                    {metaText}
                  </Typography>
                )}
              </Stack>
            </Box>
            {actions && <Box sx={{ flexShrink: 0 }}>{actions}</Box>}
          </Stack>
        )}
        {(running || (hasSteps && (showSteps || !view))) && (
          <StepList
            steps={steps ?? []}
            titles={stepTitles(view?.blocks)}
            running={!!running}
            onStop={onStop}
          />
        )}
        {running && !hasBlocks && (
          <>
            <Box
              sx={{
                display: 'grid',
                gridTemplateColumns: { xs: '1fr', md: 'repeat(2, 1fr)' },
                gap: 2,
              }}
            >
              <Skeleton
                data-testid="block-skeleton"
                variant="rounded"
                height={96}
              />
              <Skeleton
                data-testid="block-skeleton"
                variant="rounded"
                height={96}
              />
            </Box>
            <Typography variant="caption" color="text.secondary">
              Blocks appear here as the assistant adds them.
            </Typography>
          </>
        )}
        {banner}
        {hasBlocks && (
          <ViewRenderer
            view={view}
            window={window}
            shared={shared}
            onEmptyChange={onEmptyChange}
          />
        )}
        {message && (
          <Stack direction="row" spacing={1} alignItems="flex-start">
            <AutoAwesomeIcon
              fontSize="small"
              sx={{ color: 'primary.main', mt: 0.25 }}
            />
            <Typography variant="body2">{message}</Typography>
          </Stack>
        )}
        {error && <Alert severity="error">{error}</Alert>}
        {footer}
        {hasSteps && !running && !!view && (
          <div>
            <Button size="small" onClick={() => setShowSteps((s) => !s)}>
              {showSteps ? 'Hide steps' : 'Show steps'}
            </Button>
          </div>
        )}
      </Stack>
    </Paper>
  );
};

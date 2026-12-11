import CloseIcon from '@mui/icons-material/Close';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { alpha, useTheme } from '@mui/material/styles';
import type { FC, ReactNode } from 'react';
import type { RunDetail, RunStep } from 'types/agentRuns.types';
import { Messages } from '../AgentRuns.messages';
import { formatCost, formatDuration, formatTokens } from '../runs.utils';
import { hue, MONO, Pill, StepIcon } from '../runs.styles';

const Section: FC<{ title: string; children: ReactNode }> = ({
  title,
  children,
}) => (
  <Box>
    <Typography
      variant="caption"
      sx={{
        color: 'text.secondary',
        fontWeight: 600,
        textTransform: 'uppercase',
        letterSpacing: 0.4,
      }}
    >
      {title}
    </Typography>
    <Box sx={{ mt: 0.75 }}>{children}</Box>
  </Box>
);

const Code: FC<{ children: string }> = ({ children }) => (
  <Box
    component="pre"
    sx={(theme) => ({
      m: 0,
      p: 1.25,
      maxHeight: 260,
      overflow: 'auto',
      borderRadius: 1.5,
      fontFamily: MONO,
      fontSize: 13.5,
      lineHeight: 1.55,
      whiteSpace: 'pre-wrap',
      wordBreak: 'break-word',
      bgcolor: alpha(
        theme.palette.text.primary,
        theme.palette.mode === 'dark' ? 0.06 : 0.04
      ),
      border: 1,
      borderColor: 'divider',
    })}
  >
    {children}
  </Box>
);

const Metric: FC<{ label: string; value: string }> = ({ label, value }) => (
  <Box sx={{ minWidth: 0 }}>
    <Typography
      variant="caption"
      sx={{ color: 'text.secondary', display: 'block' }}
    >
      {label}
    </Typography>
    <Typography sx={{ fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}>
      {value}
    </Typography>
  </Box>
);

export const StepPanel: FC<{
  step: RunStep;
  run: RunDetail;
  onClose: () => void;
}> = ({ step, run, onClose }) => {
  const theme = useTheme();
  const durationMs = Math.max(0, step.endUs - step.startUs) / 1000;
  const offsetMs = (step.startUs - run.startUs) / 1000;
  const tokens = step.inputTokens + step.outputTokens;
  const code = step.facts.filter((f) => f.code);
  const plain = step.facts.filter((f) => !f.code);
  const attrs = Object.entries(step.attrs).sort(([a], [b]) =>
    a.localeCompare(b)
  );

  return (
    <Box
      data-testid="step-panel"
      sx={{
        position: 'sticky',
        top: 16,
        maxHeight: 'calc(100vh - 32px)',
        overflow: 'auto',
        borderRadius: 2,
        border: 1,
        borderColor: 'divider',
        bgcolor: 'background.paper',
      }}
    >
      <Stack
        direction="row"
        sx={{
          gap: 1.5,
          p: 2,
          alignItems: 'flex-start',
          borderBottom: 1,
          borderColor: 'divider',
          position: 'sticky',
          top: 0,
          bgcolor: 'background.paper',
          zIndex: 1,
        }}
      >
        <StepIcon step={step} size={34} />
        <Box sx={{ minWidth: 0, flex: 1 }}>
          <Typography variant="caption" sx={{ color: 'text.secondary' }}>
            {Messages.step.kinds[step.kind]}
          </Typography>
          <Typography
            sx={{ fontWeight: 600, wordBreak: 'break-word', lineHeight: 1.35 }}
            data-testid="step-panel-title"
          >
            {step.label}
          </Typography>
          <Stack direction="row" sx={{ gap: 0.75, mt: 1, flexWrap: 'wrap' }}>
            {step.kind !== 'outcome' && step.kind !== 'wait' && (
              <Pill
                label={
                  step.error ? Messages.step.failed : Messages.step.succeeded
                }
                color={hue(theme, step.error ? 'error' : 'ok')}
              />
            )}
            {step.flag && <Pill label={step.flag} color={hue(theme, 'wait')} />}
            {step.waitedMs >= 1 && step.kind !== 'wait' && (
              <Pill
                label={Messages.step.waited(formatDuration(step.waitedMs))}
                color={hue(theme, 'wait')}
                outlined
              />
            )}
          </Stack>
        </Box>
        <IconButton
          size="small"
          onClick={onClose}
          aria-label={Messages.step.close}
          data-testid="step-panel-close"
        >
          <CloseIcon fontSize="small" />
        </IconButton>
      </Stack>

      <Stack sx={{ p: 2, gap: 2.25 }}>
        <Box
          sx={{
            display: 'grid',
            gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
            gap: 1.5,
          }}
        >
          <Metric
            label={Messages.step.startedAt}
            value={`+${formatDuration(offsetMs)}`}
          />
          <Metric
            label={Messages.step.duration}
            value={step.kind === 'outcome' ? '—' : formatDuration(durationMs)}
          />
          {tokens > 0 && (
            <Metric
              label={Messages.step.tokens}
              value={`${formatTokens(step.inputTokens)} in · ${formatTokens(step.outputTokens)} out`}
            />
          )}
          {step.cost !== null && (
            <Metric label={Messages.step.cost} value={formatCost(step.cost)} />
          )}
        </Box>

        {step.error && (
          <Alert
            severity="error"
            sx={{ wordBreak: 'break-word' }}
            data-testid="step-panel-error"
          >
            {step.error}
          </Alert>
        )}

        {code.map((f) => (
          <Section key={f.label} title={f.label}>
            <Code>{f.value}</Code>
          </Section>
        ))}

        {plain.length > 0 && (
          <Section title={Messages.step.details}>
            <Box
              component="dl"
              sx={{
                m: 0,
                display: 'grid',
                gridTemplateColumns: 'minmax(110px, auto) minmax(0, 1fr)',
                columnGap: 2,
                rowGap: 0.75,
              }}
            >
              {plain.map((f, i) => (
                <Box key={`${f.label}-${i}`} sx={{ display: 'contents' }}>
                  <Typography
                    component="dt"
                    variant="body2"
                    sx={{ color: 'text.secondary' }}
                  >
                    {f.label}
                  </Typography>
                  <Typography
                    component="dd"
                    variant="body2"
                    sx={{ m: 0, wordBreak: 'break-word' }}
                  >
                    {f.value}
                  </Typography>
                </Box>
              ))}
            </Box>
          </Section>
        )}

        <Section title={Messages.step.attributes}>
          <Typography
            variant="caption"
            sx={{ color: 'text.secondary', display: 'block', mb: 1 }}
          >
            {Messages.step.attributesHint}
          </Typography>
          <Box
            sx={{
              fontFamily: MONO,
              fontSize: 13,
              display: 'grid',
              gridTemplateColumns: 'minmax(0, 0.9fr) minmax(0, 1.1fr)',
              columnGap: 1.5,
              rowGap: 0.5,
            }}
            data-testid="step-panel-attributes"
          >
            {[
              [Messages.step.span, step.spanName] as const,
              [Messages.step.service, step.service] as const,
              ...attrs,
            ].map(([k, v]) => (
              <Box key={k} sx={{ display: 'contents' }}>
                <Box sx={{ color: 'text.secondary', wordBreak: 'break-all' }}>
                  {k}
                </Box>
                <Box
                  sx={{
                    wordBreak: 'break-word',
                    maxHeight: 120,
                    overflow: 'auto',
                  }}
                >
                  {v}
                </Box>
              </Box>
            ))}
          </Box>
        </Section>
      </Stack>
    </Box>
  );
};

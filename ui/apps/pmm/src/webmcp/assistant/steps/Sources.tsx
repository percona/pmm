import Psychology from '@mui/icons-material/PsychologyOutlined';
import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useMessageContentTabIndex } from '@mui/x-chat/headless';
import { CodeBlock } from '@percona/peak-ui';
import { useTimezone } from 'hooks/utils/useTimezone';
import type { FC, PropsWithChildren, ReactNode } from 'react';
import { formatPeriod, formatTime } from '../blocks/blocks.utils';
import { Messages as BlockMessages } from '../blocks/blocks.messages';
import { PathLink } from '../blocks/PathLink';
import { usePmmPagePath } from '../pmmPage';
import { Disclosure } from './Disclosure';
import { StepIcon } from './StepIcon';
import { isToolStep, stepLabel } from './steps';
import { Messages } from './steps.messages';
import type { Step, StepPeriod, ToolStep } from './steps.types';
import { rawText } from './rawText';

const MAX_RAW = 10_000;
const RFC3339_DATE = /^\d{4}-\d{2}-\d{2}T/;

const isTime = (value: string) =>
  RFC3339_DATE.test(value) && !Number.isNaN(Date.parse(value));

const RawText: FC<{ label: string; children: string }> = ({
  label,
  children,
}) => {
  const tabIndex = useMessageContentTabIndex();
  return (
    <Box component="section" aria-label={label}>
      <Typography variant="caption" color="text.secondary" component="p">
        {label}
      </Typography>
      <CodeBlock
        content={children.slice(0, MAX_RAW)}
        wrap
        // It scrolls, so the keyboard has to reach it.
        tabIndex={tabIndex ?? 0}
        sx={{ maxHeight: 240, overflowY: 'auto' }}
      />
      {children.length > MAX_RAW && (
        <Typography variant="caption" color="text.secondary" component="p">
          {Messages.cut(MAX_RAW, children.length)}
        </Typography>
      )}
    </Box>
  );
};

const Period: FC<{ period: StepPeriod }> = ({ period }) => {
  const timezone = useTimezone();
  const { from, to } = period;
  return (
    <Typography
      variant="caption"
      color="text.secondary"
      component="span"
      noWrap
      sx={{ flexShrink: 0 }}
    >
      {isTime(from) && isTime(to)
        ? formatPeriod(period, timezone, new Date())
        : BlockMessages.period(from, to)}
    </Typography>
  );
};

const Row: FC<PropsWithChildren<{ icon: ReactNode }>> = ({
  icon,
  children,
}) => (
  <Stack component="li" direction="row" gap={1}>
    {icon}
    <Box sx={{ flex: 1, minWidth: 0 }}>{children}</Box>
  </Stack>
);

export const ToolRow: FC<{ step: ToolStep }> = ({ step }) => {
  const { state, reason, code, period, at, page, input, output } = step;
  const tabIndex = useMessageContentTabIndex();
  const timezone = useTimezone();
  const path = usePmmPagePath(page);

  return (
    <Row icon={<StepIcon state={state} />}>
      <Typography
        variant="body2"
        component="p"
        sx={{ overflowWrap: 'anywhere' }}
      >
        {stepLabel(step)}
        {at && (
          <Typography
            variant="caption"
            color="text.secondary"
            component="span"
            sx={{ ml: 1 }}
          >
            {formatTime(at, timezone, new Date())}
          </Typography>
        )}
      </Typography>
      {(code || period) && (
        <Stack direction="row" gap={1} alignItems="baseline">
          {code && (
            <Typography
              variant="caption"
              component="span"
              noWrap
              title={code}
              sx={{ minWidth: 0, fontFamily: 'monospace' }}
            >
              {code}
            </Typography>
          )}
          {period && <Period period={period} />}
        </Stack>
      )}
      {state !== 'done' && (
        <Typography
          variant="caption"
          color={state === 'failed' ? 'error' : 'text.secondary'}
          component="p"
          sx={{ overflowWrap: 'anywhere' }}
        >
          {reason
            ? Messages.withReason(Messages.states[state], reason)
            : Messages.states[state]}
        </Typography>
      )}
      {page && path && (
        <PathLink path={path} tabIndex={tabIndex} variant="caption">
          {page.label}
        </PathLink>
      )}
      <Disclosure label={Messages.raw}>
        <Stack gap={1}>
          <RawText label={Messages.input}>{rawText(input)}</RawText>
          {output !== undefined && (
            <RawText label={Messages.output}>{rawText(output)}</RawText>
          )}
        </Stack>
      </Disclosure>
    </Row>
  );
};

// How a finished answer was made: every tool call in order, with a link to the same data in PMM.
export const Sources: FC<{ steps: Step[] }> = ({ steps }) => {
  const count = steps.filter(isToolStep).length;

  return (
    <Disclosure
      label={
        count > 0
          ? `${Messages.title} · ${Messages.steps(count)}`
          : Messages.title
      }
    >
      <Stack component="ol" gap={1.5} data-testid="assistant-sources">
        {steps.map((step, i) =>
          step.type === 'tool' ? (
            <ToolRow key={step.id} step={step} />
          ) : (
            <Row
              key={i}
              icon={
                <Psychology
                  aria-hidden
                  color="action"
                  sx={{ flexShrink: 0, fontSize: 20 }}
                />
              }
            >
              <Disclosure label={Messages.reasoning}>
                <Typography
                  variant="body2"
                  color="text.secondary"
                  component="p"
                  sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}
                >
                  {step.text}
                </Typography>
              </Disclosure>
            </Row>
          )
        )}
      </Stack>
    </Disclosure>
  );
};

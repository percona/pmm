import AutoAwesome from '@mui/icons-material/AutoAwesome';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip } from '@percona/peak-ui';
import { useTimezone } from 'hooks/utils/useTimezone';
import type { FC } from 'react';
import { useAssistant } from 'webmcp/assistant/assistantContext';
import { formatTime } from 'webmcp/assistant/blocks/blocks.utils';
import {
  alertPrompt,
  isActive,
  statusOf,
  type AlertSubject,
} from 'webmcp/assistant/problems/alerts.utils';
import { Messages as ProblemMessages } from 'webmcp/assistant/problems/problems.messages';
import { Section } from 'webmcp/assistant/Section';
import { useAssistantAvailable } from 'webmcp/assistant/useAssistantAvailable';
import { AlertSeverity } from '../status/alert-severity';
import {
  STATUS_COLOR_MAP,
  STATUS_LABEL_MAP,
} from '../status/AlertsPage.constants';
import { Messages } from './InvestigateAlertPage.messages';

const useTimes = ({ state, since, until }: AlertSubject) => {
  const timezone = useTimezone();
  const now = new Date();
  const from = since && formatTime(since, timezone, now);
  const to = until && formatTime(until, timezone, now);

  if (isActive(state)) {
    return from && Messages.since(from);
  }
  if (!to) {
    return Messages.endedUnknown;
  }
  return from ? Messages.ended(from, to) : Messages.endedAt(to);
};

// One alert, with the button that asks the assistant about it.
export const AlertCard: FC<{ alert: AlertSubject }> = ({ alert }) => {
  const { askInNewChat } = useAssistant();
  const available = useAssistantAvailable();
  const times = useTimes(alert);
  const { name, state, severity, summary, description } = alert;
  const status = statusOf(state);
  const title = summary ?? name;

  return (
    <Paper variant="outlined" sx={{ p: 2, overflowWrap: 'anywhere' }}>
      <Section title={title}>
        <Stack gap={2} alignItems="flex-start">
          <Stack
            direction="row"
            flexWrap="wrap"
            alignItems="center"
            columnGap={2}
            rowGap={1}
          >
            {severity && <AlertSeverity severity={severity} />}
            <Chip
              size="small"
              // With the reason, such as "Firing (NoData)".
              label={STATUS_LABEL_MAP[status] + state.slice(status.length)}
              color={STATUS_COLOR_MAP[status]}
            />
            <Typography variant="body2" color="text.secondary">
              {times}
            </Typography>
          </Stack>
          <Box component="dl" sx={{ m: 0, display: 'flex', gap: 3 }}>
            {[
              [Messages.service, alert.serviceName],
              [Messages.node, alert.nodeName],
            ].map(
              ([label, value]) =>
                value && (
                  <div key={label}>
                    <Typography
                      component="dt"
                      variant="caption"
                      color="text.secondary"
                    >
                      {label}
                    </Typography>
                    <Typography component="dd" variant="body2" sx={{ m: 0 }}>
                      {value}
                    </Typography>
                  </div>
                )
            )}
          </Box>
          {description && (
            <Typography variant="body2" sx={{ whiteSpace: 'pre-line' }}>
              {description}
            </Typography>
          )}
          {available !== false && (
            <Button
              variant="contained"
              startIcon={<AutoAwesome />}
              aria-label={ProblemMessages.investigateAlert(title)}
              disabled={!available}
              onClick={() => askInNewChat(alertPrompt(alert))}
            >
              {ProblemMessages.investigate}
            </Button>
          )}
        </Stack>
      </Section>
    </Paper>
  );
};

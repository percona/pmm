import Box from '@mui/material/Box';
import Checkbox from '@mui/material/Checkbox';
import FormControlLabel from '@mui/material/FormControlLabel';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTimezone } from 'hooks/utils/useTimezone';
import { INVESTIGATIONS_PATH } from 'lib/constants';
import { AlertSeverity } from 'pages/alerting/status/alert-severity';
import { createAlertRuleViewUrl } from 'pages/alerting/status/table/AlertStatusTable.utils';
import type { FC } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import { formatTime } from 'webmcp/assistant/blocks/blocks.utils';
import { PathButton } from 'webmcp/assistant/blocks/PathLink';
import type { AlertSubject } from 'webmcp/assistant/problems/alerts.utils';
import { Messages as ProblemMessages } from 'webmcp/assistant/problems/problems.messages';
import { Messages } from './FiringAlerts.messages';
import type { Sighting } from './FiringAlerts.utils';

interface FiringAlertItemProps {
  alert: AlertSubject;
  sighting?: Sighting;
  checked: boolean;
  disabled: boolean;
  onToggle: () => void;
}

export const FiringAlertItem: FC<FiringAlertItemProps> = ({
  alert,
  sighting,
  checked,
  disabled,
  onToggle,
}) => {
  const timezone = useTimezone();
  const { ruleUid, name, summary, severity, since } = alert;
  const details = [
    // Tells alerts with the same summary apart.
    summary && summary !== name && name,
    alert.serviceName ?? alert.nodeName,
    since && ProblemMessages.since(formatTime(since, timezone, new Date())),
  ]
    .filter(Boolean)
    .join(' · ');

  return (
    <Stack
      component="li"
      direction="row"
      alignItems="center"
      gap={0.5}
      sx={{ py: 1, '& + &': { borderTop: 1, borderColor: 'divider' } }}
    >
      <Box sx={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
        <FormControlLabel
          control={
            <Checkbox
              size="small"
              checked={checked}
              disabled={disabled}
              onChange={onToggle}
            />
          }
          label={
            <>
              {severity && <AlertSeverity severity={severity} />}
              <Typography variant="body2">{summary ?? name}</Typography>
              <Typography variant="caption" color="text.secondary">
                {details}
              </Typography>
            </>
          }
          sx={{ mr: 0 }}
          slotProps={{ typography: { component: 'div', minWidth: 0 } }}
        />
        {sighting && (
          // As far from the edge as the text next to the checkbox.
          <Typography variant="caption" component="p" sx={{ pl: 2.875 }}>
            {sighting.isElsewhere
              ? Messages.seenElsewhere
              : Messages.seenBefore}{' '}
            <Link
              component={RouterLink}
              to={`${INVESTIGATIONS_PATH}/${sighting.investigation.investigationId}`}
            >
              {sighting.investigation.title}
            </Link>
          </Typography>
        )}
      </Box>
      {ruleUid && (
        <PathButton
          label={Messages.openRule(name)}
          path={createAlertRuleViewUrl(ruleUid)}
        />
      )}
    </Stack>
  );
};

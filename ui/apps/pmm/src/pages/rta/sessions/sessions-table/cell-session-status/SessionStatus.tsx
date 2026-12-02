import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import { useTheme } from '@mui/material/styles';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { getStyles } from 'components/ha-icon/HighAvailabilityIcon.styles';
import { Icon } from 'components/icon';
import { FC, ReactNode } from 'react';
import { RealtimeSessionStatus } from 'types/rta.types';
import { diffFromNow, formatDuration } from 'utils/datetime.utils';
import { Messages } from './SessionStatus.messages';
import { getSessionStatusText } from 'utils/status.utils';
import { SessionRow } from '../SessionsTable.types';
import { useLiveTimestamp } from 'hooks/useLiveTimestamp';

interface Props {
  session: SessionRow;
}

// Only a failed session raises the alert icon; Unspecified is not an error on its own.
const isAlertStatus = (status: RealtimeSessionStatus) =>
  status === RealtimeSessionStatus.error ||
  status === RealtimeSessionStatus.down;

const toLines = (message?: string) =>
  (message ?? '').split('\n').filter((line) => line.trim() !== '');

const LIST_SX = { m: 0, pl: 2, '& > li + li': { mt: 1 } };

// Capped under half the viewport so it fits on the side the popper flips to; the 64px cover
// the anchor's row, the tooltip's padding and its arrow.
const TooltipContent: FC<{ intro?: string; children: ReactNode }> = ({
  intro,
  children,
}) => (
  <Box
    data-testid="session-status-message-tooltip"
    sx={{ maxHeight: 'calc(50vh - 64px)', overflowY: 'auto', pr: 0.5 }}
  >
    {intro && (
      <Typography variant="inherit" component="p" sx={{ mb: 1 }}>
        {intro}
      </Typography>
    )}
    {children}
  </Box>
);

// One finding per line.
const StatusMessageTitle: FC<{ intro?: string; message: string }> = ({
  intro,
  message,
}) => {
  const findings = toLines(message);

  return (
    <TooltipContent intro={intro}>
      {findings.length === 1 && !intro ? (
        findings[0]
      ) : (
        <Box component="ul" sx={LIST_SX}>
          {findings.map((finding, index) => (
            <li key={index}>{finding}</li>
          ))}
        </Box>
      )}
    </TooltipContent>
  );
};

// Every service of the cluster with its status, followed by what its agent reported.
const ClusterStatusTitle: FC<{ services: SessionRow[] }> = ({ services }) => (
  <TooltipContent intro={Messages.clusterServiceStatuses}>
    <Box component="ul" sx={LIST_SX}>
      {services.map((service) => {
        const findings = toLines(service.statusMessage);

        return (
          <li key={service.sessionId}>
            {Messages.serviceStatus(
              service.sessionName,
              getSessionStatusText(service.status)
            )}
            {findings.length > 0 && (
              <Box component="ul" sx={{ m: 0, pl: 2 }}>
                {findings.map((finding, index) => (
                  <li key={index}>{finding}</li>
                ))}
              </Box>
            )}
          </li>
        );
      })}
    </Box>
  </TooltipContent>
);

const StatusTooltip: FC<{ title: ReactNode; children: ReactNode }> = ({
  title,
  children,
}) => (
  <Tooltip title={title} slotProps={{ tooltip: { sx: { maxWidth: 480 } } }}>
    <Stack
      direction="row"
      alignItems="center"
      gap={0.5}
      data-testid="session-status-message"
    >
      {children}
    </Stack>
  </Tooltip>
);

const AlertIcon: FC = () => {
  const theme = useTheme();
  const styles = getStyles(theme);

  return (
    <Box
      component="span"
      data-testid="session-status-alert-icon"
      sx={{ display: 'inline-flex' }}
    >
      <Icon name="status-at-risk" sx={styles.icon} />
    </Box>
  );
};

const SessionStatus: FC<Props> = ({ session }) => {
  useLiveTimestamp(30_000);

  if (session.status === RealtimeSessionStatus.running) {
    const runningFor = Messages.runningFor(
      formatDuration(diffFromNow(session.startTime))
    );

    if (!session.statusMessage) {
      return runningFor;
    }

    return (
      <StatusTooltip
        title={
          <StatusMessageTitle
            intro={
              session.type === 'cluster'
                ? Messages.clusterRunningWithWarnings
                : Messages.runningWithWarnings
            }
            message={session.statusMessage}
          />
        }
      >
        {runningFor}
        <AlertIcon />
      </StatusTooltip>
    );
  }

  // A cluster that is not fully running counts its running services instead of hiding the
  // others behind a single status.
  if (session.type === 'cluster') {
    const services = session.serviceSessions;
    const runningCount = services.filter(
      (service) => service.status === RealtimeSessionStatus.running
    ).length;

    return (
      <StatusTooltip title={<ClusterStatusTitle services={services} />}>
        {services.some((service) => isAlertStatus(service.status)) && (
          <AlertIcon />
        )}
        <Typography variant="body2" color="text.secondary">
          {Messages.partiallyRunning(runningCount, services.length)}
        </Typography>
      </StatusTooltip>
    );
  }

  const status = (
    <>
      {isAlertStatus(session.status) && <AlertIcon />}
      <Typography variant="body2" color="text.secondary">
        {getSessionStatusText(session.status)}
      </Typography>
    </>
  );

  if (session.statusMessage) {
    return (
      <StatusTooltip
        title={<StatusMessageTitle message={session.statusMessage} />}
      >
        {status}
      </StatusTooltip>
    );
  }

  return (
    <Stack direction="row" alignItems="center" gap={0.5}>
      {status}
    </Stack>
  );
};

export default SessionStatus;

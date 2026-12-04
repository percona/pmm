import { RealtimeSession, RealtimeSessionStatus } from 'types/rta.types';
import { ServiceType } from 'types/services.types';
import { Messages } from './RealtimeOverview.messages';

interface Selection {
  serviceIds: string[];
  serviceType?: ServiceType;
}

// A URL can name services of both technologies; the first one with a running
// session decides which technology the view shows.
export const resolveSelection = (
  serviceIds: string[],
  sessions: RealtimeSession[]
): Selection => {
  if (serviceIds.length === 0 || sessions.length === 0) {
    return { serviceIds };
  }

  const typeByServiceId = new Map(
    sessions.map((session) => [session.serviceId, session.serviceType])
  );
  const serviceType = serviceIds
    .map((serviceId) => typeByServiceId.get(serviceId))
    .find(Boolean);

  if (!serviceType) {
    return { serviceIds };
  }

  return {
    serviceIds: serviceIds.filter(
      // A service with no running session is no evidence of a mixed selection.
      (serviceId) =>
        (typeByServiceId.get(serviceId) ?? serviceType) === serviceType
    ),
    serviceType,
  };
};

const statusMessages = (
  serviceIds: string[],
  sessions: RealtimeSession[],
  status: RealtimeSessionStatus,
  format: (serviceName: string, message: string) => string
): string | undefined => {
  const messages = sessions
    .filter(
      (session) =>
        serviceIds.includes(session.serviceId) &&
        session.status === status &&
        !!session.statusMessage
    )
    .map((session) => format(session.serviceName, session.statusMessage ?? ''));

  return messages.length > 0 ? messages.join('\n') : undefined;
};

// The agent's reasons, so an empty view of failed sessions does not read as an
// idle server.
export const sessionErrorsMessage = (
  serviceIds: string[],
  sessions: RealtimeSession[]
): string | undefined =>
  statusMessages(
    serviceIds,
    sessions,
    RealtimeSessionStatus.error,
    Messages.sessionError
  );

// What running sessions can't collect, such as other users' PostgreSQL sessions,
// so a short list does not read as all that runs.
export const sessionWarningsMessage = (
  serviceIds: string[],
  sessions: RealtimeSession[]
): string | undefined =>
  statusMessages(
    serviceIds,
    sessions,
    RealtimeSessionStatus.running,
    Messages.sessionWarning
  );

// An unreadable lock source needs a configuration change, an unattributed row only a refresh;
// the tooltip must not send the reader to fix a configuration that is fine.
export const blockedOnlyTooltip = (
  sourcesMissing: boolean,
  unattributedCount: number
): string => {
  if (sourcesMissing && unattributedCount > 0) {
    return `${Messages.blockedPartialTooltip} ${Messages.blockedUnattributedNote(unattributedCount)}`;
  }

  if (sourcesMissing) {
    return Messages.blockedPartialTooltip;
  }

  if (unattributedCount > 0) {
    return Messages.blockedUnattributedTooltip(unattributedCount);
  }

  return Messages.blockedOnlyTooltip;
};

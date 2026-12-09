import { RealtimeSession, RealtimeSessionStatus } from 'types/rta.types';
import { SessionRow } from './SessionsTable.types';
import { sharedTechnology } from 'pages/rta/components/technology';

export const getSessionRows = (sessions: RealtimeSession[]): SessionRow[] => {
  const clusters = getClusters(sessions);
  const rows: SessionRow[] = [];

  for (const cluster of Object.keys(clusters)) {
    // non clustered services
    if (cluster === '') {
      for (const session of clusters[cluster]) {
        rows.push(serviceToSessionRow(session));
      }
    } else {
      const services = clusters[cluster].map(serviceToSessionRow);
      const areAllRunning = services.every(
        (service) => service.status === RealtimeSessionStatus.running
      );
      const earliestStartedAt = services.reduce((acc, service) => {
        return acc < service.startTime ? acc : service.startTime;
      }, services[0].startTime);

      rows.push({
        sessionId: cluster,
        type: 'cluster',
        sessionName: cluster,
        serviceType: sharedTechnology(
          services.map((service) => service.serviceType)
        ),
        status: areAllRunning
          ? RealtimeSessionStatus.running
          : getWorstStatus(services),
        statusMessage: areAllRunning ? getClusterWarnings(services) : undefined,
        startTime: earliestStartedAt,
        serviceSessions: services,
      });
    }
  }

  return rows;
};

// A cluster that is not fully running takes its most severe service status, so an Error or
// Down service is not hidden behind the others; the cell lists every service's status.
const getWorstStatus = (services: SessionRow[]): RealtimeSessionStatus => {
  const statuses = new Set(services.map((service) => service.status));

  if (statuses.has(RealtimeSessionStatus.error)) {
    return RealtimeSessionStatus.error;
  }

  if (statuses.has(RealtimeSessionStatus.down)) {
    return RealtimeSessionStatus.down;
  }

  return RealtimeSessionStatus.unspecified;
};

// Each finding of the cluster's services on its own line, prefixed with the service name
const getClusterWarnings = (services: SessionRow[]): string | undefined => {
  const findings = services.flatMap((service) =>
    (service.statusMessage ?? '')
      .split('\n')
      .filter((line) => line.trim() !== '')
      .map((line) => `${service.sessionName}: ${line}`)
  );

  return findings.length > 0 ? findings.join('\n') : undefined;
};

const getClusters = (
  sessions: RealtimeSession[]
): Record<string, RealtimeSession[]> =>
  sessions.reduce<Record<string, RealtimeSession[]>>((acc, session) => {
    const key = session.clusterName || '';

    if (!acc[key]) {
      acc[key] = [];
    }

    acc[key].push(session);

    return acc;
  }, {});

const serviceToSessionRow = (serviceSession: RealtimeSession): SessionRow => ({
  sessionId: serviceSession.serviceId,
  type: 'service',
  sessionName: serviceSession.serviceName,
  serviceType: serviceSession.serviceType,
  status: serviceSession.status,
  statusMessage: serviceSession.statusMessage,
  startTime: serviceSession.startTime,
  serviceSessions: [],
});

export const getServiceIds = (session: SessionRow | SessionRow[]): string[] => {
  if (Array.isArray(session)) {
    return session.flatMap((session) => getServiceIds(session));
  }

  return session.type === 'service'
    ? [session.sessionId]
    : session.serviceSessions.map((session) => session.sessionId);
};

export const getAllSessions = (rows: SessionRow[]): SessionRow[] =>
  rows.flatMap((session) =>
    session.type === 'service' ? [session] : session.serviceSessions
  );

import { RealtimeSessionStatus } from 'types/rta.types';
import { ServiceType } from 'types/services.types';

export interface SessionRow {
  // serviceId or clusterName
  sessionId: string;
  // serviceName or clusterName
  sessionName: string;
  type: 'service' | 'cluster';
  // For a cluster row this is the technology shared by its services.
  serviceType?: ServiceType;
  startTime: string;
  // A cluster row is running only when all its services are; otherwise it takes the most
  // severe service status (Error, then Down, then Unspecified).
  status: RealtimeSessionStatus;
  // See RealtimeSession.statusMessage; a running cluster row gathers its services' warnings.
  statusMessage?: string;
  serviceSessions: SessionRow[];
}

export type ModalType =
  | 'stop'
  | 'stop-all'
  | 'stop-selected'
  | 'new-session'
  | null;

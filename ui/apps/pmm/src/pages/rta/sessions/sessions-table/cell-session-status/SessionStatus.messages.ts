export const Messages = {
  runningFor: (duration: string) => `Running for ${duration}`,
  runningWithWarnings:
    'The session is running, but some details cannot be collected from this instance:',
  clusterRunningWithWarnings:
    'The sessions are running, but some details cannot be collected from these services:',
  partiallyRunning: (running: number, total: number) =>
    `${running} of ${total} running`,
  clusterServiceStatuses: 'Session status of each service in this cluster:',
  serviceStatus: (serviceName: string, status: string) =>
    `${serviceName}: ${status}`,
  agentUnreachable:
    "PMM can't reach this service's agent, so the session status is unknown.",
};

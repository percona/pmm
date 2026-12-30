import type { GuideTopic } from './guides';

const CHECKS: Record<GuideTopic, string> = {
  slow_query: 'Check for slow queries',
  replication_lag: 'Check replication lag',
  connections: 'Check connections',
  locks: 'Check for lock waits and deadlocks',
  memory: 'Check memory use',
  disk: 'Check disk space and speed',
};

export const Messages = {
  title: 'Guided checks',
  topics: {
    slow_query: 'Slow queries',
    replication_lag: 'Replication lag',
    connections: 'Connections',
    locks: 'Locks',
    memory: 'Memory',
    disk: 'Disk',
  } satisfies Record<GuideTopic, string>,
  ask: (topic: GuideTopic, service?: string) =>
    `${CHECKS[topic]}${service ? ` on ${service}` : ''}.`,
};

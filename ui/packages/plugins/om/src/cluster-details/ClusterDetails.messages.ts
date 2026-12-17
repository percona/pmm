/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import { PROCESS_ROLE_LABEL } from '../constants';
import { pluralize } from '../format';

export const Messages = {
  load: {
    error: 'Could not load the cluster',
  },
  notFound: {
    title: 'Cluster not found',
    body: 'No monitored MongoDB cluster has this id. It may have been removed, or its services relabelled so it is now part of another cluster.',
    back: 'Back to Fleet',
  },
  fleet: 'Fleet',
  switcher: {
    open: 'Switch cluster',
    search: 'Find a cluster',
    empty: 'No clusters match',
  },
  header: {
    fcv: (version: string) => `FCV ${version}`,
    region: 'Region',
    members: (count: number) => `${count} ${pluralize(count, 'member')}`,
    shards: (count: number) => `${count} ${pluralize(count, 'shard')}`,
    replicaSet: 'Replica set name',
    environment: 'Environment',
    dashboard: 'Monitoring dashboard',
  },
  connectionString: {
    label: 'Connection string',
    copy: 'Copy',
  },
  members: {
    title: 'Members',
    reachable: (up: number, total: number) => `${up} / ${total} reachable`,
    allHealthy: 'all healthy',
    down: (count: number) => `${count} down`,
    empty: 'This cluster has no services in the current snapshot.',
    columns: {
      hostname: 'Hostname',
      role: 'Role',
      health: 'Health',
      oplogWindow: 'Oplog window',
      replicationLag: 'Repl. lag',
      priority: 'Priority',
      votes: 'Votes',
      ops: 'Ops/s',
      errors: 'Errors',
      connections: 'Connections',
      cpu: 'CPU',
      memory: 'Memory',
      diskUsed: 'Disk used',
      diskFree: 'Disk free',
      network: 'Network',
    },
    columnTooltips: {
      errors:
        'Regular and user assertions, as a share of all operations including commands, over the last 5 minutes',
      diskUsed: 'The filesystem holding the data directory',
      network: 'Received and sent, all interfaces but loopback',
    },
    views: {
      label: 'Readings to show',
      database: 'Database metrics',
      infrastructure: 'Infrastructure metrics',
    },
    groups: {
      routers: 'Routers',
      configServers: 'Config servers',
      ungrouped: 'Other members',
    },
    groupCount: (count: number) => `${count} ${pluralize(count, 'member')}`,
    actions: (host: string) => `Actions for ${host}`,
    openDashboards: 'Open in PMM dashboards',
  },
  glance: {
    title: (type: string) => `${type} at a glance`,
    illustration: 'Cluster members',
    minOplog: 'Min oplog window',
    oplogTarget: (target: string) => `target ≥ ${target}`,
    backup: 'Last successful backup',
    noBackup: 'No PBM backup found',
    pitrOn: 'PITR continuous',
    pitrOff: 'PITR off',
    freeDisk: 'Lowest free disk',
    daysLeft: (days: number) =>
      `~${days} ${pluralize(days, 'day')} at current growth`,
    writeLatency: 'Write latency (avg)',
    lastMinutes: 'last 5 min',
    noWrites: 'No writes',
    baseline: (latency: string) => `7-day average ${latency}`,
    failover: 'Failover candidate',
    noFailover: 'No healthy secondary',
    lag: (lag: string) => `lag ${lag}`,
    next: (host: string, lag: string) => `next: ${host} (lag ${lag})`,
    priorityUnknown: 'Lowest lag; member priorities are not collected',
    membersUp: 'Members up',
    majority: (count: number) => `majority needs ${count}`,
    tolerates: (count: number) =>
      `tolerates ${count} ${pluralize(count, 'failure')}`,
  },
  attention: {
    title: 'Needs attention',
    alerts: 'Firing alerts',
    allAlerts: 'All alerts',
    allEvents: 'All events',
    noAlerts: 'No alerts firing for this cluster.',
    firingSince: 'started',
    events: 'Important events',
    noEvents: 'Nothing happened in the last 7 days.',
    recommendations: 'Recommendations',
    noRecommendations: 'Every advisor check passes.',
    allRecommendations: 'All advisors',
    readMore: 'Read more',
    findings: 'Host findings',
    restartPending: 'Restart pending after upgrade',
    restartPendingDetail: (host: string, installed: string, running: string) =>
      `${host} · ${installed} installed, ${running} running`,
    alertsError: 'Could not read firing alerts',
    recommendationsError: 'Could not read advisor results',
  },
  events: {
    title: 'Events',
    summary: (count: number) =>
      `${count} ${pluralize(count, 'event')} in the last 7 days`,
    empty: 'Nothing happened to this cluster in the last 7 days.',
    columns: {
      time: 'Time',
      category: 'Category',
      entity: 'Entity',
      event: 'Event',
      source: 'Source',
    },
    categories: {
      alert: 'Alert',
      operation: 'Operation',
      stateChange: 'State change',
      backup: 'Backup',
    },
  },
  history: {
    title: 'Oplog window vs replication lag',
    period: 'last 7 days',
    step: 'every 15 minutes',
    oplogWindow: 'Oplog window (min across members)',
    oplogSeries: 'Oplog window',
    target: (target: string) => `${target} target`,
    replicationLag: 'Replication lag (max)',
    lagSeries: 'Replication lag',
    empty: 'No readings in the last 7 days',
    error: 'Could not read the oplog window and lag history',
  },
  workload: {
    title: 'Workload and read routing',
    scope: 'all members',
    routing: 'Read routing: where reads go',
    routingLabel: 'Reads by member',
    noReadsInPeriod: 'No reads in the last hour.',
    workload: 'Workload',
    period: 'last 1 h',
    operations: 'Operations/s',
    reads: (rate: string) => `${rate} reads`,
    writes: (rate: string) => `${rate} writes`,
    docs: 'Docs examined / returned',
    examined: (rate: string) => `${rate} examined per s`,
    returned: (rate: string) => `${rate} returned per s`,
    transactions: 'Transactions/s',
    aborted: (share: string) => `${share} aborted`,
    readLatency: 'Read latency (avg)',
    noReads: 'No reads',
    slowOps: 'Slow ops > 100 ms',
    writeConflicts: 'Write conflicts',
    perSecond: (rate: string) => `${rate} /s`,
    qan: 'Analyze slow queries in QAN',
    error: 'Could not read the workload',
  },
  metricsError: 'Could not read the cluster’s metrics',
  metricsErrorDetail:
    'Readings from VictoriaMetrics are missing below. The cluster and its members come from the Fleet snapshot and are unaffected.',
  roles: {
    primary: 'Primary',
    secondary: 'Secondary',
    arbiter: PROCESS_ROLE_LABEL.PROCESS_ROLE_ARBITER,
    router: PROCESS_ROLE_LABEL.PROCESS_ROLE_MONGOS,
  },
};

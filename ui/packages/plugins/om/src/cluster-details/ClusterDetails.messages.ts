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
    shardTitle: 'Replica set not found',
    shardBody:
      'This sharded cluster has no shard or config server replica set by this name. It may have been removed or renamed.',
    backTo: (name: string) => `Back to ${name}`,
  },
  fleet: 'Fleet',
  switcher: {
    open: 'Switch cluster',
    search: 'Find a cluster',
    empty: 'No clusters match',
  },
  replicaSetSwitcher: {
    open: 'Switch replica set',
    search: 'Find a replica set',
    empty: 'No replica sets match',
    kind: (config: boolean) => (config ? 'Config servers' : 'Shard'),
  },
  header: {
    fcv: (version: string) => `FCV ${version}`,
    fcvTitle: 'Feature compatibility version (FCV)',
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
    routerCount: (count: number) => `${count} ${pluralize(count, 'router')}`,
    groupsPerPage: 'Groups per page',
    critical: (count: number) => `${count} down`,
    openReplicaSet: (name: string) => `Open the ${name} replica set`,
    actions: (host: string) => `Actions for ${host}`,
    openDashboards: 'Open in PMM dashboards',
  },
  glance: {
    title: (type: string) => `${type} at a glance`,
    illustration: 'Cluster members',
    minOplog: 'Min oplog window',
    oplogTarget: (target: string) => `target ≥ ${target}`,
    backup: 'Last successful backup',
    noBackup: 'No Percona Backup for MongoDB (PBM) backup found',
    pitrOn: 'Point-in-time recovery (PITR) on',
    pitrOff: 'Point-in-time recovery (PITR) off',
    freeDisk: 'Lowest free disk',
    daysLeft: (days: number) =>
      days < 1
        ? 'full within a day, based on disk use in the last 6 hours'
        : `full in about ${days} ${pluralize(days, 'day')}, based on disk use in the last 6 hours`,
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
    lowestOplog: 'Min oplog window',
    latency: 'Highest latency (avg)',
    read: 'Read',
    write: 'Write',
    noLatency: 'No reads or writes',
    majorityLag: 'Majority commit lag',
    othersBelow: (lag: string) => `other shards up to ${lag}`,
    flowControlOn: 'flow control is slowing writes',
    flowControlOff: "flow control isn't slowing writes",
    connectionPool: 'Router connections',
    peak: (count: string, when: string) => `24 h peak ${count}, ${when}`,
    now: 'now',
    backupType: (type: string) => `${type} backup`,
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
    checksNotRun: (count: number) =>
      `No check failed, but ${count} ${pluralize(count, 'check')} could not run.`,
    recommendationsForbidden:
      'To see advisor results, ask a PMM admin to change your role to Editor.',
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
    qan: 'Analyze slow queries in Query Analytics (QAN)',
    error: "Couldn't load the workload",
  },
  shardBalance: {
    title: 'Shard balance',
    caption: 'data vs workload',
    period: 'last 1 h',
    columns: {
      shard: 'Shard',
      size: 'Data size',
      writes: 'Writes',
      reads: 'Reads',
    },
    tooltips: {
      size: 'Data and indexes on the primary, system databases excluded',
      writes:
        'Insert, update and delete commands per second. One command can change many documents.',
      reads: 'Find, aggregate, count and distinct commands per second',
    },
    hot: (load: string) =>
      `Takes the most ${load}, far more than its share of the data`,
    insight: (
      shard: string,
      loadShare: string,
      load: string,
      dataShare: string
    ) =>
      `${shard} serves ${loadShare} of ${load} with only ${dataShare} of the data. Check its shard key for values that get most of the traffic.`,
    loads: { writes: 'writes', reads: 'reads' },
    share: (value: string, share: string) => `${value} (${share})`,
    migrations: 'Chunk migrations in 24 hours',
    noMigrations: 'None',
    noMigrationsDetail: 'No chunks moved between shards',
    migrationsDetail: (ok: number, failed: number) =>
      `${ok} completed · ${failed} failed`,
    balancer: 'Balancer',
    enabled: 'Enabled',
    disabled: 'Disabled',
    empty: 'This cluster has no shards in the current snapshot.',
  },
  shardedWorkload: {
    title: 'Workload',
    caption: 'all shards',
    range: 'Period',
    ranges: {
      '1h': 'Last hour',
      '6h': 'Last 6 hours',
      '24h': 'Last 24 hours',
    },
    operations: 'Operations/s',
    reads: 'Reads',
    writes: 'Writes',
    writeLatency: 'Write latency (avg, slowest member)',
    writeLatencySeries: 'Write latency',
    threshold: (latency: string) => `threshold ${latency}`,
    empty: 'No readings in this period',
    topQuery: 'Top query by load:',
    loadShare: (share: string) => `${share} of cluster load`,
    noQueries: 'No queries in the last hour',
    qan: 'Analyze in Query Analytics (QAN)',
    error: "Couldn't load the workload",
    topQueryError: "Couldn't load the top query",
  },
  shardedMetricsError: "Couldn't load the shards' metrics",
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

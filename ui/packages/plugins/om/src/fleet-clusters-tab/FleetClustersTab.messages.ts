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

import { pluralize } from '../format';

export const Messages = {
  unnamedEnvironment: 'Unassigned environment',
  unnamedCluster: 'Unnamed cluster',
  groupBy: {
    health: 'Health status',
    env_name: 'Environment',
    type: 'Type',
    versions: 'Version',
    none: 'None',
  },
  groupBar: {
    groups: (count: number) => `${count} ${pluralize(count, 'group')}`,
    clusters: (shown: number, total: number) =>
      shown === total
        ? `${total} ${pluralize(total, 'cluster')}`
        : `${shown} of ${total} ${pluralize(total, 'cluster')}`,
    refreshed: (age: string) => `Refreshed ${age}`,
  },
  summary: {
    clusters: (count: number) => `${count} ${pluralize(count, 'cluster')}`,
    health: (count: number, label: string) => `${count} ${label.toLowerCase()}`,
    members: (count: number) => `${count} ${pluralize(count, 'member')}`,
  },
  healthCard: {
    title: 'Fleet health',
    healthy: (total: number) => `${pluralize(total, 'cluster')} healthy`,
    showUnhealthy: 'Show unhealthy clusters',
  },
  alertsCard: {
    title: 'Alerts',
    firing: (count: number) => `firing ${pluralize(count, 'alert')}`,
    onClusters: (count: number) => `on ${count} ${pluralize(count, 'cluster')}`,
    rulesWatching: (rules: number, clusters: number) =>
      `${rules} MongoDB ${pluralize(rules, 'rule')} watching ${clusters} ${pluralize(clusters, 'cluster')}`,
    fromTemplates: (count: number) => `${count} from Percona templates`,
    custom: (count: number) => `${count} custom`,
    lastHour: (count: number) => `+${count} in the last hour`,
    severities: {
      critical: (count: number) => `${count} critical`,
      warning: (count: number) => `${count} warning`,
      info: (count: number) => `${count} info`,
    },
    noRules: 'No alerts set up for these clusters',
    noRulesDetail:
      "Turn on alerts from PMM's MongoDB templates to catch problems such as a member going down, replication falling behind or the oplog window running short.",
    unavailable: "Couldn't load alerts. PMM tries again every 30 seconds.",
    reviewAlerts: 'Review alerts',
    openRules: 'Open alert rules',
    createRules: 'Create rules from templates',
  },
  eventsCard: {
    title: 'Events',
    events: (events: number, clusters: number) =>
      events > 0
        ? `${pluralize(events, 'event')} on ${clusters} ${pluralize(clusters, 'cluster')} · 7 days`
        : 'events · 7 days',
    categories: {
      operation: (count: number) => `${count} ${pluralize(count, 'operation')}`,
      stateChange: (count: number) =>
        `${count} ${pluralize(count, 'state change')}`,
    },
    failingMembers: (count: number) =>
      `${count} ${pluralize(count, 'member')} failing scans now`,
    pendingRestart: (count: number) =>
      `${count} ${pluralize(count, 'member')} waiting for a restart`,
    latest: (cluster: string, text: string, age: string) =>
      `Latest: ${cluster} · ${text} · ${age}`,
    latestCluster: (cluster: string, environment?: string | null) =>
      environment ? `${cluster} in ${environment}` : cluster,
    scansCutShort: (scans: number, age: string) =>
      `PMM checks only the latest ${scans} scans, so failed scans older than ${age} aren't counted.`,
    installsCutShort: (runs: number, age: string) =>
      `PMM loads only the latest ${runs} installs, so installs older than ${age} aren't counted.`,
    installsUnavailable:
      "Couldn't load install history, so installs aren't counted. PMM tries again every minute.",
    needsExtensions: 'Set up PMM Extensions to see scan history.',
    unavailable: "Couldn't load scan history. PMM tries again every minute.",
    openScanHistory: 'Open scan history',
  },
  columns: {
    environment: 'Environment',
    cluster: 'Cluster name',
    type: 'Type',
    health: 'Health',
    members: 'Members',
    services: 'Services',
    process: 'Process',
    versions: 'Version',
    maxReplicationLag: 'Max repl. lag',
    minOplogWindow: 'Oplog window',
    lastSeen: 'Last seen',
    maxCpu: 'Max CPU',
    minConnectionsFree: 'Min conn. free',
  },
  columnTooltips: {
    members: 'Members up, out of all the members in the cluster',
    lastSeen: 'When the least recently observed member was last observed',
    maxReplicationLag: 'The largest replication lag among the members',
    minOplogWindow: 'The smallest oplog window among the members',
    minConnectionsFree:
      'The lowest percentage of free connections among the members',
  },
  versions: {
    mixed: 'Mixed',
    mixedGroup: 'Mixed versions',
    unknownGroup: 'Unknown version',
    count: (count: number) => `${count} versions`,
  },
  unknownType: 'Unknown type',
  healthReason: {
    allDown: (total: number) =>
      total === 1
        ? 'The only member in this cluster is down'
        : `All ${total} members down`,
    oneDown: (member: string) => `${member} down`,
    someDown: (down: number, total: number) =>
      `${down} of ${total} members down`,
    noMembers: 'No members found',
    notReporting: (count: number, total: number) =>
      count === total
        ? 'Health unknown'
        : `No status from ${count} of ${total}`,
    notReportingTooltip:
      "Couldn't get this cluster's member status, so its health is unknown. Click Refresh to check again.",
  },
  membersUnreported: '?',
  membersUnreportedTooltip:
    "Couldn't get this cluster's member status, so its health is unknown. Click Refresh to check again.",
  lastSeenStale: (limit: string) => `Not observed for over ${limit}`,
  thresholds: {
    lagAbove: (limit: string) => `Lag of ${limit} or more`,
    oplogBelow: (limit: string) =>
      `Below ${limit}: a secondary down longer than this needs a full resync`,
  },
  updateAvailable: 'Update available',
  search: 'Filter clusters by name',
  clearSearch: 'Clear search',
  noMatch: 'No cluster matches the search and filters.',
  filters: {
    health: 'Health',
    type: 'Type',
    environment: 'Environment',
    version: 'Version',
    clear: 'Clear all',
  },
  groupToggle: (expanded: boolean, label: string) =>
    `${expanded ? 'Collapse' : 'Expand'} ${label}`,
  load: {
    error: 'Could not load the fleet',
    scanError: 'Could not read scan results',
    scanErrorDetail:
      "Until Operations can read them again, the Services tab shows no scan status, or the status from its last successful read. The clusters and their health come from PMM's own data and are unaffected.",
  },
  empty: {
    title: 'No MongoDB clusters yet',
    intro:
      "This page shows every MongoDB cluster PMM monitors, and the health of each one's members.",
    noServices:
      'It is empty because PMM has no MongoDB services registered yet - add one, and it appears here on the next refresh.',
    docLink: 'Read about Operations for MongoDB',
  },
};

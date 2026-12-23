import { GrafanaPanel } from '@interfaces/grafanaPanel';
import DashboardInterface from '@interfaces/dashboard';

export default class MongodbBackupDetails implements DashboardInterface {
  url = 'graph/d/mongodb-backup-details/mongodb-backup-details';
  failingAgents = {
    columns: [
      'Status',
      'Host',
      'Replica set',
      'Cluster',
      'Environment',
      'Failing for',
      'PMM service',
      'PMM node',
    ],
    emptyText: 'No failing backup agents',
    filterableColumns: ['Cluster', 'Environment'],
    panelName: 'Failing Backup Agents',
    tooltipTerms: ['FAIL', 'DOWN', 'Failing for', 'PMM service'],
  };
  metrics: GrafanaPanel[] = [
    { name: 'Backup Configured', type: 'stat' },
    { name: 'PITR Status', type: 'stat' },
    { name: 'Backup Agents', type: 'stat' },
    { name: 'Last Successful Backup', type: 'stat' },
    { name: 'Backup Agent Summary', type: 'pie' },
    { name: 'Backup Agent Status', type: 'polyStat' },
    { name: 'Backup agent status over time', type: 'stateTime' },
    { name: 'Failing Backup Agents', type: 'table' },
    { name: 'Backup history', type: 'table' },
    { name: 'Backup Sizes', type: 'unknown' },
    { name: 'Backup Duration', type: 'unknown' },
  ];
  noDataMetrics = ['Failing Backup Agents'];
  pbmAgentVersions = {
    agentsPanel: 'PBM agents',
    byVersionPanel: 'PBM agents by version',
    columns: [
      'Version',
      'Status',
      'Environment',
      'Cluster',
      'Replica set',
      'Host',
      'PMM service',
      'PMM node',
    ],
    emptyPanels: { 'Not the newest': '0', 'PBM agents': 'No PBM agents', 'PBM agents by version': 'No data' },
    notNewestColor: 'rgb(255, 152, 48)',
    notNewestPanel: 'Not the newest',
    rowName: 'PBM agent versions',
    rowTitles: ['Overview', 'Status', 'Details', 'PBM agent versions'],
    status: { newest: 'Newest', notNewest: 'Not the newest', unknown: 'Unknown' },
    unknownBackground: /rgba\(128, 128, 128, 0\.25\)/,
    versions: { current: '2.9.1', newer: '2.10.0', older: '2.8.0' },
  };
}

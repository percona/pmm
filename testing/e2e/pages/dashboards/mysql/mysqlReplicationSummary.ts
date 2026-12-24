import { GrafanaPanel } from '@interfaces/grafanaPanel';
import DashboardInterface from '@interfaces/dashboard';

export default class MysqlReplicationSummary implements DashboardInterface {
  url = 'graph/d/mysql-replicaset-summary/mysql-replication-summary';
  noDataMetrics: string[] = [
    'Replication error no',
    'Binlog data written hourly',
    'Binlogs created hourly',
    'Relay log written hourly',
  ];
  sourceNoDataMetrics: string[] = [
    ...this.noDataMetrics,
    'IO thread running',
    'SQL thread running',
    'Replication delay',
    'MySQL replication lag',
    'Relay log space',
    'Replication channels',
    'Replication lag by channel',
    'Relay log space by channel',
    'Applier lag by channel',
  ];

  metrics = (serviceName: string): GrafanaPanel[] => [
    { name: 'Node', type: 'stat' },
    { name: 'IO thread running', type: 'stat' },
    { name: 'SQL thread running', type: 'stat' },
    { name: 'Replication error no', type: 'unknown' },
    { name: 'Read only', type: 'stat' },
    { name: 'Replication delay', type: 'stat' },
    { name: 'MySQL replication lag', type: 'timeSeries' },
    { name: 'Binlogs size', type: 'stat' },
    { name: 'Binlog data written hourly', type: 'unknown' },
    { name: 'Binlogs count', type: 'stat' },
    { name: 'Binlogs created hourly', type: 'unknown' },
    { name: 'Relay log space', type: 'stat' },
    { name: 'Relay log written hourly', type: 'unknown' },
    { name: 'Replication channels', type: 'table' },
    { name: 'Replication lag by channel', type: 'timeSeries' },
    { name: 'Replication threads by channel', type: 'singleStateTime' },
    { name: 'Relay log space by channel', type: 'timeSeries' },
    { name: 'Applier lag by channel', type: 'timeSeries' },
    { name: 'MySQL summary', type: 'table' },
    { name: `MySQL connections - ${serviceName}`, type: 'timeSeries' },
    { name: `MySQL client thread activity - ${serviceName}`, type: 'timeSeries' },
    { name: `MySQL handlers - ${serviceName}`, type: 'timeSeries' },
    { name: `Top command counters - ${serviceName}`, type: 'timeSeries' },
    { name: `Process states - ${serviceName}`, type: 'timeSeries' },
    { name: `MySQL network traffic  - ${serviceName}`, type: 'timeSeries' },
    { name: 'System uptime', type: 'stat' },
    { name: 'Load average', type: 'stat' },
    { name: 'RAM', type: 'stat' },
    { name: 'Memory available', type: 'stat' },
    { name: 'Virtual memory', type: 'stat' },
    { name: 'Disk space', type: 'stat' },
    { name: 'Min space available', type: 'stat' },
    { name: 'Node', type: 'text' },
    { name: `CPU usage - ${serviceName}`, type: 'timeSeries' },
    { name: `CPU saturation and max core usage - ${serviceName}`, type: 'timeSeries' },
    { name: `Disk I/O and swap activity -  - ${serviceName}`, type: 'timeSeries' },
    { name: `Network traffic -  - ${serviceName}`, type: 'timeSeries' },
  ];

  metricsWithData = (serviceName: string, noDataMetrics = this.noDataMetrics) =>
    this.metrics(serviceName).filter((metric) => !noDataMetrics.includes(metric.name));
}

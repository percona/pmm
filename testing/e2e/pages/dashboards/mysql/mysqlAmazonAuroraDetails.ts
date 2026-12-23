import { GrafanaPanel } from '@interfaces/grafanaPanel';
import DashboardInterface from '@interfaces/dashboard';

export default class MysqlAmazonAuroraDetails implements DashboardInterface {
  url = 'graph/d/mysql-amazonaurora/mysql-amazon-aurora-details';
  metrics: GrafanaPanel[] = [
    { name: 'Amazon Aurora Transaction Commits', type: 'timeSeries' },
    { name: 'Amazon Aurora Load', type: 'timeSeries' },
    { name: 'Aurora Memory Used', type: 'timeSeries' },
    { name: 'Amazon Aurora Statement Latency', type: 'timeSeries' },
    { name: 'Amazon Aurora Special Command Counters', type: 'timeSeries' },
    { name: 'Amazon Aurora Problems', type: 'timeSeries' },
  ];
  noDataMetrics: string[] = [];
}

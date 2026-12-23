import { GrafanaPanel } from '@interfaces/grafanaPanel';
import DashboardInterface from '@interfaces/dashboard';

export default class MysqlQueryResponseTimeDetails implements DashboardInterface {
  url = 'graph/d/mysql-queryresponsetime/mysql-query-response-time-details';
  metrics: GrafanaPanel[] = [
    { name: 'Average Query Response Time', type: 'timeSeries' },
    { name: 'Query Response Time Distribution', type: 'timeSeries' },
    { name: 'Read Query Response Time Distribution', type: 'timeSeries' },
    { name: 'Write Query Response Time Distribution', type: 'timeSeries' },
  ];
  noDataMetrics: string[] = [];
  title = 'MySQL Query Response Time Details';
}

import { GrafanaPanel } from '@interfaces/grafanaPanel';
import DashboardInterface from '@interfaces/dashboard';

export default class MysqlTableDetails implements DashboardInterface {
  url = 'graph/d/mysql-table/mysql-table-details';
  metrics: GrafanaPanel[] = [
    { name: 'Largest Tables by Row Count', type: 'table' },
    { name: 'Largest Tables by Size', type: 'table' },
    { name: 'Top Tables by Rows Read', type: 'timeSeries' },
    { name: 'Top Tables by Rows Changed', type: 'timeSeries' },
    { name: 'Top Tables by Auto Increment Usage', type: 'table' },
  ];
  noDataMetrics: string[] = [];
  title = 'MySQL Table Details';
}

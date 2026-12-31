import { GrafanaPanel } from '@interfaces/grafanaPanel';
import DashboardInterface from '@interfaces/dashboard';

export default class MysqlMyisamAriaDetails implements DashboardInterface {
  url = 'graph/d/mysql-myisamaria/mysql-myisam-aria-details';
  metrics: GrafanaPanel[] = [
    { name: 'MyISAM Indexes', type: 'timeSeries' },
    { name: 'MyISAM Key Buffer Performance', type: 'timeSeries' },
    { name: 'MyISAM Key Cache', type: 'timeSeries' },
    { name: 'Aria Pagecache Reads/Writes', type: 'timeSeries' },
    { name: 'Aria Storage Engine', type: 'text' },
    { name: 'Aria Transaction Log Syncs', type: 'timeSeries' },
    { name: 'Aria Pagecache Blocks', type: 'timeSeries' },
  ];
  // Aria is MariaDB's engine, so Percona Server reports none of it.
  noDataMetrics: string[] = [
    'Aria Pagecache Reads/Writes',
    'Aria Transaction Log Syncs',
    'Aria Pagecache Blocks',
  ];
  title = 'MySQL MyISAM/Aria Details';
}

import { GrafanaPanel } from '@interfaces/grafanaPanel';
import DashboardInterface from '@interfaces/dashboard';

export default class MysqlInnodbDetails implements DashboardInterface {
  url = 'graph/d/mysql-innodb/mysql-innodb-details';
  metrics: GrafanaPanel[] = [
    { name: 'Buffer Pool Size', type: 'stat' },
    { name: 'Buffer Pool Size of Total RAM', type: 'stat' },
    { name: 'Total Redo Log Space', type: 'stat' },
    { name: 'Max Log Space Used', type: 'stat' },
    { name: 'Max Transaction History Length', type: 'stat' },
    { name: 'Data Bandwidth', type: 'stat' },
    { name: 'Fsync Rate', type: 'stat' },
    { name: 'Row Lock Blocking', type: 'stat' },
    { name: 'Total Log Space', type: 'stat' },
    { name: 'Log Buffer Size', type: 'stat' },
    { name: 'At Transaction Commit', type: 'stat' },
    { name: 'Flush Transaction Log Every', type: 'stat' },
    { name: 'InnoDB Write Ahead Block Size', type: 'stat' },
    { name: 'Log Write Amplification', type: 'stat' },
    { name: 'Log Fsync Rate', type: 'stat' },
    { name: 'Redo Generated per Trx', type: 'stat' },
    { name: 'InnoDB Logging Performance', type: 'timeSeries' },
    { name: 'InnoDB Log File Usage Hourly', type: 'timeSeries' },
    { name: 'InnoDB Log Buffer Usage', type: 'timeSeries' },
    { name: 'Log Writes Details', type: 'timeSeries' },
    { name: 'InnoDB Log File Flush Latency', type: 'timeSeries' },
    { name: 'Log Padding Written', type: 'timeSeries' },
    { name: 'InnoDB Log File Size', type: 'stat' },
    { name: 'InnoDB Log Files', type: 'stat' },
    { name: 'Log Bandwidth', type: 'stat' },
    { name: 'Redo Generation Rate', type: 'stat' },
    { name: 'InnoDB Group Commit Batch Size', type: 'timeSeries' },
  ];
  noDataMetrics: string[] = ['Log Writes Details', 'Log Padding Written'];
  title = 'MySQL InnoDB Details';
}

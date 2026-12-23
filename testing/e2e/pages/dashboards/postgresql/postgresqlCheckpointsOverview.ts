import { GrafanaPanel } from '@interfaces/grafanaPanel';
import DashboardInterface from '@interfaces/dashboard';

export default class PostgresqlCheckpointsOverview implements DashboardInterface {
  url = 'graph/d/postgresql-checkpoints-overview/postgresql-checkpoints-buffers-and-wal-usage';
  metrics: GrafanaPanel[] = [
    { name: 'Checkpoint Timeout', type: 'stat' },
    { name: 'Checkpoint Completion Target', type: 'stat' },
    { name: 'Checkpoint Flush After', type: 'stat' },
    { name: 'Log Checkpoints', type: 'stat' },
    { name: 'Log Checkpoint Warning', type: 'stat' },
    { name: 'fsync', type: 'stat' },
    { name: 'Min WAL Size', type: 'stat' },
    { name: 'Max WAL Size', type: 'stat' },
    { name: 'WAL Buffers', type: 'stat' },
    { name: 'WAL Keep Size', type: 'stat' },
    { name: 'Full Page Writes', type: 'stat' },
    { name: 'Disk I/O and Swap Activity', type: 'timeSeries' },
    { name: 'CPU Usage', type: 'timeSeries' },
    { name: 'Checkpoints', type: 'timeSeries' },
    { name: 'Background Writer Sync and Write Times', type: 'timeSeries' },
    { name: 'WAL Writes', type: 'timeSeries' },
    { name: 'WAL Writes Per Checkpoint Timeout', type: 'timeSeries' },
    { name: 'Shared Buffers', type: 'stat' },
    { name: 'BgWriter LRU Max Pages', type: 'stat' },
    { name: 'BgWriter Delay', type: 'stat' },
    { name: 'BgWriter Flush After', type: 'stat' },
    { name: 'BgWriter LRU Multiplier', type: 'stat' },
    { name: 'BgWriter Stats Reset', type: 'stat' },
    { name: 'Buffers Read', type: 'timeSeries' },
    { name: 'Buffers Written', type: 'timeSeries' },
    { name: 'Fsync Backend Calls', type: 'timeSeries' },
    { name: 'Background Writer Stops due to LRU max Reached', type: 'timeSeries' },
  ];
  noDataMetrics: string[] = ['WAL Writes'];
  title = 'PostgreSQL Checkpoints, Buffers and WAL Usage';
}

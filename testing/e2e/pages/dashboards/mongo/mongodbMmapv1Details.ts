import { GrafanaPanel } from '@interfaces/grafanaPanel';
import DashboardInterface from '@interfaces/dashboard';

export default class MongodbMmapv1Details implements DashboardInterface {
  url = 'graph/d/mongodb-mmapv1/mongodb-mmapv1-details';
  metrics: GrafanaPanel[] = [
    { name: 'MMAPv1 Lock Wait Ratio', type: 'stat' },
    { name: 'MMAPv1 Write Lock Time', type: 'stat' },
    { name: 'Memory Cached', type: 'stat' },
    { name: 'Memory Available', type: 'stat' },
    { name: 'Document Activity', type: 'timeSeries' },
    { name: 'MMAPv1 Lock Ratios', type: 'timeSeries' },
    { name: 'MMAPv1 Lock Wait Time', type: 'timeSeries' },
    { name: 'MMAPv1 Page Faults', type: 'timeSeries' },
    { name: 'MMAPv1 Journal Write Activity', type: 'timeSeries' },
    { name: 'MMAPv1 Journal Commit Activity', type: 'timeSeries' },
    { name: 'MMAPv1 Background Flushing Time', type: 'timeSeries' },
    { name: 'Queued Operations', type: 'timeSeries' },
    { name: 'Client Operations', type: 'timeSeries' },
    { name: 'Scanned and Moved Objects', type: 'timeSeries' },
    { name: 'MMAPv1 Memory Usage', type: 'timeSeries' },
    { name: 'MMAPv1 Memory Dirty Pages', type: 'timeSeries' },
  ];
  // MongoDB dropped the MMAPv1 engine, so no service reports to these panels.
  noDataMetrics: string[] = [
    'MMAPv1 Lock Wait Ratio',
    'MMAPv1 Write Lock Time',
    'Memory Cached',
    'Memory Available',
    'Document Activity',
    'MMAPv1 Lock Ratios',
    'MMAPv1 Lock Wait Time',
    'MMAPv1 Page Faults',
    'MMAPv1 Journal Write Activity',
    'MMAPv1 Journal Commit Activity',
    'MMAPv1 Background Flushing Time',
    'Queued Operations',
    'Client Operations',
    'Scanned and Moved Objects',
    'MMAPv1 Memory Usage',
    'MMAPv1 Memory Dirty Pages',
  ];
  title = 'MongoDB MMAPv1 Details';
}

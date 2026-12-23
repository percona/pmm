import DashboardInterface from '@interfaces/dashboard';
import { GrafanaPanel } from '@interfaces/grafanaPanel';

export default class DiskDetailsDashboard implements DashboardInterface {
  url = 'graph/d/node-disk/disk-details';
  acceptableNoDataCount = 3;
  metrics: GrafanaPanel[] = [
    { name: 'Mountpoint Usage', type: 'unknown' },
    { name: 'Disk Latency', type: 'unknown' },
    { name: 'Disk Operations', type: 'unknown' },
    { name: 'Disk Bandwidth', type: 'unknown' },
    { name: 'Disk Load', type: 'unknown' },
    { name: 'Disk IO Utilization', type: 'unknown' },
    { name: 'Avg Disks Operations Merge Ratio', type: 'unknown' },
    { name: 'Disk IO Size', type: 'unknown' },
  ];
  multiDisk = {
    ioSize: { name: 'Disk IO Size', read: 'Read size', write: 'Write size' },
    latency: { name: 'Disk Latency', read: 'Read', write: 'Write' },
    mergeRatio: { name: 'Avg Disks Operations Merge Ratio', read: 'Read Ratio', write: 'Write Ratio' },
    operations: { name: 'Disk Operations', read: 'Read', write: 'Write' },
    queueDepth: (device: string) => ({
      name: `${device} - Average Queue Depth`,
      series: `Operations: ${device}`,
    }),
    queueDepthValue: /^\d+(\.\d+)?$/,
    utilization: { name: 'Disk IO Utilization', series: 'Util' },
  };
  name = 'Disk Details';
  noDataMetrics: string[] = [];
}

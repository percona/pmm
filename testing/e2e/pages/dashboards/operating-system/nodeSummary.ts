import DashboardInterface from '@interfaces/dashboard';
import { GrafanaPanel } from '@interfaces/grafanaPanel';
import { GetService } from '@interfaces/inventory';

export default class NodeSummaryDashboard implements DashboardInterface {
  url = 'graph/d/node-instance-summary/node-summary';
  diskIo = {
    latency: { name: 'Disk IO Latency', read: 'Read Latency', write: 'Write Latency' },
    load: { name: 'Disk IO Load', read: 'Read Load', total: 'Total', write: 'Write Load' },
  };
  diskOperations = { panelName: 'Disk Operations', read: 'Read', write: 'Write' };
  diskPanels = ['Disk Operations', 'Disk IO Latency', 'Disk IO Utilization', 'Disk IO Load'];
  diskSpace = 'Disk Space';
  diskUtilization = 'Disk IO Utilization';
  // node_filefd_maximum from a kernel without a file limit is 2^63-1.
  fileDescriptors = {
    allocated: 'Allocated',
    limit: 'Limit',
    limitValue: '2.00 Mil',
    noLimit: '9223372036854775807',
    panelName: 'Global File Descriptors Usage',
    setLimit: '2000000',
  };
  metrics: GrafanaPanel[] = [
    { name: 'System Uptime', type: 'stat' },
    { name: 'Virtual CPUs', type: 'stat' },
    { name: 'Load Average', type: 'stat' },
    { name: 'Disk Space', type: 'stat' },
    { name: 'Min Space Available', type: 'stat' },
    { name: 'Time before run out of space', type: 'stat' },
    { name: 'RAM', type: 'stat' },
    { name: 'Memory Available', type: 'stat' },
    { name: 'Virtual Memory', type: 'stat' },
    { name: 'System Summary', type: 'summary' },
    { name: 'Service Types', type: 'table' },
    { name: 'Services', type: 'table' },
    { name: 'CPU Usage', type: 'timeSeries' },
    { name: 'CPU Saturation and Max Core Usage', type: 'timeSeries' },
    { name: 'Interrupts and Context Switches', type: 'timeSeries' },
    { name: 'Processes', type: 'timeSeries' },
    { name: 'Memory Utilization', type: 'timeSeries' },
    { name: 'Virtual Memory Utilization', type: 'timeSeries' },
    { name: 'Swap Space', type: 'timeSeries' },
    { name: 'Swap Activity', type: 'timeSeries' },
    { name: 'I/O Activity', type: 'timeSeries' },
    { name: 'Disk Operations', type: 'timeSeries' },
    { name: 'Global File Descriptors Usage', type: 'timeSeries' },
    { name: 'Disk IO Latency', type: 'timeSeries' },
    { name: 'Disk IO Utilization', type: 'timeSeries' },
    { name: 'Disk IO Load', type: 'timeSeries' },
    { name: 'Network Traffic', type: 'timeSeries' },
    { name: 'Network Utilization Hourly', type: 'timeSeries' },
    { name: 'Local Network Errors', type: 'timeSeries' },
    { name: 'TCP Retransmission', type: 'timeSeries' },
  ];
  noDataMetrics: string[] = ['Network Utilization Hourly'];
  metricsWithData = this.metrics.filter((metric) => !this.noDataMetrics.includes(metric.name));
  services = {
    columns: ['Service', 'Type', 'Status'],
    down: 'DOWN',
    panelName: 'Services',
    statusColors: { DOWN: 'rgb(242, 73, 92)', UP: 'rgb(115, 191, 105)' } as Record<string, string>,
    up: 'UP',
  };
  serviceTypes = {
    names: { mongodb: 'MongoDB', mysql: 'MySQL', proxysql: 'ProxySQL', valkey: 'Valkey' } as Record<
      string,
      string
    >,
    panelName: 'Service Types',
  };
  systemSummaryReport = {
    heading: '# Percona Toolkit System Summary Report',
    hostname: (nodeName: string) => new RegExp(`Hostname \\| ${nodeName}\\b`),
    replicaRefusal: (pmmAgentId: string, replica: string, leader: string) =>
      `pmm-agent with ID ${pmmAgentId} is connected to PMM Server replica ${replica}, not to ${leader}; ` +
      'in HA mode, a PMM Server replica can reach only the pmm-agents connected to it',
  };

  expectedServiceRows = (services: GetService[], nodeId: string, status: string) =>
    services
      .filter(({ node_id }) => node_id === nodeId)
      .map(({ service_name, service_type }) => ({
        Service: service_name,
        Status: status,
        Type: this.serviceTypes.names[service_type],
      }))
      .sort((a, b) => a.Service.localeCompare(b.Service));

  expectedServiceTypeRows = (services: GetService[], nodeId: string) => {
    const amounts = new Map<string, number>();

    for (const { Type } of this.expectedServiceRows(services, nodeId, '')) {
      amounts.set(Type, (amounts.get(Type) ?? 0) + 1);
    }

    return [...amounts]
      .map(([Type, amount]) => ({ Amount: String(amount), Type }))
      .sort((a, b) => a.Type.localeCompare(b.Type));
  };

  systemSummaryHostname = (hostname: string) =>
    new RegExp(`^\\s*Hostname \\| ${hostname.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`, 'm');
}

export const Messages = {
  title: 'Node capacity',
  intro:
    'Every node of every Kubernetes cluster, placed by its CPU and memory use and sized by its running pods. Click a cluster to hide or show it, and a node to open its dashboard.',
  failingOnly: 'Failing pods only',
  loading: 'Loading nodes',
  fetchError: 'Unable to load the nodes.',
  empty: 'No Kubernetes node reports CPU and memory yet.',
  noMatch:
    'No node matches: show more clusters, or turn off Failing pods only.',
  cpu: 'CPU used',
  memory: 'Memory used',
  hotZone: 'Both above 80%',
  summary: (shown: number, hot: number, failing: number, diskFull: number) =>
    `${shown} ${shown === 1 ? 'node' : 'nodes'} shown: ${hot} above 80% CPU and memory, ${failing} with failing pods, ${diskFull} with a root disk above 85%.`,
  legendFailing: 'Red outline: failing pods',
  legendDisk: 'Dashed ring: root disk above 85%',
  legendSize: 'Size: running pods',
};

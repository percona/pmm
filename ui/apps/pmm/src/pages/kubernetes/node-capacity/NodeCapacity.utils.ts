import type { NodeCapacity } from 'api/kubernetes';
import { PMM_NEW_NAV_GRAFANA_PATH } from 'lib/constants';

export const HOT = 0.8;
export const DISK_FULL = 0.85;
const MIN_RADIUS = 5;
const MAX_RADIUS = 18;

export const clustersOf = (nodes: NodeCapacity[]): string[] =>
  [...new Set(nodes.map((n) => n.cluster))].sort();

// Scaled to the largest node of the whole fleet, so filtering never resizes a dot.
export const pointRadius = (pods: number, maxPods: number): number =>
  maxPods > 0
    ? MIN_RADIUS + (MAX_RADIUS - MIN_RADIUS) * Math.sqrt(pods / maxPods)
    : MIN_RADIUS;

export const visibleNodes = (
  nodes: NodeCapacity[],
  hidden: Set<string>,
  failingOnly: boolean
): NodeCapacity[] =>
  nodes.filter(
    (n) => !hidden.has(n.cluster) && (!failingOnly || n.failingPods > 0)
  );

export const summarize = (nodes: NodeCapacity[]) => ({
  shown: nodes.length,
  hot: nodes.filter((n) => n.cpu > HOT && n.memory > HOT).length,
  failing: nodes.filter((n) => n.failingPods > 0).length,
  diskFull: nodes.filter((n) => n.disk > DISK_FULL).length,
});

export const nodeDashboardUrl = (n: NodeCapacity): string =>
  `${PMM_NEW_NAV_GRAFANA_PATH}/d/k8s-node/kubernetes-node?var-k8s_cluster=${encodeURIComponent(n.cluster)}&var-node=${encodeURIComponent(n.node)}`;

export const percent = (v: number): string =>
  Number.isFinite(v) ? `${Math.round(v * 100)}%` : '–';

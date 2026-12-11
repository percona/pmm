import type { NodeCapacity } from 'api/kubernetes';
import {
  clustersOf,
  nodeDashboardUrl,
  percent,
  pointRadius,
  summarize,
  visibleNodes,
} from './NodeCapacity.utils';

const node = (over: Partial<NodeCapacity>): NodeCapacity => ({
  cluster: 'a',
  node: 'n1',
  cpu: 0.1,
  memory: 0.1,
  disk: 0.1,
  pods: 10,
  failingPods: 0,
  ...over,
});

describe('NodeCapacity utils', () => {
  it('lists each cluster once, sorted', () => {
    expect(
      clustersOf([
        node({ cluster: 'b' }),
        node({ cluster: 'a' }),
        node({ cluster: 'b' }),
      ])
    ).toEqual(['a', 'b']);
  });

  it('sizes dots against the largest node, from 5 to 18', () => {
    expect(pointRadius(0, 40)).toBe(5);
    expect(pointRadius(40, 40)).toBe(18);
    expect(pointRadius(10, 40)).toBe(11.5);
    expect(pointRadius(3, 0)).toBe(5);
  });

  it('hides clusters and, when asked, nodes without failing pods', () => {
    const nodes = [
      node({ cluster: 'a', node: 'n1', failingPods: 2 }),
      node({ cluster: 'a', node: 'n2' }),
      node({ cluster: 'b', node: 'n3', failingPods: 1 }),
    ];

    expect(
      visibleNodes(nodes, new Set(['b']), false).map((n) => n.node)
    ).toEqual(['n1', 'n2']);
    expect(visibleNodes(nodes, new Set(), true).map((n) => n.node)).toEqual([
      'n1',
      'n3',
    ]);
  });

  it('counts hot, failing and full-disk nodes', () => {
    expect(
      summarize([
        node({ cpu: 0.9, memory: 0.85 }),
        node({ cpu: 0.9, memory: 0.5, failingPods: 3 }),
        node({ disk: 0.9 }),
      ])
    ).toEqual({ shown: 3, hot: 1, failing: 1, diskFull: 1 });
  });

  it('links a node to its Grafana dashboard', () => {
    expect(nodeDashboardUrl(node({ cluster: 'prod eu', node: 'n/1' }))).toBe(
      '/graph/d/k8s-node/kubernetes-node?var-k8s_cluster=prod%20eu&var-node=n%2F1'
    );
  });

  it('formats fractions as whole percents', () => {
    expect(percent(0.456)).toBe('46%');
    expect(percent(NaN)).toBe('–');
  });
});

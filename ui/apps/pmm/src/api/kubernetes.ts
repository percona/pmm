import { grafanaApi } from './api';

// PMM's provisioned "Metrics" datasource; the same uid on every PMM.
const METRICS_DATASOURCE_UID = 'PA58DA793C7250F1B';
const QUERY_URL = `/datasources/proxy/uid/${METRICS_DATASOURCE_UID}/api/v1/query`;
// Only labelled clusters count: the Kubernetes dashboards ignore series without k8s_cluster_id.
const PRESENCE_QUERY = 'group(kube_node_info{k8s_cluster_id!=""})';

interface InstantSample {
  metric: Record<string, string>;
  value: [number, string];
}

interface InstantQueryResponse {
  data: { result: InstantSample[] };
}

export interface NodeCapacity {
  cluster: string;
  node: string;
  cpu: number;
  memory: number;
  disk: number;
  pods: number;
  failingPods: number;
}

type NodeCapacityMetric = Exclude<keyof NodeCapacity, 'cluster' | 'node'>;

// node-exporter reports an instance address; kube_node_info maps it to the node name.
const onNode = (expr: string) =>
  String.raw`max by (k8s_cluster_id, node) (label_replace(${expr}, "internal_ip", "$1", "instance", "(.+):\\d+") * on (k8s_cluster_id, internal_ip) group_left (node) max by (k8s_cluster_id, internal_ip, node) (kube_node_info{k8s_cluster_id!=""}))`;

export const NODE_CAPACITY_QUERIES: Record<NodeCapacityMetric, string> = {
  cpu: onNode(
    '1 - avg by (k8s_cluster_id, instance) (rate(node_cpu_seconds_total{k8s_cluster_id!="",mode="idle"}[2m]))'
  ),
  memory: onNode(
    '1 - node_memory_MemAvailable_bytes{k8s_cluster_id!=""} / node_memory_MemTotal_bytes{k8s_cluster_id!=""}'
  ),
  disk: onNode(
    '1 - node_filesystem_avail_bytes{k8s_cluster_id!="",mountpoint=~"/|/sysroot"} / node_filesystem_size_bytes{k8s_cluster_id!="",mountpoint=~"/|/sysroot"}'
  ),
  pods: 'count by (k8s_cluster_id, node) (max by (k8s_cluster_id, node, namespace, pod) (kube_pod_info{k8s_cluster_id!=""}) * on (k8s_cluster_id, namespace, pod) group_left () max by (k8s_cluster_id, namespace, pod) (kube_pod_status_phase{k8s_cluster_id!="",phase="Running"} == 1))',
  failingPods:
    'count by (k8s_cluster_id, node) ((max by (k8s_cluster_id, namespace, pod) (kube_pod_status_ready{k8s_cluster_id!="",condition="false"} == 1) unless on (k8s_cluster_id, namespace, pod) (kube_pod_status_phase{k8s_cluster_id!="",phase="Succeeded"} == 1)) * on (k8s_cluster_id, namespace, pod) group_left (node) max by (k8s_cluster_id, namespace, pod, node) (kube_pod_info{k8s_cluster_id!="",node!=""}))',
};

const query = async (expr: string): Promise<InstantSample[]> => {
  const res = await grafanaApi.get<InstantQueryResponse>(QUERY_URL, {
    params: { query: expr },
  });
  return res.data.data.result;
};

// Errors propagate, so a failed poll keeps the last answer instead of hiding the menu.
export const hasKubernetesData = async (): Promise<boolean> =>
  (await query(PRESENCE_QUERY)).length > 0;

// A node needs both CPU and memory to be placed; counts it lacks are zero.
export const joinNodeCapacity = (
  results: Record<NodeCapacityMetric, InstantSample[]>
): NodeCapacity[] => {
  const rows = new Map<string, NodeCapacity>();
  (Object.keys(results) as NodeCapacityMetric[]).forEach((key) => {
    results[key].forEach(({ metric, value }) => {
      const { k8s_cluster_id: cluster, node } = metric;
      if (!cluster || !node) {
        return;
      }
      const id = `${cluster}\u0000${node}`;
      const row = rows.get(id) ?? {
        cluster,
        node,
        cpu: NaN,
        memory: NaN,
        disk: NaN,
        pods: 0,
        failingPods: 0,
      };
      row[key] = Number(value[1]);
      rows.set(id, row);
    });
  });
  return [...rows.values()]
    .filter((r) => Number.isFinite(r.cpu) && Number.isFinite(r.memory))
    .sort(
      (a, b) =>
        a.cluster.localeCompare(b.cluster) || a.node.localeCompare(b.node)
    );
};

export const getNodeCapacity = async (): Promise<NodeCapacity[]> => {
  const keys = Object.keys(NODE_CAPACITY_QUERIES) as NodeCapacityMetric[];
  const values = await Promise.all(
    keys.map((key) => query(NODE_CAPACITY_QUERIES[key]))
  );
  return joinNodeCapacity(
    Object.fromEntries(keys.map((key, i) => [key, values[i]])) as Record<
      NodeCapacityMetric,
      InstantSample[]
    >
  );
};

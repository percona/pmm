export type OperationsMemberRole =
  | 'primary'
  | 'secondary'
  | 'arbiter'
  | 'configsvr'
  | 'mongos'
  | 'standalone'
  | 'startup'
  | 'startup2'
  | 'recovering'
  | 'rollback'
  | 'down'
  | 'unknown';

export interface OperationsNode {
  nodeId: string;
  nodeName: string;
}

export interface OperationsMember extends OperationsNode {
  endpoint: string | null;
  port: number;
  replicaSet: string | null;
  role: OperationsMemberRole;
  serviceId: string;
  serviceName: string;
}

export interface OperationsCluster {
  kind: 'replicaset' | 'sharded' | 'standalone';
  members: OperationsMember[];
  mongodbVersion: string | null;
  name: string;
}

export interface OperationsInstallTarget extends OperationsNode {
  empty: boolean;
  os: string | null;
}

export interface OperationsFaultNode extends OperationsNode {
  fault: string;
  serviceName: string | null;
}

export interface OperationsInstallShape {
  members: number;
  os?: string;
  port: number;
}

export interface OperationsStack {
  clusters: OperationsCluster[];
  faultNodes: OperationsFaultNode[];
  installTargets: OperationsInstallTarget[];
}

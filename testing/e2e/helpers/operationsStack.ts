import { OperationsStack } from '@interfaces/operations';

export const replicaSetMembers = (stack: OperationsStack) =>
  stack.clusters.filter((cluster) => cluster.kind === 'replicaset').flatMap((cluster) => cluster.members);

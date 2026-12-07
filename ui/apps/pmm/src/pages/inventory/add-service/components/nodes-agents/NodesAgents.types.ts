import type { ManagedNode } from 'types/nodes.types';

export interface NodeOption extends Pick<
  ManagedNode,
  'nodeId' | 'nodeName' | 'isPmmServerNode'
> {
  agentIds: string[];
}

export interface NodesAgentsProps {
  // No node is preselected and None can be picked; the caller decides what no node means.
  optional?: boolean;
}

import type { ManagedNode } from 'types/nodes.types';

export interface NodeOption extends Pick<
  ManagedNode,
  'nodeId' | 'nodeName' | 'isPmmServerNode'
> {
  agentIds: string[];
}

export interface NodesAgentsProps {
  // Only a node is picked, none by default, and None can be picked; the caller decides what no node means.
  optional?: boolean;
}

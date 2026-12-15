import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  addAgent,
  adoptIdentity,
  blockAgent,
  decideApproval,
  listApprovals,
  listAuditRows,
  listGovernedAgents,
  getHarnessOptions,
  getIncidents,
  listAgentKeys,
  listAgentMembers,
  removeAgent,
  listIdentities,
  rejectIdentity,
  setAgentBudget,
  setAgentPromptVersion,
  setMemberBlocked,
  unblockAgent,
} from 'api/aiGovernance';
import type {
  ApprovalDecision,
  NewAgent,
  PromptVersion,
} from 'types/aiGovernance.types';

export const AI_GOVERNANCE_REFETCH_INTERVAL = 10_000;

export const AI_GOVERNANCE_KEYS = {
  agents: ['aiGovernance:listAgents'] as const,
  approvals: ['aiGovernance:listApprovals'] as const,
  allAudit: ['aiGovernance:listAudit'] as const,
  audit: (limit: number) => ['aiGovernance:listAudit', { limit }] as const,
  identities: ['aiGovernance:listIdentities'] as const,
  members: (name: string) => ['aiGovernance:listMembers', { name }] as const,
  allKeys: ['aiGovernance:listKeys'] as const,
  keys: (name: string) => ['aiGovernance:listKeys', { name }] as const,
};

export const useGovernedAgents = () =>
  useQuery({
    queryKey: AI_GOVERNANCE_KEYS.agents,
    queryFn: listGovernedAgents,
    refetchInterval: AI_GOVERNANCE_REFETCH_INTERVAL,
  });

export const useApprovals = () =>
  useQuery({
    queryKey: AI_GOVERNANCE_KEYS.approvals,
    queryFn: listApprovals,
    refetchInterval: AI_GOVERNANCE_REFETCH_INTERVAL,
  });

export const useAuditRows = (limit: number) =>
  useQuery({
    queryKey: AI_GOVERNANCE_KEYS.audit(limit),
    queryFn: () => listAuditRows(limit),
    refetchInterval: AI_GOVERNANCE_REFETCH_INTERVAL,
  });

/** The control plane views of the same agents: the inventory and the data actions. */
export const AGENT_VIEW_KEYS = {
  inventory: ['aiControlPlane:inventory'] as const,
  dataActions: ['aiControlPlane:dataActions'] as const,
};

// Every change is audited, and the agent views and key lists show its effect (status, spend, blocks), so they refresh
// with the list it changed.
const useInvalidate = () => {
  const queryClient = useQueryClient();

  return (...keys: (readonly unknown[])[]) =>
    Promise.all(
      [
        ...keys,
        AI_GOVERNANCE_KEYS.allAudit,
        AI_GOVERNANCE_KEYS.allKeys,
        ...Object.values(AGENT_VIEW_KEYS),
      ].map((queryKey) => queryClient.invalidateQueries({ queryKey }))
    );
};

export type AgentAction =
  | { type: 'block'; name: string }
  | { type: 'unblock'; name: string }
  | { type: 'budget'; name: string; maxBudget: number }
  | { type: 'promptVersion'; name: string; promptVersion: PromptVersion };

export const useAgentAction = () => {
  const invalidate = useInvalidate();

  return useMutation({
    mutationKey: ['aiGovernance:updateAgent'],
    mutationFn: (action: AgentAction) => {
      switch (action.type) {
        case 'block':
          return blockAgent(action.name);
        case 'unblock':
          return unblockAgent(action.name);
        case 'budget':
          return setAgentBudget(action.name, action.maxBudget);
        case 'promptVersion':
          return setAgentPromptVersion(action.name, action.promptVersion);
      }
    },
    onSettled: () => invalidate(AI_GOVERNANCE_KEYS.agents),
  });
};

export const useAgentMembers = (name: string) =>
  useQuery({
    queryKey: AI_GOVERNANCE_KEYS.members(name),
    queryFn: () => listAgentMembers(name),
    refetchInterval: AI_GOVERNANCE_REFETCH_INTERVAL,
  });

export const useAgentKeys = (name: string, enabled = true) =>
  useQuery({
    queryKey: AI_GOVERNANCE_KEYS.keys(name),
    queryFn: () => listAgentKeys(name),
    refetchInterval: AI_GOVERNANCE_REFETCH_INTERVAL,
    enabled,
  });

export const useMemberAction = (name: string) => {
  const invalidate = useInvalidate();

  return useMutation({
    mutationKey: ['aiGovernance:memberAction'],
    mutationFn: (vars: { email: string; blocked: boolean }) =>
      setMemberBlocked(name, vars.email, vars.blocked),
    onSettled: () => invalidate(AI_GOVERNANCE_KEYS.members(name)),
  });
};

export const useDecideApproval = () => {
  const invalidate = useInvalidate();

  return useMutation({
    mutationKey: ['aiGovernance:decideApproval'],
    mutationFn: (vars: { id: number; decision: ApprovalDecision }) =>
      decideApproval(vars.id, vars.decision),
    // An agent's pending count changes with its approvals.
    onSettled: () =>
      invalidate(AI_GOVERNANCE_KEYS.approvals, AI_GOVERNANCE_KEYS.agents),
  });
};

// Incident detection reads hours of traces, so it refreshes less often than the tables.
export const useIncidents = (hours: number) =>
  useQuery({
    queryKey: ['aiGovernance:incidents', { hours }],
    queryFn: () => getIncidents(hours),
    refetchInterval: 60_000,
  });

export const useIdentities = () =>
  useQuery({
    queryKey: AI_GOVERNANCE_KEYS.identities,
    queryFn: listIdentities,
    refetchInterval: AI_GOVERNANCE_REFETCH_INTERVAL,
  });

export type IdentityDecision =
  | { type: 'adopt'; id: number; agent: string }
  | { type: 'reject'; id: number };

export const useIdentityDecision = () => {
  const invalidate = useInvalidate();

  return useMutation({
    mutationKey: ['aiGovernance:decideIdentity'],
    mutationFn: (d: IdentityDecision) =>
      d.type === 'adopt' ? adoptIdentity(d.id, d.agent) : rejectIdentity(d.id),
    onSettled: () =>
      invalidate(AI_GOVERNANCE_KEYS.identities, AI_GOVERNANCE_KEYS.agents),
  });
};

export const useHarnessOptions = () =>
  useQuery({
    queryKey: ['aiGovernance:harnesses'],
    queryFn: getHarnessOptions,
    staleTime: Infinity,
  });

export const useAddAgent = () => {
  const invalidate = useInvalidate();

  return useMutation({
    mutationKey: ['aiGovernance:addAgent'],
    mutationFn: (agent: NewAgent) => addAgent(agent),
    onSettled: () =>
      invalidate(AI_GOVERNANCE_KEYS.agents, ['aiGovernance:observed']),
  });
};

export const useRemoveAgent = () => {
  const invalidate = useInvalidate();

  return useMutation({
    mutationKey: ['aiGovernance:removeAgent'],
    mutationFn: (name: string) => removeAgent(name),
    onSettled: () =>
      invalidate(AI_GOVERNANCE_KEYS.agents, ['aiGovernance:observed']),
  });
};

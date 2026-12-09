import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  blockAgent,
  decideApproval,
  getEvalState,
  listApprovals,
  listAuditRows,
  listGovernedAgents,
  getIncidents,
  setAgentBudget,
  setAgentPromptVersion,
  unblockAgent,
} from 'api/aiGovernance';
import type { ApprovalDecision, PromptVersion } from 'types/aiGovernance.types';

export const AI_GOVERNANCE_REFETCH_INTERVAL = 10_000;

export const AI_GOVERNANCE_KEYS = {
  agents: ['aiGovernance:listAgents'] as const,
  approvals: ['aiGovernance:listApprovals'] as const,
  evals: ['aiGovernance:getEvals'] as const,
  allAudit: ['aiGovernance:listAudit'] as const,
  audit: (limit: number) => ['aiGovernance:listAudit', { limit }] as const,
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

export const useEvalState = () =>
  useQuery({
    queryKey: AI_GOVERNANCE_KEYS.evals,
    queryFn: getEvalState,
    refetchInterval: AI_GOVERNANCE_REFETCH_INTERVAL,
  });

export const useAuditRows = (limit: number) =>
  useQuery({
    queryKey: AI_GOVERNANCE_KEYS.audit(limit),
    queryFn: () => listAuditRows(limit),
    refetchInterval: AI_GOVERNANCE_REFETCH_INTERVAL,
  });

// Every change is audited, so the audit log is refreshed with the list it changed.
const useInvalidate = () => {
  const queryClient = useQueryClient();

  return (...keys: (readonly unknown[])[]) =>
    Promise.all(
      [...keys, AI_GOVERNANCE_KEYS.allAudit].map((queryKey) =>
        queryClient.invalidateQueries({ queryKey })
      )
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

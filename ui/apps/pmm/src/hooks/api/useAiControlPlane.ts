import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import {
  ackAlert,
  applyDbRoleFix,
  claimAgent,
  getDbAccess,
  getOverview,
  getSettings,
  getUsage,
  listAlerts,
  listDataActions,
  listDbRoles,
  listInventory,
  setAgentPermissions,
  setDbAccess,
  testExport,
  updateSettings,
} from 'api/aiControlPlane';
import type {
  AgentClaim,
  ControlPlaneSettingsUpdate,
  DbAccessUpdate,
} from 'types/aiControlPlane.types';
import { AI_GOVERNANCE_KEYS } from './useAiGovernance';

const REFRESH = 30_000;

export const CONTROL_PLANE_KEYS = {
  overview: (hours: number) => ['aiControlPlane:overview', { hours }] as const,
  inventory: ['aiControlPlane:inventory'] as const,
  dataActions: ['aiControlPlane:dataActions'] as const,
  dbRoles: ['aiControlPlane:dbRoles'] as const,
  alerts: ['aiControlPlane:alerts'] as const,
  settings: ['aiControlPlane:settings'] as const,
  dbAccess: ['aiControlPlane:dbAccess'] as const,
  usage: (days: number) => ['aiControlPlane:usage', { days }] as const,
};

const useInvalidate = () => {
  const queryClient = useQueryClient();
  return (...keys: (readonly unknown[])[]) =>
    Promise.all(
      [...keys, AI_GOVERNANCE_KEYS.allAudit].map((queryKey) =>
        queryClient.invalidateQueries({ queryKey })
      )
    );
};

export const useOverview = (hours: number) =>
  useQuery({
    queryKey: CONTROL_PLANE_KEYS.overview(hours),
    queryFn: () => getOverview(hours),
    refetchInterval: REFRESH,
    placeholderData: keepPreviousData,
  });

export const useInventory = () =>
  useQuery({
    queryKey: CONTROL_PLANE_KEYS.inventory,
    queryFn: () => listInventory(),
    refetchInterval: REFRESH,
  });

export const useDataActions = (hours: number, agent = '', kind = '') =>
  useQuery({
    queryKey: [...CONTROL_PLANE_KEYS.dataActions, { hours, agent, kind }],
    queryFn: () => listDataActions(hours, agent, kind),
    refetchInterval: REFRESH,
    placeholderData: keepPreviousData,
  });

export const useDbRoles = () =>
  useQuery({
    queryKey: CONTROL_PLANE_KEYS.dbRoles,
    queryFn: listDbRoles,
    refetchInterval: 60_000,
  });

export const useAlerts = (state: 'firing' | 'all') =>
  useQuery({
    queryKey: [...CONTROL_PLANE_KEYS.alerts, { state }],
    queryFn: () => listAlerts(state),
    refetchInterval: REFRESH,
    placeholderData: keepPreviousData,
  });

export const useControlPlaneSettings = () =>
  useQuery({
    queryKey: CONTROL_PLANE_KEYS.settings,
    queryFn: getSettings,
  });

export const useDbAccess = () =>
  useQuery({
    queryKey: CONTROL_PLANE_KEYS.dbAccess,
    queryFn: getDbAccess,
  });

export const useCodingUsage = (days: number) =>
  useQuery({
    queryKey: CONTROL_PLANE_KEYS.usage(days),
    queryFn: () => getUsage(days),
    refetchInterval: 5 * 60_000,
    placeholderData: keepPreviousData,
  });

export const useClaimAgent = () => {
  const invalidate = useInvalidate();
  return useMutation({
    mutationKey: ['aiControlPlane:claim'],
    mutationFn: ({ name, claim }: { name: string; claim: AgentClaim }) =>
      claimAgent(name, claim),
    onSettled: () => invalidate(CONTROL_PLANE_KEYS.inventory),
  });
};

export const useApplyDbRoleFix = () => {
  const invalidate = useInvalidate();
  return useMutation({
    mutationKey: ['aiControlPlane:applyDbRoleFix'],
    mutationFn: ({
      agent,
      statements,
    }: {
      agent: string;
      statements: string[];
    }) => applyDbRoleFix(agent, statements),
    onSettled: () => invalidate(CONTROL_PLANE_KEYS.dbRoles),
  });
};

export const useAckAlert = () => {
  const invalidate = useInvalidate();
  return useMutation({
    mutationKey: ['aiControlPlane:ackAlert'],
    mutationFn: (id: string) => ackAlert(id),
    onSettled: () => invalidate(CONTROL_PLANE_KEYS.alerts),
  });
};

export const useUpdateControlPlaneSettings = () => {
  const queryClient = useQueryClient();
  const invalidate = useInvalidate();
  return useMutation({
    mutationKey: ['aiControlPlane:updateSettings'],
    mutationFn: (update: ControlPlaneSettingsUpdate) => updateSettings(update),
    onSuccess: (settings) =>
      queryClient.setQueryData(CONTROL_PLANE_KEYS.settings, settings),
    onSettled: () =>
      invalidate(CONTROL_PLANE_KEYS.settings, AI_GOVERNANCE_KEYS.agents),
  });
};

export const useTestExport = () =>
  useMutation({
    mutationKey: ['aiControlPlane:testExport'],
    mutationFn: testExport,
  });

export const useSetDbAccess = () => {
  const invalidate = useInvalidate();
  return useMutation({
    mutationKey: ['aiControlPlane:setDbAccess'],
    mutationFn: (update: DbAccessUpdate) => setDbAccess(update),
    onSettled: () => invalidate(CONTROL_PLANE_KEYS.dbAccess),
  });
};

export const useSetAgentPermissions = () => {
  const invalidate = useInvalidate();
  return useMutation({
    mutationKey: ['aiControlPlane:setPermissions'],
    mutationFn: ({
      name,
      permissions,
    }: {
      name: string;
      permissions: string[];
    }) => setAgentPermissions(name, permissions),
    onSettled: () =>
      invalidate(AI_GOVERNANCE_KEYS.agents, CONTROL_PLANE_KEYS.inventory),
  });
};

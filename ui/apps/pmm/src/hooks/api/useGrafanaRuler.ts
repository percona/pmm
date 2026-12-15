import { useQuery, UseQueryOptions } from '@tanstack/react-query';
import { getFolderRuleGroups, getRulerRule } from 'api/alerting';
import { GrafanaRulerRuleDTO, RulerRuleGroup } from 'types/alerting.types';

export const useGrafanaRulerRule = (
  uid: string,
  options?: Omit<UseQueryOptions<GrafanaRulerRuleDTO>, 'queryKey' | 'queryFn'>
) =>
  useQuery({
    queryKey: ['grafana-ruler-rule', uid],
    queryFn: async () => getRulerRule(uid),
    // Rule definitions change rarely; avoids a refetch per prev/next step
    // through alerts of the same rule.
    staleTime: 30_000,
    ...options,
  });

export const useFolderRuleGroups = (
  folderUid: string,
  options?: Partial<UseQueryOptions<RulerRuleGroup[]>>
) =>
  useQuery({
    queryKey: ['alert-rule-groups:list', folderUid],
    queryFn: () => getFolderRuleGroups(folderUid),
    enabled: !!folderUid,
    ...options,
  });

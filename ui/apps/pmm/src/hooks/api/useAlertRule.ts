import { useQuery, type UseQueryOptions } from '@tanstack/react-query';
import { getAlertRule, getAlertStateChanges } from 'api/alerting';
import type {
  AlertStateChange,
  PrometheusAlertRuleItem,
} from 'types/alerting.types';

// One rule with its alerts; null without one that the user can read.
export const useAlertRule = (
  uid: string,
  options?: Partial<UseQueryOptions<PrometheusAlertRuleItem | null>>
) =>
  useQuery({
    queryKey: ['alerting:rule', uid],
    queryFn: ({ signal }) => getAlertRule(uid, signal),
    ...options,
  });

export const useAlertStateChanges = (
  ruleUid: string,
  options?: Partial<UseQueryOptions<AlertStateChange[]>>
) =>
  useQuery({
    queryKey: ['alerting:stateChanges', ruleUid],
    queryFn: ({ signal }) => getAlertStateChanges(ruleUid, signal),
    ...options,
  });

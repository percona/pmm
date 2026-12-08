import type { ThresholdScope } from 'types/alerting.types';

const TARGET_NOUNS: Record<ThresholdScope, { one: string; other: string }> = {
  THRESHOLD_SCOPE_UNSPECIFIED: { one: 'node', other: 'nodes' },
  THRESHOLD_SCOPE_NODE: { one: 'node', other: 'nodes' },
  THRESHOLD_SCOPE_SERVICE: { one: 'service', other: 'services' },
  THRESHOLD_SCOPE_CLUSTER: { one: 'cluster', other: 'clusters' },
};

export const Messages = {
  title: (targetName: string) => `Alert thresholds: ${targetName}`,
  loading: 'Loading thresholds…',
  empty: (scope: ThresholdScope) =>
    `No alert rules support threshold overrides for this ${TARGET_NOUNS[scope].one}.`,
  error: (scope: ThresholdScope) =>
    `Couldn't load thresholds for this ${TARGET_NOUNS[scope].one}. Close the dialog and try again.`,
  actions: {
    cancel: 'Cancel',
    submit: 'Submit changes',
    reset: 'Reset to default',
  },
  table: {
    columns: {
      ruleTitle: 'Alert rule',
      parameter: 'Parameter',
      default: 'Default',
      override: 'Override',
      unit: 'Unit',
    },
    tooltips: {
      override: (scope: ThresholdScope) =>
        `Overrides the alert threshold for this ${TARGET_NOUNS[scope].one} only. Other ${TARGET_NOUNS[scope].other} keep the rule's default.`,
    },
  },
  success: {
    updated: 'Alert thresholds updated',
  },
};

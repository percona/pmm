import type { Threshold, ThresholdScope } from 'types/alerting.types';

// A table row is a Threshold plus a stable composite id used as the react-hook-form
// field name, and the rule's title.
//
// The title is not part of the thresholds response: rule metadata churns on rename,
// so Grafana stays authoritative for it and the UI joins it on the `pmm_rule_id`
// label. Rows whose rule has since been deleted keep an empty title rather than
// disappearing.
export interface AlertThresholdRow extends Threshold {
  id: string;
  ruleTitle: string;
}

// The node, service or cluster whose thresholds the modal edits.
export interface AlertThresholdsTarget {
  scope: ThresholdScope;
  id: string;
  name: string;
}

export interface AlertThresholdsProps {
  target: AlertThresholdsTarget | null;
  onClose: () => void;
}

// Form values: composite row id -> override value (string while editing).
export type AlertThresholdsFormValues = Record<string, number | undefined>;

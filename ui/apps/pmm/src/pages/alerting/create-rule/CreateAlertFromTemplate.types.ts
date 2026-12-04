import { FilterType, Severity } from 'types/alert-templates.types';

export interface RuleFilterFormValue {
  type: FilterType;
  label: string;
  regexp: string;
}

export type RuleParamFormValue = number | boolean | string;

export interface CreateRuleFormValues {
  template: string;
  name: string;
  severity: Severity;
  // Duration string, e.g. "5m"; normalized to seconds in buildCreateRulePayload.
  pendingPeriod: string;
  folderUid: string;
  group: string;
  interval: string;
  filters: RuleFilterFormValue[];
  params: Record<string, RuleParamFormValue>;
}

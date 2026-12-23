import {
  CreateRulePayload,
  ParamType,
  ParamValue,
  Template,
} from 'types/alert-templates.types';
import {
  durationToSeconds,
  paramValueKey,
  secondsToDuration,
  toDurationString,
} from 'utils/alert-templates.utils';
import {
  PMM_ALERTING_TEMPLATES_PATH,
  PMM_NEW_NAV_GRAFANA_PATH,
} from 'lib/constants';
import { CreateRuleFormValues } from './CreateAlertFromTemplate.types';
import { Messages } from './CreateAlertFromTemplate.messages';
import {
  DEFAULT_PENDING_PERIOD,
  INTERVAL_STEP_SECONDS,
  MIN_INTERVAL_SECONDS,
} from './CreateAlertFromTemplate.constants';

// The whole value as number-and-unit parts, such as "1h30m"; parseDuration skips anything else.
const DURATION_PATTERN = /^(\d+(\.\d+)?(ms|s|m|h))+$/;

export const isDuration = (value: string): boolean =>
  DURATION_PATTERN.test(value.trim());

// Grafana's evaluation-interval rules: a duration of at least 10s in steps of 10s; the error, or undefined.
export const getIntervalError = (value: string): string | undefined => {
  const seconds = durationToSeconds(value);
  if (!isDuration(value) || Number.isNaN(seconds) || seconds <= 0) {
    return Messages.validation.invalidInterval;
  }
  if (seconds < MIN_INTERVAL_SECONDS) {
    return Messages.validation.intervalMin;
  }
  if (seconds % INTERVAL_STEP_SECONDS !== 0) {
    return Messages.validation.intervalMultiple;
  }
  return undefined;
};

// Grafana's New alert rule from template button passes the Grafana page to return to, such as the rule list.
export const getReturnPath = (returnTo: string | null): string =>
  returnTo?.startsWith('/')
    ? `${PMM_NEW_NAV_GRAFANA_PATH}${returnTo}`
    : PMM_ALERTING_TEMPLATES_PATH;

export const getParamDefault = (
  param: Template['params'][number]
): number | boolean | string => {
  switch (param.type) {
    case ParamType.FLOAT:
      return param.float?.default ?? 0;
    case ParamType.BOOL:
      return param.bool?.default ?? false;
    case ParamType.STRING:
      return param.string?.default ?? '';
    default:
      return '';
  }
};

export const getTemplateDefaults = (
  template: Template
): Partial<CreateRuleFormValues> => ({
  template: template.name,
  name: `${template.summary || template.name} alerting rule`,
  severity: template.severity,
  pendingPeriod: template.for
    ? toDurationString(durationToSeconds(template.for))
    : DEFAULT_PENDING_PERIOD,
  params: template.params.reduce<Record<string, number | boolean | string>>(
    (acc, param) => {
      acc[param.name] = getParamDefault(param);
      return acc;
    },
    {}
  ),
});

const coerceParamValue = (
  type: ParamType,
  raw: number | boolean | string
): Partial<ParamValue> => {
  const key = paramValueKey(type);
  if (!key) {
    return {};
  }
  switch (type) {
    case ParamType.FLOAT:
      return { float: Number(raw) };
    case ParamType.BOOL:
      return { bool: Boolean(raw) };
    case ParamType.STRING:
      return { string: String(raw) };
    default:
      return {};
  }
};

export const buildCreateRulePayload = (
  values: CreateRuleFormValues,
  template: Template
): CreateRulePayload => ({
  templateName: template.name,
  name: values.name.trim(),
  group: values.group.trim(),
  folderUid: values.folderUid,
  severity: values.severity,
  for: secondsToDuration(durationToSeconds(values.pendingPeriod)),
  interval: secondsToDuration(durationToSeconds(values.interval)),
  params: template.params.map<ParamValue>((param) => ({
    name: param.name,
    type: param.type,
    ...coerceParamValue(param.type, values.params[param.name]),
  })),
  filters: values.filters
    .filter((filter) => filter.label.trim() !== '')
    .map((filter) => ({
      type: filter.type,
      label: filter.label.trim(),
      regexp: filter.regexp,
    })),
});

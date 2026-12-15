import { formatDurationSeconds, parseDuration } from 'utils/duration.utils';
import { formatTimestampWithTime } from 'utils/datetime.utils';
import type { ChipProps } from '@percona/peak-ui';
import {
  parseComparison,
  type ThresholdOperator,
} from 'utils/alert-evaluation.utils';
import {
  DatasourceType,
  ParamDefinition,
  ParamType,
  ParamUnit,
  Severity,
  Template,
  TemplateExpression,
  TemplateSource,
  TemplateSourceKind,
} from 'types/alert-templates.types';

const EMPTY_VALUE = '—';

// Built-in / SaaS templates carry no creation time; the backend serializes it
// as Go's zero time (0001-01-01...) rather than an empty string.
export const formatCreatedAt = (createdAt?: string): string => {
  if (!createdAt) {
    return EMPTY_VALUE;
  }
  const date = new Date(createdAt);
  if (Number.isNaN(date.getTime()) || date.getUTCFullYear() <= 1) {
    return EMPTY_VALUE;
  }
  return formatTimestampWithTime(createdAt);
};

// Only templates created via the API can be edited or deleted.
export const isTemplateEditable = (template: Template): boolean =>
  template.source === TemplateSource.USER_API;

// A template is dynamic when at least one of its thresholds can be overridden per target.
export const isDynamicTemplate = (template: Template): boolean =>
  !!template.params?.some((param) => param.overridable);

export const getTemplateExportFilename = (template: Template): string =>
  `${template.name}.yaml`;

export const secondsToDuration = (seconds: number): string => `${seconds}s`;

export const durationToSeconds = (duration: string): number =>
  parseDuration(duration) / 1000;

export const beautifyUnit = (unit: ParamUnit): string => {
  switch (unit) {
    case ParamUnit.PERCENTAGE:
      return '%';
    case ParamUnit.SECONDS:
      return 's';
    default:
      return '';
  }
};

// A parameter's default with its unit; undefined when it has none.
export const formatParamDefault = (
  param: ParamDefinition
): string | undefined => {
  const value =
    param.float?.default ?? param.bool?.default ?? param.string?.default;
  if (value === undefined) {
    return undefined;
  }
  return param.type === ParamType.FLOAT
    ? `${value}${beautifyUnit(param.unit)}`
    : String(value);
};

// A parameter's allowed range with its unit, an open end shown as −∞ or ∞; undefined when unbounded.
export const formatParamRange = (
  param: ParamDefinition
): string | undefined => {
  const { min, max } = param.float ?? {};
  if (min === undefined && max === undefined) {
    return undefined;
  }
  return `${min ?? '−∞'} – ${max ?? '∞'}${beautifyUnit(param.unit)}`;
};

export const paramValueKey = (
  type: ParamType
): 'bool' | 'float' | 'string' | null => {
  switch (type) {
    case ParamType.BOOL:
      return 'bool';
    case ParamType.FLOAT:
      return 'float';
    case ParamType.STRING:
      return 'string';
    default:
      return null;
  }
};

const DATASOURCE_LABELS: Record<DatasourceType, string> = {
  [DatasourceType.UNSPECIFIED]: 'Metrics',
  [DatasourceType.METRICS]: 'Metrics',
  [DatasourceType.CLICKHOUSE]: 'ClickHouse',
};

const DATASOURCE_COLORS: Record<DatasourceType, ChipProps['color']> = {
  [DatasourceType.UNSPECIFIED]: 'default',
  [DatasourceType.METRICS]: 'default',
  [DatasourceType.CLICKHOUSE]: 'info',
};

export const formatDatasource = (
  datasource: DatasourceType = DatasourceType.METRICS
): string => DATASOURCE_LABELS[datasource];

export const getDatasourceColor = (
  datasource: DatasourceType = DatasourceType.METRICS
): ChipProps['color'] => DATASOURCE_COLORS[datasource];

export const usesClickHouse = (template?: Template | null): boolean =>
  !!template?.queries?.some(
    (query) => query.datasource === DatasourceType.CLICKHOUSE
  );

export const formatExpression = (expression: TemplateExpression): string =>
  expression.type === 'reduce' && expression.reducer
    ? `reduce(${expression.reducer}): ${expression.expression}`
    : expression.expression;

const RESERVED_NAME_PREFIX = /^(pmm_|saas_)/;

const getDuplicateName = (name: string, existingNames: string[]): string => {
  const base = `${name.replace(RESERVED_NAME_PREFIX, '')}_copy`;
  const taken = new Set(existingNames);
  let candidate = base;
  for (let n = 2; taken.has(candidate); n++) {
    candidate = `${base}_${n}`;
  }
  return candidate;
};

const indentOf = (line: string): number =>
  line.length - line.trimStart().length;

// Replaces a template key's value, including the indented lines of a block scalar.
const replaceKey = (
  lines: string[],
  indent: number,
  key: string,
  value: string
): string[] => {
  const prefix = `${' '.repeat(indent)}${key}:`;
  const start = lines.findIndex((line) => line.startsWith(prefix));
  if (start === -1) {
    return lines;
  }
  let end = start + 1;
  while (
    end < lines.length &&
    (lines[end].trim() === '' || indentOf(lines[end]) > indent)
  ) {
    end++;
  }
  return [...lines.slice(0, start), `${prefix} ${value}`, ...lines.slice(end)];
};

// YAML for a copy of the template: a free name without the reserved pmm_/saas_ prefix
// and " (copy)" after the summary. Empty when the template carries no YAML.
export const toDuplicateYaml = (
  template: Template,
  existingNames: string[]
): string => {
  const lines = template.yaml.split('\n');
  const nameLine = lines.find((line) => /^\s*- name:/.test(line));
  if (!nameLine) {
    return template.yaml;
  }
  const keyIndent = nameLine.indexOf('-') + 2;
  const name = getDuplicateName(template.name, existingNames);
  const withName = lines.map((line) =>
    line === nameLine
      ? `${nameLine.slice(0, keyIndent - 2)}- name: ${name}`
      : line
  );
  // A JSON string is a valid double-quoted YAML scalar, whatever the summary contains.
  return replaceKey(
    withName,
    keyIndent,
    'summary',
    JSON.stringify(`${template.summary} (copy)`)
  ).join('\n');
};

// Built-in templates ship with PMM (or came from Percona Platform); the rest are users'.
export const getTemplateSourceKind = (template: Template): TemplateSourceKind =>
  template.source === TemplateSource.BUILT_IN ||
  template.source === TemplateSource.SAAS
    ? TemplateSourceKind.BUILT_IN
    : TemplateSourceKind.CUSTOM;

// "300s" -> "5m"; empty when the template has no pending period.
export const formatPendingPeriod = (duration?: string): string =>
  duration ? formatDurationSeconds(durationToSeconds(duration)) : '';

// Param values by name, as a rule sets them.
export type TemplateParamValues = Record<string, number | boolean | string>;

const getParamValue = (
  template: Template,
  name: string,
  values?: TemplateParamValues
) => {
  if (values?.[name] !== undefined && values[name] !== '') {
    return values[name];
  }
  const param = template.params?.find((p) => p.name === name);
  return (
    param?.float?.default ?? param?.bool?.default ?? param?.string?.default
  );
};

// Replaces `[[ .param ]]` placeholders with the given values, or else the params' defaults.
export const substituteParams = (
  text: string,
  template: Template,
  values?: TemplateParamValues
): string =>
  text.replace(/\[\[\s*\.(\w+)\s*\]\]/g, (placeholder, name: string) => {
    const value = getParamValue(template, name, values);
    return value === undefined ? placeholder : String(value);
  });

const OPERATOR_WORDS: Record<ThresholdOperator, string> = {
  '>': 'above',
  '>=': 'at or above',
  '<': 'below',
  '<=': 'at or below',
  '==': 'equal to',
  '!=': 'not equal to',
};

// The comparison that decides whether the template fires, with defaults filled in.
const getCondition = (template: Template): string | undefined => {
  if (!template.queries?.length) {
    return template.expr;
  }
  const condition = template.expressions?.find(
    (expression) => expression.refId === template.condition
  );
  return condition?.expression ?? template.queries.at(-1)?.expr;
};

interface FiresWhenOptions {
  // Values the rule sets; params without one use their defaults.
  params?: TemplateParamValues;
  // Pending period the rule sets, as a duration string; the template's by default.
  pending?: string;
}

// A plain sentence for when a rule from this template fires, e.g.
// "Fires when the value is above 80% for 5m."
export const describeFiresWhen = (
  template: Template,
  { params, pending = template.for }: FiresWhenOptions = {}
): string => {
  const pendingText = formatPendingPeriod(pending);
  const forPending = pendingText ? ` for ${pendingText}` : '';
  const condition = getCondition(template);
  const comparison = parseComparison(
    condition ? substituteParams(condition, template, params) : undefined
  );
  if (!comparison) {
    return `Fires when its condition holds${forPending}.`;
  }
  // A unit belongs to a param, so it shows only when the comparison uses that param's value.
  const param = template.params?.find(
    (p) =>
      p.type === ParamType.FLOAT &&
      Number(getParamValue(template, p.name, params)) === comparison.threshold
  );
  const unit = param ? beautifyUnit(param.unit) : '';
  return `Fires when the value is ${OPERATOR_WORDS[comparison.operator]} ${comparison.threshold}${unit}${forPending}.`;
};

// A duration in seconds as a compact string the form and Prometheus both read, e.g. "1h30m".
export const toDurationString = (seconds: number): string =>
  formatDurationSeconds(seconds).replace(/ /g, '') || '0s';

// "SEVERITY_WARNING" -> "warning", the form the alerts' severity label uses.
export const toSeverityLabel = (severity: Severity): string =>
  severity.replace(/^SEVERITY_/, '').toLowerCase();

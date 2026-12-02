import { parseDuration } from 'utils/duration.utils';
import { formatTimestampWithTime } from 'utils/datetime.utils';
import type { ChipProps } from '@percona/peak-ui';
import {
  DatasourceType,
  ParamType,
  ParamUnit,
  Template,
  TemplateExpression,
  TemplateSource,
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

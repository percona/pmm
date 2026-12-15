import { describe, expect, it } from 'vitest';
import {
  beautifyUnit,
  durationToSeconds,
  formatCreatedAt,
  formatDatasource,
  formatExpression,
  getDatasourceColor,
  getTemplateExportFilename,
  isDynamicTemplate,
  isTemplateEditable,
  paramValueKey,
  describeFiresWhen,
  formatParamDefault,
  formatParamRange,
  formatPendingPeriod,
  getTemplateSourceKind,
  secondsToDuration,
  substituteParams,
  toDuplicateYaml,
  toSeverityLabel,
  usesClickHouse,
} from 'utils/alert-templates.utils';
import {
  DatasourceType,
  ParamDefinition,
  ParamType,
  ParamUnit,
  Severity,
  Template,
  TemplateCategory,
  TemplateSource,
  TemplateSourceKind,
} from 'types/alert-templates.types';

const makeTemplate = (source: TemplateSource): Template => ({
  name: 'test',
  summary: 'Test template',
  expr: 'up == 0',
  params: [],
  for: '60s',
  severity: Severity.WARNING,
  labels: {},
  annotations: {},
  source,
  yaml: '',
  category: TemplateCategory.UNSPECIFIED,
});

describe('alert-templates.utils', () => {
  describe('isTemplateEditable', () => {
    it('returns true only for USER_API templates', () => {
      expect(isTemplateEditable(makeTemplate(TemplateSource.USER_API))).toBe(
        true
      );
      expect(isTemplateEditable(makeTemplate(TemplateSource.BUILT_IN))).toBe(
        false
      );
      expect(isTemplateEditable(makeTemplate(TemplateSource.USER_FILE))).toBe(
        false
      );
      expect(isTemplateEditable(makeTemplate(TemplateSource.SAAS))).toBe(false);
    });
  });

  describe('isDynamicTemplate', () => {
    const param = (overridable?: boolean) => ({
      name: 'threshold',
      summary: 'Threshold',
      unit: ParamUnit.PERCENTAGE,
      type: ParamType.FLOAT,
      overridable,
    });

    it('returns true when any param is overridable', () => {
      const template = makeTemplate(TemplateSource.BUILT_IN);
      template.params = [param(false), param(true)];
      expect(isDynamicTemplate(template)).toBe(true);
    });

    it('returns false when no param is overridable', () => {
      const template = makeTemplate(TemplateSource.BUILT_IN);
      expect(isDynamicTemplate(template)).toBe(false);
      template.params = [param(), param(false)];
      expect(isDynamicTemplate(template)).toBe(false);
    });
  });

  describe('duration helpers', () => {
    it('formats seconds as a duration string', () => {
      expect(secondsToDuration(60)).toBe('60s');
    });

    it('parses a duration string back to seconds', () => {
      expect(durationToSeconds('60s')).toBe(60);
      expect(durationToSeconds('2m')).toBe(120);
      expect(durationToSeconds('1h')).toBe(3600);
    });
  });

  describe('param formatting', () => {
    const param = (float?: {
      default?: number;
      min?: number;
      max?: number;
    }): ParamDefinition => ({
      name: 'threshold',
      summary: 'Threshold',
      unit: ParamUnit.SECONDS,
      type: ParamType.FLOAT,
      float,
    });

    it('formats the default with its unit', () => {
      expect(formatParamDefault(param({ default: 60 }))).toBe('60s');
      expect(formatParamDefault(param({}))).toBeUndefined();
    });

    it('formats a range with open ends', () => {
      expect(formatParamRange(param({ min: 0, max: 100 }))).toBe('0 – 100s');
      expect(formatParamRange(param({ min: 0 }))).toBe('0 – ∞s');
      expect(formatParamRange(param({ max: 100 }))).toBe('−∞ – 100s');
      expect(formatParamRange(param({}))).toBeUndefined();
    });
  });

  describe('beautifyUnit', () => {
    it('maps known units and falls back to empty string', () => {
      expect(beautifyUnit(ParamUnit.PERCENTAGE)).toBe('%');
      expect(beautifyUnit(ParamUnit.SECONDS)).toBe('s');
      expect(beautifyUnit(ParamUnit.UNSPECIFIED)).toBe('');
    });
  });

  describe('formatCreatedAt', () => {
    it('returns a dash for empty, zero-time, or invalid values', () => {
      expect(formatCreatedAt(undefined)).toBe('—');
      expect(formatCreatedAt('')).toBe('—');
      expect(formatCreatedAt('0001-01-01T00:00:00Z')).toBe('—');
      expect(formatCreatedAt('not-a-date')).toBe('—');
    });

    it('formats a real timestamp with date and time', () => {
      const result = formatCreatedAt('2026-06-30T14:25:00Z');
      expect(result).not.toBe('—');
      expect(result).toMatch(/2026/);
    });
  });

  describe('getTemplateExportFilename', () => {
    it('appends .yaml to the template name', () => {
      const template = {
        ...makeTemplate(TemplateSource.USER_API),
        name: 'my_template',
      };
      expect(getTemplateExportFilename(template)).toBe('my_template.yaml');
    });
  });

  describe('paramValueKey', () => {
    it('maps param types to oneof value keys', () => {
      expect(paramValueKey(ParamType.BOOL)).toBe('bool');
      expect(paramValueKey(ParamType.FLOAT)).toBe('float');
      expect(paramValueKey(ParamType.STRING)).toBe('string');
      expect(paramValueKey(ParamType.UNSPECIFIED)).toBeNull();
    });
  });

  describe('formatDatasource', () => {
    it('shows Metrics for an unset or Metrics datasource', () => {
      expect(formatDatasource(undefined)).toBe('Metrics');
      expect(formatDatasource(DatasourceType.UNSPECIFIED)).toBe('Metrics');
      expect(formatDatasource(DatasourceType.METRICS)).toBe('Metrics');
    });

    it('shows ClickHouse for a ClickHouse datasource', () => {
      expect(formatDatasource(DatasourceType.CLICKHOUSE)).toBe('ClickHouse');
    });
  });

  describe('getDatasourceColor', () => {
    it('gives ClickHouse its own color', () => {
      expect(getDatasourceColor(undefined)).toBe('default');
      expect(getDatasourceColor(DatasourceType.UNSPECIFIED)).toBe('default');
      expect(getDatasourceColor(DatasourceType.METRICS)).toBe('default');
      expect(getDatasourceColor(DatasourceType.CLICKHOUSE)).toBe('info');
    });
  });

  describe('usesClickHouse', () => {
    const withQueries = (queries: Template['queries']): Template => ({
      ...makeTemplate(TemplateSource.BUILT_IN),
      queries,
    });

    it('is true when any query runs against ClickHouse', () => {
      expect(
        usesClickHouse(
          withQueries([
            { refId: 'A', expr: 'up', datasource: DatasourceType.METRICS },
            {
              refId: 'B',
              expr: 'SELECT 1',
              datasource: DatasourceType.CLICKHOUSE,
            },
          ])
        )
      ).toBe(true);
    });

    it('is false for Metrics queries, queries without a datasource, or no queries', () => {
      expect(
        usesClickHouse(
          withQueries([
            { refId: 'A', expr: 'up', datasource: DatasourceType.METRICS },
          ])
        )
      ).toBe(false);
      expect(usesClickHouse(withQueries([{ refId: 'A', expr: 'up' }]))).toBe(
        false
      );
      expect(usesClickHouse(makeTemplate(TemplateSource.BUILT_IN))).toBe(false);
      expect(usesClickHouse(null)).toBe(false);
      expect(usesClickHouse(undefined)).toBe(false);
    });
  });

  describe('formatExpression', () => {
    it('prefixes a reduce step with its reducer', () => {
      expect(
        formatExpression({
          refId: 'B',
          type: 'reduce',
          reducer: 'max',
          expression: '$A',
        })
      ).toBe('reduce(max): $A');
    });

    it('shows other steps, and a reduce step without a reducer, as is', () => {
      expect(
        formatExpression({ refId: 'C', type: 'math', expression: '$B > 0' })
      ).toBe('$B > 0');
      expect(
        formatExpression({ refId: 'B', type: 'reduce', expression: '$A' })
      ).toBe('$A');
    });
  });

  describe('toDuplicateYaml', () => {
    const BUILT_IN_YAML = [
      'templates:',
      '    - name: pmm_mysql_down',
      '      version: 1',
      '      summary: MySQL down',
      '      expr: mysql_up == 0',
      '      annotations:',
      '        summary: MySQL down ({{ $labels.service_name }})',
      '',
    ].join('\n');

    const builtIn: Template = {
      ...makeTemplate(TemplateSource.BUILT_IN),
      name: 'pmm_mysql_down',
      summary: 'MySQL down',
      yaml: BUILT_IN_YAML,
    };

    it('drops the reserved prefix and marks name and summary as a copy', () => {
      expect(toDuplicateYaml(builtIn, ['pmm_mysql_down'])).toBe(
        [
          'templates:',
          '    - name: mysql_down_copy',
          '      version: 1',
          '      summary: "MySQL down (copy)"',
          '      expr: mysql_up == 0',
          '      annotations:',
          '        summary: MySQL down ({{ $labels.service_name }})',
          '',
        ].join('\n')
      );
    });

    it('numbers the copy when the name is taken', () => {
      expect(
        toDuplicateYaml(builtIn, ['mysql_down_copy', 'mysql_down_copy_2'])
      ).toContain('- name: mysql_down_copy_3\n');
    });

    it('keeps a custom name and replaces a quoted or block summary', () => {
      const custom: Template = {
        ...makeTemplate(TemplateSource.USER_API),
        name: 'my_rule',
        summary: 'Say "hi": now',
        yaml: [
          'templates:',
          '  - name: my_rule',
          '    summary: |-',
          '      Say "hi": now',
          '    expr: up == 0',
        ].join('\n'),
      };

      expect(toDuplicateYaml(custom, ['my_rule'])).toBe(
        [
          'templates:',
          '  - name: my_rule_copy',
          '    summary: "Say \\"hi\\": now (copy)"',
          '    expr: up == 0',
        ].join('\n')
      );
    });

    it('returns YAML without a template entry unchanged', () => {
      const empty = { ...builtIn, yaml: '' };
      expect(toDuplicateYaml(empty, [])).toBe('');
    });
  });

  describe('template summary helpers', () => {
    const cpu: Template = {
      ...makeTemplate(TemplateSource.BUILT_IN),
      expr: 'avg(cpu) * 100 > [[ .threshold ]]',
      for: '300s',
      params: [
        {
          name: 'threshold',
          summary: 'Threshold',
          unit: ParamUnit.PERCENTAGE,
          type: ParamType.FLOAT,
          float: { default: 80 },
        },
      ],
    };

    it('groups sources into built-in and custom', () => {
      expect(getTemplateSourceKind(makeTemplate(TemplateSource.BUILT_IN))).toBe(
        TemplateSourceKind.BUILT_IN
      );
      expect(getTemplateSourceKind(makeTemplate(TemplateSource.SAAS))).toBe(
        TemplateSourceKind.BUILT_IN
      );
      expect(
        getTemplateSourceKind(makeTemplate(TemplateSource.USER_FILE))
      ).toBe(TemplateSourceKind.CUSTOM);
      expect(getTemplateSourceKind(makeTemplate(TemplateSource.USER_API))).toBe(
        TemplateSourceKind.CUSTOM
      );
    });

    it('formats the pending period', () => {
      expect(formatPendingPeriod('300s')).toBe('5m');
      expect(formatPendingPeriod('')).toBe('');
    });

    it('fills placeholders with param defaults and keeps unknown ones', () => {
      expect(
        substituteParams('x > [[ .threshold ]] and [[ .other ]]', cpu)
      ).toBe('x > 80 and [[ .other ]]');
    });

    it('describes when a single-expression template fires', () => {
      expect(describeFiresWhen(cpu)).toBe(
        'Fires when the value is above 80% for 5m.'
      );
      expect(
        describeFiresWhen({
          ...makeTemplate(TemplateSource.BUILT_IN),
          expr: 'mysql_up == 0',
        })
      ).toBe('Fires when the value is equal to 0 for 1m.');
    });

    it('describes a multi-expression template from its condition', () => {
      expect(
        describeFiresWhen({
          ...cpu,
          expr: '',
          queries: [{ refId: 'A', expr: 'avg(cpu)' }],
          expressions: [
            { refId: 'C', type: 'math', expression: '$A <= [[ .threshold ]]' },
          ],
          condition: 'C',
        })
      ).toBe('Fires when the value is at or below 80% for 5m.');
    });

    it('falls back when the condition has no comparison', () => {
      expect(describeFiresWhen({ ...cpu, expr: 'absent(up)', for: '' })).toBe(
        'Fires when its condition holds.'
      );
    });
  });

  describe('toSeverityLabel', () => {
    it("turns the API's severity into the alerts' label form", () => {
      expect(toSeverityLabel(Severity.WARNING)).toBe('warning');
      expect(toSeverityLabel(Severity.EMERGENCY)).toBe('emergency');
    });
  });
});

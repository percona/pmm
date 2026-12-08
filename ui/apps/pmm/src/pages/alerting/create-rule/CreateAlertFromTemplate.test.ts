import { describe, expect, it } from 'vitest';
import {
  buildCreateRulePayload,
  getReturnPath,
  getTemplateDefaults,
} from './CreateAlertFromTemplate.utils';
import { CreateRuleFormValues } from './CreateAlertFromTemplate.types';
import {
  buildCreateRuleSchema,
  createRuleSchema,
} from './CreateAlertFromTemplate.schema';
import {
  FilterType,
  ParamType,
  ParamUnit,
  Severity,
  Template,
  TemplateCategory,
  TemplateSource,
} from 'types/alert-templates.types';

const template: Template = {
  name: 'pmm_mysql_down',
  summary: 'MySQL down',
  expr: 'mysql_up == 0',
  params: [
    {
      name: 'threshold',
      summary: 'Threshold',
      unit: ParamUnit.PERCENTAGE,
      type: ParamType.FLOAT,
      float: { default: 80, min: 0, max: 100 },
    },
    {
      name: 'enabled',
      summary: 'Enabled',
      unit: ParamUnit.UNSPECIFIED,
      type: ParamType.BOOL,
      bool: { default: true },
    },
  ],
  for: '300s',
  severity: Severity.CRITICAL,
  labels: {},
  annotations: {},
  source: TemplateSource.USER_API,
  yaml: '',
  category: TemplateCategory.MYSQL,
};

describe('CreateAlertFromTemplate utils', () => {
  describe('getTemplateDefaults', () => {
    it('seeds name, severity, pending period and param defaults', () => {
      const defaults = getTemplateDefaults(template);
      expect(defaults.template).toBe('pmm_mysql_down');
      expect(defaults.name).toBe('MySQL down alerting rule');
      expect(defaults.severity).toBe(Severity.CRITICAL);
      expect(defaults.pendingPeriod).toBe('5m');
      expect(defaults.params).toEqual({ threshold: 80, enabled: true });
    });

    it('leaves the interval to the chosen evaluation group', () => {
      expect(getTemplateDefaults(template)).not.toHaveProperty('interval');
    });
  });

  describe('getReturnPath', () => {
    it('returns to the Grafana page named in returnTo', () => {
      expect(getReturnPath('/alerting/list')).toBe('/graph/alerting/list');
    });

    it('falls back to the templates page', () => {
      expect(getReturnPath(null)).toBe('/alerting/alert-rule-templates');
      expect(getReturnPath('https://example.com')).toBe(
        '/alerting/alert-rule-templates'
      );
    });
  });

  describe('buildCreateRulePayload', () => {
    const values: CreateRuleFormValues = {
      template: 'pmm_mysql_down',
      name: '  My rule  ',
      severity: Severity.WARNING,
      pendingPeriod: '2m',
      folderUid: 'folder-1',
      group: '  group-a  ',
      interval: '5m',
      filters: [
        { type: FilterType.MATCH, label: 'env', regexp: 'prod' },
        { type: FilterType.MISMATCH, label: '', regexp: 'skip-me' },
      ],
      params: { threshold: '95', enabled: false },
    };

    it('maps params to typed ParamValues and serializes durations', () => {
      const payload = buildCreateRulePayload(values, template);
      expect(payload.templateName).toBe('pmm_mysql_down');
      expect(payload.name).toBe('My rule');
      expect(payload.group).toBe('group-a');
      expect(payload.folderUid).toBe('folder-1');
      expect(payload.for).toBe('120s');
      // Grafana-style duration string is normalized to "<seconds>s".
      expect(payload.interval).toBe('300s');
      expect(payload.params).toEqual([
        { name: 'threshold', type: ParamType.FLOAT, float: 95 },
        { name: 'enabled', type: ParamType.BOOL, bool: false },
      ]);
    });

    it('drops filters with an empty label', () => {
      const payload = buildCreateRulePayload(values, template);
      expect(payload.filters).toEqual([
        { type: FilterType.MATCH, label: 'env', regexp: 'prod' },
      ]);
    });
  });

  describe('evaluation interval validation (mirrors Grafana)', () => {
    const baseValues: CreateRuleFormValues = {
      template: 'pmm_mysql_down',
      name: 'My rule',
      severity: Severity.WARNING,
      pendingPeriod: '1m',
      folderUid: 'folder-1',
      group: 'group-a',
      interval: '1m',
      filters: [],
      params: { threshold: 80, enabled: true },
    };

    const intervalError = (interval: string) => {
      const result = createRuleSchema.safeParse({ ...baseValues, interval });
      if (result.success) {
        return undefined;
      }
      return result.error.issues.find((issue) =>
        issue.path.includes('interval')
      )?.message;
    };

    it('accepts valid duration strings that are multiples of 10s', () => {
      expect(intervalError('1m')).toBeUndefined();
      expect(intervalError('30s')).toBeUndefined();
      expect(intervalError('1h')).toBeUndefined();
    });

    it('rejects invalid, sub-10s, and non-multiple-of-10 intervals', () => {
      expect(intervalError('abc')).toBeDefined();
      expect(intervalError('5s')).toBeDefined();
      expect(intervalError('15s')).toBeDefined();
      expect(intervalError('1m30')).toBeDefined();
    });
  });

  describe('buildCreateRuleSchema params', () => {
    const values: CreateRuleFormValues = {
      template: 'pmm_mysql_down',
      name: 'My rule',
      severity: Severity.WARNING,
      pendingPeriod: '1m',
      folderUid: 'folder-1',
      group: 'group-a',
      interval: '1m',
      filters: [],
      params: { threshold: 80, enabled: true },
    };

    const withString: Template = {
      ...template,
      params: [
        ...template.params,
        {
          name: 'label',
          summary: 'Label',
          unit: ParamUnit.UNSPECIFIED,
          type: ParamType.STRING,
        },
      ],
    };

    const paramErrors = (
      params: CreateRuleFormValues['params'],
      tpl: Template = template
    ) => {
      const result = buildCreateRuleSchema(tpl).safeParse({
        ...values,
        params,
      });
      return result.success
        ? {}
        : Object.fromEntries(
            result.error.issues.map((issue) => [
              issue.path.join('.'),
              issue.message,
            ])
          );
    };

    it('accepts values inside the range, as numbers or number strings', () => {
      expect(paramErrors({ threshold: 80, enabled: true })).toEqual({});
      expect(paramErrors({ threshold: '0', enabled: false })).toEqual({});
      expect(paramErrors({ threshold: '100', enabled: false })).toEqual({});
    });

    it('rejects a missing or out-of-range float', () => {
      expect(paramErrors({ threshold: '', enabled: true })).toEqual({
        'params.threshold': 'This field is required',
      });
      expect(paramErrors({ threshold: '-1', enabled: true })).toEqual({
        'params.threshold': 'Value must be at least 0',
      });
      expect(paramErrors({ threshold: 101, enabled: true })).toEqual({
        'params.threshold': 'Value must be at most 100',
      });
    });

    it('requires a non-blank string param', () => {
      expect(
        paramErrors({ threshold: 80, enabled: true, label: '  ' }, withString)
      ).toEqual({ 'params.label': 'This field is required' });
    });

    it('has no params without a template', () => {
      expect(buildCreateRuleSchema(null).safeParse(values).success).toBe(true);
    });
  });

  describe('pending period validation', () => {
    const values: CreateRuleFormValues = {
      template: 'pmm_mysql_down',
      name: 'My rule',
      severity: Severity.WARNING,
      pendingPeriod: '5m',
      folderUid: 'folder-1',
      group: 'group-a',
      interval: '1m',
      filters: [],
      params: { threshold: 80, enabled: true },
    };

    const pendingError = (pendingPeriod: string, interval = '1m') => {
      const result = buildCreateRuleSchema(template).safeParse({
        ...values,
        pendingPeriod,
        interval,
      });
      return result.success
        ? undefined
        : result.error.issues.find((issue) =>
            issue.path.includes('pendingPeriod')
          )?.message;
    };

    it('accepts a duration at least as long as the evaluation interval', () => {
      expect(pendingError('1m')).toBeUndefined();
      expect(pendingError('1h30m')).toBeUndefined();
    });

    it('rejects something that is not a duration', () => {
      expect(pendingError('5')).toBe('Must be a duration, e.g. 5m or 30s');
      expect(pendingError('')).toBe('Must be a duration, e.g. 5m or 30s');
      expect(pendingError('1h30')).toBe('Must be a duration, e.g. 5m or 30s');
      expect(pendingError('5minutes')).toBe(
        'Must be a duration, e.g. 5m or 30s'
      );
    });

    it('rejects a pending period shorter than the evaluation interval', () => {
      expect(pendingError('30s', '1m')).toBe(
        'Must be at least the evaluation interval (1m)'
      );
    });
  });
});

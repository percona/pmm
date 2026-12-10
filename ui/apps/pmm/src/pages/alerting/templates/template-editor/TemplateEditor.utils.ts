import { parseDocument } from 'yaml';
import {
  ParamType,
  type ParamDefinition,
  type Template,
} from 'types/alert-templates.types';
import {
  beautifyUnit,
  formatPendingPeriod,
  toSeverityLabel,
} from 'utils/alert-templates.utils';
import { capitalize } from 'utils/text.utils';
import { TEMPLATE_CATEGORY_MAP } from '../AlertTemplates.constants';
import {
  PMM_ALERTING_NEW_TEMPLATE_PATH,
  PMM_ALERTING_TEMPLATES_PATH,
} from 'lib/constants';
import { Messages } from './TemplateEditor.messages';

// A small valid template that shows the format: one threshold param, a pending period and annotations.
export const EXAMPLE_TEMPLATE_YAML = `templates:
  - name: node_high_cpu_load
    version: 1
    summary: Node high CPU load
    expr: |-
      (1 - avg by (node_name) (rate(node_cpu_seconds_total{mode="idle"}[5m])))
      * 100
      > [[ .threshold ]]
    params:
      - name: threshold
        summary: A percentage of CPU in use
        unit: '%'
        type: float
        range: [0, 100]
        value: 80
    for: 5m
    severity: warning
    annotations:
      summary: High CPU load on {{ $labels.node_name }}
      description: CPU load is {{ $value }}% on {{ $labels.node_name }}.
`;

const NAME_LINE = /^\s*-\s*name:\s*['"]?([^'"\s#]*)/m;

// The name of the first template in the YAML, or undefined when there is none.
export const getTemplateName = (yaml: string): string | undefined =>
  yaml.match(NAME_LINE)?.[1];

// Line of the first template's name, starting at 1, or undefined when there is none.
export const getTemplateNameLine = (yaml: string): number | undefined => {
  const index = yaml
    .split('\n')
    .findIndex((line) => new RegExp(NAME_LINE.source).test(line));
  return index === -1 ? undefined : index + 1;
};

export interface YamlSyntaxError {
  line: number;
  column: number;
  message: string;
}

// The first YAML syntax error with its position, or undefined when the YAML parses.
export const getYamlSyntaxError = (
  yaml: string
): YamlSyntaxError | undefined => {
  const [error] = parseDocument(yaml, { prettyErrors: true }).errors;
  if (!error) {
    return undefined;
  }
  const [start] = error.linePos ?? [];
  return {
    line: start?.line ?? 1,
    column: start?.col ?? 1,
    // The library appends a code excerpt after the first line; the editor already shows the code.
    message: error.message
      .split('\n')[0]
      .replace(/ at line \d+, column \d+:?$/, ''),
  };
};

// Lines of `current` (starting at 1) that are new or changed against `baseline`, by longest common subsequence.
export const getChangedLines = (
  baseline: string,
  current: string
): number[] => {
  const a = baseline.split('\n');
  const b = current.split('\n');
  const lcs: number[][] = Array.from({ length: a.length + 1 }, () =>
    new Array<number>(b.length + 1).fill(0)
  );
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      lcs[i][j] =
        a[i] === b[j]
          ? lcs[i + 1][j + 1] + 1
          : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
    }
  }
  const changed: number[] = [];
  let i = 0;
  let j = 0;
  while (j < b.length) {
    if (i < a.length && a[i] === b[j]) {
      i++;
      j++;
    } else if (i < a.length && lcs[i + 1][j] >= lcs[i][j + 1]) {
      i++;
    } else {
      changed.push(j + 1);
      j++;
    }
  }
  return changed;
};

export interface TemplateChange {
  label: string;
  // Short old and new values; unset for parts too long to show, like the expression.
  before?: string;
  after?: string;
}

const same = (a: unknown, b: unknown) =>
  JSON.stringify(a) === JSON.stringify(b);

const formatRange = (param: ParamDefinition) => {
  const { min, max } = param.float ?? {};
  return min === undefined && max === undefined
    ? Messages.changes.anyValue
    : `${min ?? '−∞'}–${max ?? '∞'}${beautifyUnit(param.unit)}`;
};

const formatDefault = (param: ParamDefinition) => {
  const value =
    param.float?.default ?? param.bool?.default ?? param.string?.default;
  return value === undefined
    ? Messages.changes.none
    : `${value}${param.type === ParamType.FLOAT ? beautifyUnit(param.unit) : ''}`;
};

const paramChanges = (before: Template, after: Template): TemplateChange[] => {
  const names = before.params.map((param) => param.name);
  // Added, removed or reordered params have no field-by-field comparison.
  if (
    !same(
      names,
      after.params.map((param) => param.name)
    )
  ) {
    return [{ label: Messages.changes.params }];
  }
  return before.params.flatMap((was, index) => {
    const is = after.params[index];
    const changes: TemplateChange[] = [];
    if (formatDefault(was) !== formatDefault(is)) {
      changes.push({
        label: Messages.changes.paramDefault(is.name),
        before: formatDefault(was),
        after: formatDefault(is),
      });
    }
    if (formatRange(was) !== formatRange(is)) {
      changes.push({
        label: Messages.changes.paramRange(is.name),
        before: formatRange(was),
        after: formatRange(is),
      });
    }
    if (!!was.overridable !== !!is.overridable) {
      changes.push({
        label: Messages.changes.paramOverride(is.name),
        before: was.overridable ? Messages.changes.yes : Messages.changes.no,
        after: is.overridable ? Messages.changes.yes : Messages.changes.no,
      });
    }
    if (
      changes.length === 0 &&
      !same({ ...was, float: undefined }, { ...is, float: undefined })
    ) {
      changes.push({ label: Messages.changes.paramOther(is.name) });
    }
    return changes;
  });
};

// What differs between the stored template and the edited one, with old and new values where short.
export const listTemplateChanges = (
  before: Template,
  after: Template
): TemplateChange[] => {
  const changes: TemplateChange[] = [];
  const value = (label: string, format: (template: Template) => string) => {
    if (format(before) !== format(after)) {
      changes.push({ label, before: format(before), after: format(after) });
    }
  };
  const named = (label: string, pick: (template: Template) => unknown) => {
    if (!same(pick(before), pick(after))) {
      changes.push({ label });
    }
  };

  value(Messages.changes.summary, (t) => t.summary);
  value(
    Messages.changes.category,
    (t) => TEMPLATE_CATEGORY_MAP[t.category] ?? t.category
  );
  value(Messages.changes.severity, (t) =>
    capitalize(toSeverityLabel(t.severity))
  );
  value(Messages.changes.pending, (t) => formatPendingPeriod(t.for) || '—');
  changes.push(...paramChanges(before, after));
  named(Messages.changes.expression, (t) => [
    t.expr,
    t.queries,
    t.expressions,
    t.condition,
  ]);
  named(Messages.changes.labels, (t) => t.labels);
  named(Messages.changes.annotations, (t) => t.annotations);
  return changes;
};

export const getEditTemplatePath = (name: string) =>
  `${PMM_ALERTING_TEMPLATES_PATH}/${encodeURIComponent(name)}/edit`;

export const getDuplicateTemplatePath = (name: string) =>
  `${PMM_ALERTING_NEW_TEMPLATE_PATH}?from=${encodeURIComponent(name)}`;

import type { Template } from 'types/alert-templates.types';
import { Messages } from './TemplateEditorDialog.messages';

export enum TemplateEditorMode {
  CREATE = 'create',
  DUPLICATE = 'duplicate',
  EDIT = 'edit',
}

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

const comparable = (template: Template) => ({
  [Messages.changes.summary]: template.summary,
  [Messages.changes.category]: template.category,
  [Messages.changes.severity]: template.severity,
  [Messages.changes.pending]: template.for,
  [Messages.changes.params]: template.params,
  [Messages.changes.expression]: [
    template.expr,
    template.queries,
    template.expressions,
    template.condition,
  ],
  [Messages.changes.labels]: template.labels,
  [Messages.changes.annotations]: template.annotations,
});

// Names of the parts of a template that differ between the stored one and the edited one.
export const listTemplateChanges = (
  before: Template,
  after: Template
): string[] => {
  const was = comparable(before);
  const is = comparable(after);
  return Object.keys(was).filter(
    (key) => JSON.stringify(was[key]) !== JSON.stringify(is[key])
  );
};

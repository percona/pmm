export const Messages = {
  title: 'Create alert rule from template',
  sections: {
    template: 'Template',
    templateSubtitle: 'The alert the rule is built from',
    params: 'Threshold',
    paramsSubtitle: 'When the alert fires',
    details: 'Rule details',
    location: 'Folder and evaluation',
    filters: 'Filters',
    filtersSubtitle: 'Limit the rule to some services or nodes',
    advanced: 'Query and condition',
    advancedSubtitle: 'What the template queries, read-only',
  },
  summary: {
    title: 'Summary',
    noTemplate: 'Choose a template to see when the rule fires.',
    ready: 'Ready to create',
    missing: 'Still needed:',
    groupValue: (group: string, interval: string) =>
      interval ? `${group} (every ${interval})` : group,
    fields: {
      template: 'Template',
      name: 'Rule name',
      severity: 'Severity',
      folder: 'Folder',
      group: 'Evaluation group',
      pending: 'Pending period',
      filters: 'Filters',
    },
    needs: {
      template: 'Choose a template',
      name: 'Name the rule',
      folder: 'Pick a folder',
      group: 'Pick an evaluation group',
    },
  },
  fields: {
    template: 'Template',
    name: 'Rule name',
    severity: 'Severity',
    pendingPeriod: 'Pending period',
    folder: 'Folder',
    newFolder: 'New folder',
    group: 'Evaluation group',
    interval: 'Evaluation interval',
  },
  advanced: {
    ruleAlert: 'Rule alert',
  },
  newFolderModal: {
    title: 'New folder',
    nameLabel: 'Folder name',
    namePlaceholder: 'Enter a name',
    nameRequired: 'Required.',
    cancel: 'Cancel',
    create: 'Create',
    error: 'Failed to create folder',
  },
  pendingHelper:
    'How long the condition must hold before the alert fires, e.g. 5m. At least the evaluation interval.',
  templatePlaceholder: 'Search by summary or name',
  dynamic: 'Dynamic',
  intervalHelper:
    'How often the rule is evaluated, e.g. 1m, 30s (min 10s, multiple of 10s).',
  group: {
    label: 'Evaluation group and interval',
    labelNoFolder:
      'Select a folder before setting evaluation group and interval',
    placeholder: 'Select an evaluation group...',
    loading: 'Loading groups...',
    or: 'or',
    newGroup: 'New evaluation group',
    evaluatedEvery: (interval: string) =>
      `All rules in the selected group are evaluated every ${interval}.`,
  },
  newGroupModal: {
    title: 'New evaluation group',
    subtitle: 'Create a new evaluation group to use for this alert rule.',
    nameLabel: 'Evaluation group name',
    nameDescription:
      'A group evaluates all its rules over the same evaluation interval.',
    namePlaceholder: 'Enter a name',
    nameRequired: 'Required.',
    nameTaken: 'A group with this name already exists in the folder.',
    intervalLabel: 'Evaluation interval',
    intervalDescription: 'How often all rules in the group are evaluated.',
    cancel: 'Cancel',
    create: 'Create',
  },
  filters: {
    add: 'Add filter',
    label: 'Label',
    type: 'Operator',
    regexp: 'Value / regexp',
    remove: 'Remove filter',
    qanHint:
      "For Query Analytics (ClickHouse) templates, filters apply to the columns the query returns, e.g. service_name, node_name, region, environment. A label the query doesn't return counts as empty, as for metrics. Custom labels aren't available.",
  },
  filterTypes: {
    match: 'Matches (=~)',
    mismatch: 'Does not match (!~)',
  },
  cancel: 'Cancel',
  submit: 'Create alert rule',
  success: 'Alert rule created successfully',
  loadError: 'Failed to load alert templates',
  validation: {
    required: 'This field is required',
    min: (min: number) => `Value must be at least ${min}`,
    max: (max: number) => `Value must be at most ${max}`,
    invalidDuration: 'Must be a duration, e.g. 5m or 30s',
    pendingBelowInterval: (interval: string) =>
      `Must be at least the evaluation interval (${interval})`,
    invalidInterval: 'Must be a valid duration, e.g. 1m or 30s',
    intervalMin: 'Cannot be less than 10 seconds',
    intervalMultiple: 'Must be a multiple of 10 seconds',
  },
  params: {
    helper: ({
      min,
      max,
      defaultValue,
      unit,
    }: {
      min?: number;
      max?: number;
      defaultValue?: number;
      unit: string;
    }) =>
      [
        min !== undefined && max !== undefined
          ? `Range ${min}–${max}${unit}`
          : min !== undefined
            ? `At least ${min}${unit}`
            : max !== undefined
              ? `At most ${max}${unit}`
              : '',
        defaultValue !== undefined ? `default ${defaultValue}${unit}` : '',
      ]
        .filter(Boolean)
        .join(', '),
    dynamicTitle: 'Dynamic threshold.',
    dynamicNote:
      'After the rule is created, you can set a different value for individual nodes without editing the rule, in',
    dynamicLink: 'Inventory → Nodes',
  },
};

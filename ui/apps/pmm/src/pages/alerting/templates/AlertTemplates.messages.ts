export const Messages = {
  title: 'Alert templates',
  description:
    'Ready-made alert rule definitions. Pick a template, set its thresholds, and PMM creates the alert rule for you.',
  addButton: 'New template',
  selected: (count: number) => `${count} selected`,
  empty: 'No alert templates found',
  emptyFiltered: 'No alert templates match the filters',
  loadError:
    'Failed to load alert templates. Check that the server is running and try again.',
  notFound: (name: string) => `Template "${name}" not found.`,
  dynamic: 'Dynamic',
  filters: {
    category: 'Category',
    source: 'Source',
    severity: 'Severity',
    all: 'All',
    clear: 'Clear filters',
    dynamicOnly: 'Dynamic only',
    dynamicOnlyHint:
      'Templates with a threshold you can override per node or service',
  },
  columns: {
    name: 'Name',
    category: 'Category',
    severity: 'Severity',
    source: 'Source',
    actions: 'Actions',
  },
  actions: {
    createRule: 'Create alert rule',
    more: 'More actions',
    view: 'View details',
    duplicate: 'Duplicate…',
    copy: 'Copy YAML',
    download: 'Download .yaml',
    downloadSelected: (count: number) => `Download .yaml (${count})`,
    clearSelection: 'Clear selection',
    edit: 'Edit…',
    delete: 'Delete…',
    builtInReadOnly:
      'Built-in templates are read-only. Duplicate it to change it.',
  },
  copy: {
    success: 'Template YAML copied to clipboard',
    error: 'Failed to copy to clipboard',
  },
  source: {
    builtIn: 'Built-in',
    custom: 'Custom',
  },
  category: {
    unspecified: 'Unspecified',
    pmm: 'PMM',
    mongodb: 'MongoDB',
    mysql: 'MySQL',
    node: 'Node',
    posgresql: 'PostgreSQL',
    proxysql: 'ProxySQL',
    valkey: 'Valkey',
    qan: 'Query Analytics',
    haproxy: 'HAProxy',
  },
};

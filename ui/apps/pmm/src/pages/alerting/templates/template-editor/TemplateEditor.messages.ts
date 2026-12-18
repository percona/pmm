export const Messages = {
  title: {
    create: 'New alert template',
    duplicate: 'Duplicate template',
    edit: 'Edit template',
  },
  subtitle: {
    create: 'Write or paste a template in YAML, or upload a .yaml file.',
    reference: 'Template format reference',
    duplicate: (summary: string) =>
      `Copy of ${summary}. The name and summary were changed so the copy can be saved.`,
  },
  notFound: 'The template was not found. It may have been deleted.',
  syntax: {
    title: (line: number, column: number) =>
      `YAML syntax error at line ${line}, column ${column}`,
  },
  editor: {
    placeholder: 'Paste the template YAML, upload a file or insert an example',
    fileName: 'template.yaml',
    insertExample: 'Insert example',
    insertExampleDisabled: 'Clear the editor to insert the example',
    upload: 'Upload file',
    readError: 'Failed to read the file',
    nameLocked:
      'The name line is locked because templates are identified by name. To rename, duplicate the template and delete this one.',
  },
  preview: {
    title: 'Preview',
    validationTitle: 'Validation',
    changesTitle: 'Changes',
    empty: 'Add a template to see what the server would store.',
    checking: 'Checking the template…',
    valid: 'Valid template',
    invalid: 'The template has a problem. Fix it to continue.',
    error: 'The server rejected the template',
    fields: {
      name: 'Name',
      summary: 'Summary',
      category: 'Category',
      severity: 'Severity',
      pending: 'Pending',
      params: 'Parameters',
    },
    param: (name: string, defaultValue?: string, range?: string) =>
      [name, defaultValue && `default ${defaultValue}`, range]
        .filter(Boolean)
        .join(' · '),
    dynamic: 'Dynamic',
    editNote:
      'Saving changes only the template. Rules already created from it keep their settings.',
  },
  changes: {
    noChanges: 'No changes yet',
    none: 'none',
    anyValue: 'any value',
    yes: 'yes',
    no: 'no',
    paramDefault: (name: string) => `${name} default`,
    paramRange: (name: string) => `${name} range`,
    paramOverride: (name: string) => `${name} per-node override`,
    paramOther: (name: string) => `${name} definition`,
    count: (count: number) =>
      `${count} unsaved ${count === 1 ? 'change' : 'changes'}`,
    summary: 'Summary',
    category: 'Category',
    severity: 'Severity',
    pending: 'Pending period',
    params: 'Parameters',
    expression: 'Expression',
    labels: 'Labels',
    annotations: 'Annotations',
  },
  footer: {
    fix: 'Fix the problem to continue',
  },
  discard: {
    title: 'Discard unsaved changes?',
    content: 'The changes you made to this template will be lost.',
    keep: 'Keep editing',
    confirm: 'Discard',
  },
  actions: {
    cancel: 'Cancel',
    add: 'Add template',
    addCopy: 'Add copy',
    save: 'Save changes',
  },
  success: {
    create: 'Alert template added',
    edit: 'Alert template saved',
  },
  error: {
    create: 'Failed to add the alert template',
    edit: 'Failed to save the alert template',
  },
};

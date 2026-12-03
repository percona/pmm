export const Messages = {
  title: {
    create: 'Add alert template',
    duplicate: 'Duplicate alert template',
    edit: (name: string) => `Edit alert template ${name}`,
  },
  editor: {
    label: 'Template (YAML)',
    placeholder: 'Paste the template YAML, upload a file or insert an example',
    insertExample: 'Insert example',
    insertExampleDisabled: 'Clear the editor to insert the example',
    upload: 'Upload file',
    drop: 'Drop a .yaml file to load it',
    readError: 'Failed to read the file',
    nameLocked:
      'The name line is locked: a template keeps its name. Duplicate it to use another name.',
    docs: 'Template format',
  },
  preview: {
    title: 'Preview',
    empty: 'The template the server would store appears here once you add one.',
    checking: 'Checking the template…',
    error: 'The server rejected the template',
  },
  changes: {
    title: 'Changed',
    none: 'No changes yet',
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
  discard: {
    title: 'Discard unsaved changes?',
    content: 'The changes you made to this template will be lost.',
    keep: 'Keep editing',
    confirm: 'Discard',
  },
  actions: {
    cancel: 'Cancel',
    add: 'Add',
    save: 'Save',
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

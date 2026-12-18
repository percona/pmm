export enum TemplateEditorMode {
  CREATE = 'create',
  DUPLICATE = 'duplicate',
  EDIT = 'edit',
}

// Router state the list passes, so the editor can return to it with its filters.
export interface TemplateEditorLocationState {
  listSearch?: string;
}

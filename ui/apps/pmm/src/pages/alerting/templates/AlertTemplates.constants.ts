import type { FilterOption } from 'components/filter-select';
import {
  TemplateCategory,
  TemplateSourceKind,
} from 'types/alert-templates.types';
import { SEVERITY_BAND_OPTIONS } from '../status/alert-severity';
import { Messages } from './AlertTemplates.messages';
import { TemplateEditorMode } from './template-editor';
import { AlertTemplatesModalType } from './AlertTemplates.types';

export const ALERT_TEMPLATES_TABLE_NAME = 'alert-templates';

export const ALERT_TEMPLATES_URL_STATE_OPTIONS = {
  paramPrefix: 'templates',
  defaults: { pagination: { pageIndex: 0, pageSize: 25 } },
  initialShowGlobalFilter: true,
};

// URL parameter that names the template open in the details pane.
export const DETAILS_PARAM = 'details';

// Keeps the row actions in view when the table scrolls sideways.
export const ALERT_TEMPLATES_COLUMN_PINNING = { right: ['mrt-row-actions'] };

export enum TemplateColumn {
  NAME = 'name',
  CATEGORY = 'category',
  SEVERITY = 'severity',
  SOURCE = 'source',
}

export const TEMPLATE_CATEGORY_MAP: Record<TemplateCategory, string> = {
  [TemplateCategory.UNSPECIFIED]: Messages.category.unspecified,
  [TemplateCategory.PMM]: Messages.category.pmm,
  [TemplateCategory.MONGODB]: Messages.category.mongodb,
  [TemplateCategory.MYSQL]: Messages.category.mysql,
  [TemplateCategory.NODE]: Messages.category.node,
  [TemplateCategory.POSTGRESQL]: Messages.category.posgresql,
  [TemplateCategory.PROXYSQL]: Messages.category.proxysql,
  [TemplateCategory.VALKEY]: Messages.category.valkey,
  [TemplateCategory.HAPROXY]: Messages.category.haproxy,
  [TemplateCategory.QAN]: Messages.category.qan,
};

export const TEMPLATE_CATEGORY_OPTIONS: FilterOption[] = [
  { value: TemplateCategory.HAPROXY, label: Messages.category.haproxy },
  { value: TemplateCategory.MONGODB, label: Messages.category.mongodb },
  { value: TemplateCategory.MYSQL, label: Messages.category.mysql },
  { value: TemplateCategory.NODE, label: Messages.category.node },
  { value: TemplateCategory.POSTGRESQL, label: Messages.category.posgresql },
  { value: TemplateCategory.PROXYSQL, label: Messages.category.proxysql },
  { value: TemplateCategory.QAN, label: Messages.category.qan },
  { value: TemplateCategory.VALKEY, label: Messages.category.valkey },
  { value: TemplateCategory.PMM, label: Messages.category.pmm },
  { value: TemplateCategory.UNSPECIFIED, label: Messages.category.unspecified },
];

export const TEMPLATE_SOURCE_MAP: Record<TemplateSourceKind, string> = {
  [TemplateSourceKind.BUILT_IN]: Messages.source.builtIn,
  [TemplateSourceKind.CUSTOM]: Messages.source.custom,
};

export const TEMPLATE_SOURCE_OPTIONS: FilterOption[] = [
  { value: TemplateSourceKind.BUILT_IN, label: Messages.source.builtIn },
  { value: TemplateSourceKind.CUSTOM, label: Messages.source.custom },
];

// Templates are filtered by severity band, as alerts are: Emergency matches Critical.
export const TEMPLATE_SEVERITY_OPTIONS: FilterOption[] = SEVERITY_BAND_OPTIONS;

export const TEMPLATE_FILTERS = [
  {
    id: TemplateColumn.CATEGORY,
    label: Messages.filters.category,
    options: TEMPLATE_CATEGORY_OPTIONS,
  },
  {
    id: TemplateColumn.SOURCE,
    label: Messages.filters.source,
    options: TEMPLATE_SOURCE_OPTIONS,
  },
  {
    id: TemplateColumn.SEVERITY,
    label: Messages.filters.severity,
    options: TEMPLATE_SEVERITY_OPTIONS,
  },
];

export const EDITOR_MODES: Partial<
  Record<NonNullable<AlertTemplatesModalType>, TemplateEditorMode>
> = {
  create: TemplateEditorMode.CREATE,
  duplicate: TemplateEditorMode.DUPLICATE,
  edit: TemplateEditorMode.EDIT,
};

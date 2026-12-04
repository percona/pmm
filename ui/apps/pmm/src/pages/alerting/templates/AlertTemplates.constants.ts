import type { FC } from 'react';
import type { SvgIconProps } from '@mui/material/SvgIcon';
import {
  HaproxyIcon,
  NetworkNodeIcon,
  PerconaIcon,
  PerconaMoIcon,
  PerconaMyIcon,
  PerconaPoIcon,
  PerconaVaIcon,
  ProxyIcon,
  QueryStatsIcon,
} from '@percona/peak-ui';
import type { FilterOption } from 'components/filter-select';
import {
  TemplateCategory,
  TemplateSourceKind,
} from 'types/alert-templates.types';
import { SEVERITY_BAND_OPTIONS } from '../status/alert-severity';
import { Messages } from './AlertTemplates.messages';
import { TemplateEditorMode } from './template-editor/TemplateEditorDialog.types';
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
  DYNAMIC = 'dynamic',
}

// Toolbar switch: only templates with a threshold that can be overridden per node or service.
export const DYNAMIC_FILTER = { id: TemplateColumn.DYNAMIC, value: 'true' };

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

// The icons Inventory and the sidebar use for the same technologies.
export const TEMPLATE_CATEGORY_ICON: Partial<
  Record<TemplateCategory, FC<SvgIconProps>>
> = {
  [TemplateCategory.PMM]: PerconaIcon,
  [TemplateCategory.MONGODB]: PerconaMoIcon,
  [TemplateCategory.MYSQL]: PerconaMyIcon,
  [TemplateCategory.NODE]: NetworkNodeIcon,
  [TemplateCategory.POSTGRESQL]: PerconaPoIcon,
  [TemplateCategory.PROXYSQL]: ProxyIcon,
  [TemplateCategory.VALKEY]: PerconaVaIcon,
  [TemplateCategory.HAPROXY]: HaproxyIcon,
  [TemplateCategory.QAN]: QueryStatsIcon,
};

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

export const EDITOR_MODES: Partial<
  Record<NonNullable<AlertTemplatesModalType>, TemplateEditorMode>
> = {
  create: TemplateEditorMode.CREATE,
  duplicate: TemplateEditorMode.DUPLICATE,
  edit: TemplateEditorMode.EDIT,
};

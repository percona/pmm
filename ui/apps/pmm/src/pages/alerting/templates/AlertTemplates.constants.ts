import type { FC } from 'react';
import type { SvgIconProps } from '@mui/material/SvgIcon';
import { NetworkNodeIcon, PerconaIcon, QueryStatsIcon } from '@percona/peak-ui';
import { SERVICE_TYPE_ICONS } from 'lib/constants';
import { ManagedServiceType } from 'types/services.types';
import type { FilterOption } from 'components/filter-select';
import {
  TemplateCategory,
  TemplateSourceKind,
} from 'types/alert-templates.types';
import { SEVERITY_BAND_OPTIONS } from '../status/alert-severity';
import { Messages } from './AlertTemplates.messages';

export const ALERT_TEMPLATES_TABLE_NAME = 'alert-templates';

export const ALERT_TEMPLATES_URL_STATE_OPTIONS = {
  paramPrefix: 'templates',
  defaults: { pagination: { pageIndex: 0, pageSize: 25 } },
  initialShowGlobalFilter: true,
};

// URL parameter that names the template open in the details pane.
export const DETAILS_PARAM = 'details';

export const SELECTED_TEMPLATES_FILENAME = 'alert-templates.yaml';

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

export const TEMPLATE_CATEGORY_ICON: Partial<
  Record<TemplateCategory, FC<SvgIconProps>>
> = {
  [TemplateCategory.PMM]: PerconaIcon,
  [TemplateCategory.MONGODB]: SERVICE_TYPE_ICONS[ManagedServiceType.mongodb],
  [TemplateCategory.MYSQL]: SERVICE_TYPE_ICONS[ManagedServiceType.mysql],
  [TemplateCategory.NODE]: NetworkNodeIcon,
  [TemplateCategory.POSTGRESQL]:
    SERVICE_TYPE_ICONS[ManagedServiceType.postgresql],
  [TemplateCategory.PROXYSQL]: SERVICE_TYPE_ICONS[ManagedServiceType.proxysql],
  [TemplateCategory.VALKEY]: SERVICE_TYPE_ICONS[ManagedServiceType.valkey],
  [TemplateCategory.HAPROXY]: SERVICE_TYPE_ICONS[ManagedServiceType.haproxy],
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

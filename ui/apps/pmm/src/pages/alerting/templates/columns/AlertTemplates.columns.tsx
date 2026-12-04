import Chip from '@mui/material/Chip';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { MRT_ColumnDef } from '@percona/peak-ui';
import type { Template } from 'types/alert-templates.types';
import {
  getTemplateSourceKind,
  isDynamicTemplate,
  toSeverityLabel,
} from 'utils/alert-templates.utils';
import {
  AlertSeverity,
  SEVERITY_BAND_ORDER,
  getSeverityBand,
} from '../../status/alert-severity';
import { Messages } from '../AlertTemplates.messages';
import { CategoryLabel } from '../components/category-label';
import {
  TEMPLATE_SEVERITY_OPTIONS,
  TEMPLATE_SOURCE_MAP,
  TEMPLATE_SOURCE_OPTIONS,
  TemplateColumn,
} from '../AlertTemplates.constants';

// Severity band of a template, e.g. Critical for an Emergency template.
const getTemplateSeverityBand = (template: Template) =>
  getSeverityBand(toSeverityLabel(template.severity)) ?? 'info';

export const ALERT_TEMPLATES_COLUMNS: MRT_ColumnDef<Template>[] = [
  {
    id: TemplateColumn.NAME,
    // Search matches the summary and the machine name; sorting follows the summary.
    accessorFn: (template) => `${template.summary} ${template.name}`,
    header: Messages.columns.name,
    enableColumnFilter: false,
    size: 320,
    Cell: ({ row: { original } }) => (
      <Stack gap={0.25} minWidth={0}>
        <Stack direction="row" alignItems="center" gap={1}>
          <Typography variant="body2" fontWeight={500}>
            {original.summary || original.name}
          </Typography>
          {isDynamicTemplate(original) && (
            <Chip
              size="small"
              color="info"
              label={Messages.dynamic}
              data-testid="dynamic-template-badge"
            />
          )}
        </Stack>
        <Typography
          variant="caption"
          color="text.secondary"
          fontFamily="Roboto Mono, monospace"
          data-testid="template-machine-name"
        >
          {original.name}
        </Typography>
      </Stack>
    ),
  },
  {
    id: TemplateColumn.CATEGORY,
    accessorKey: 'category',
    header: Messages.columns.category,
    filterFn: 'equals',
    enableGlobalFilter: false,
    Cell: ({ row: { original } }) => (
      <CategoryLabel category={original.category} />
    ),
  },
  {
    id: TemplateColumn.SEVERITY,
    accessorFn: getTemplateSeverityBand,
    header: Messages.columns.severity,
    filterVariant: 'select',
    filterFn: 'equals',
    filterSelectOptions: TEMPLATE_SEVERITY_OPTIONS,
    enableGlobalFilter: false,
    // Most severe first.
    sortingFn: (a, b) =>
      SEVERITY_BAND_ORDER.indexOf(getTemplateSeverityBand(a.original)) -
      SEVERITY_BAND_ORDER.indexOf(getTemplateSeverityBand(b.original)),
    Cell: ({ row: { original } }) => (
      <AlertSeverity severity={toSeverityLabel(original.severity)} />
    ),
  },
  {
    id: TemplateColumn.SOURCE,
    accessorFn: getTemplateSourceKind,
    header: Messages.columns.source,
    filterVariant: 'select',
    filterFn: 'equals',
    filterSelectOptions: TEMPLATE_SOURCE_OPTIONS,
    enableGlobalFilter: false,
    size: 110,
    Cell: ({ row: { original } }) =>
      TEMPLATE_SOURCE_MAP[getTemplateSourceKind(original)],
  },
  {
    // Hidden; the toolbar's Dynamic only switch filters on it.
    id: TemplateColumn.DYNAMIC,
    accessorFn: (template) => String(isDynamicTemplate(template)),
    header: Messages.dynamic,
    filterFn: 'equals',
    enableGlobalFilter: false,
  },
];

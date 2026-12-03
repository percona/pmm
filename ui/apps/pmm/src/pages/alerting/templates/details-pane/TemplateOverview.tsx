import type { FC } from 'react';
import Grid from '@mui/material/Grid';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import DataPoint from 'components/details-pane/DataPoint';
import { TemplateSteps } from 'components/template-steps';
import type { Template } from 'types/alert-templates.types';
import {
  describeFiresWhen,
  formatDatasource,
  formatPendingPeriod,
  getTemplateSourceKind,
  toSeverityLabel,
} from 'utils/alert-templates.utils';
import {
  TEMPLATE_CATEGORY_MAP,
  TEMPLATE_SOURCE_MAP,
} from '../AlertTemplates.constants';
import AlertSeverityDetail from '../../status/details-pane/details/severity/AlertSeverityDetail';
import { ParamDetails } from './ParamDetails';
import { Messages } from './TemplateDetailsPane.messages';

// When the template fires, its values, parameters and queries; shared by the details
// pane and the template editor's preview.
export const TemplateOverview: FC<{ template: Template }> = ({ template }) => {
  const datasources = [
    ...new Set(
      template.queries?.map((query) => formatDatasource(query.datasource))
    ),
  ];

  return (
    <>
      <Stack gap={1}>
        <Typography variant="h6">{Messages.sections.summary}</Typography>
        <Typography variant="body1" data-testid="template-fires-when">
          {describeFiresWhen(template)}
        </Typography>
        <Grid container columnSpacing={3}>
          <DataPoint
            title={Messages.fields.category}
            size={{ xs: 6, md: 4, lg: 2 }}
          >
            {TEMPLATE_CATEGORY_MAP[template.category]}
          </DataPoint>
          <DataPoint
            title={Messages.fields.severity}
            size={{ xs: 6, md: 4, lg: 2 }}
          >
            <AlertSeverityDetail
              severity={toSeverityLabel(template.severity)}
            />
          </DataPoint>
          <DataPoint
            title={Messages.fields.pending}
            size={{ xs: 6, md: 4, lg: 2 }}
          >
            {formatPendingPeriod(template.for) || undefined}
          </DataPoint>
          <DataPoint
            title={Messages.fields.source}
            size={{ xs: 6, md: 4, lg: 2 }}
          >
            {TEMPLATE_SOURCE_MAP[getTemplateSourceKind(template)]}
          </DataPoint>
          <DataPoint
            title={Messages.fields.datasource}
            size={{ xs: 6, md: 4, lg: 2 }}
          >
            {(datasources.length ? datasources : [formatDatasource()]).join(
              ', '
            )}
          </DataPoint>
        </Grid>
      </Stack>

      {template.params.length > 0 && (
        <Stack gap={1}>
          <Typography variant="h6">{Messages.sections.params}</Typography>
          <Grid container columnSpacing={3}>
            {template.params.map((param) => (
              <ParamDetails key={param.name} param={param} />
            ))}
          </Grid>
        </Stack>
      )}

      <Stack gap={2}>
        <Typography variant="h6">{Messages.sections.expression}</Typography>
        <TemplateSteps template={template} />
      </Stack>
    </>
  );
};

export default TemplateOverview;

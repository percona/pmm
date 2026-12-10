import type { FC } from 'react';
import Chip from '@mui/material/Chip';
import Grid from '@mui/material/Grid';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import DataPoint from 'components/details-pane/DataPoint';
import { ParamType, type ParamDefinition } from 'types/alert-templates.types';
import { beautifyUnit } from 'utils/alert-templates.utils';
import { Messages } from './TemplateDetailsPane.messages';

const formatParamDefault = (param: ParamDefinition): string | undefined => {
  const value =
    param.float?.default ?? param.bool?.default ?? param.string?.default;
  if (value === undefined) {
    return undefined;
  }
  return param.type === ParamType.FLOAT
    ? `${value}${beautifyUnit(param.unit)}`
    : String(value);
};

const formatParamRange = (param: ParamDefinition): string | undefined => {
  const { min, max } = param.float ?? {};
  if (min === undefined && max === undefined) {
    return undefined;
  }
  return `${min ?? '−∞'} – ${max ?? '∞'}${beautifyUnit(param.unit)}`;
};

const Muted: FC<{ text: string }> = ({ text }) => (
  <Typography component="span" color="text.secondary">
    {text}
  </Typography>
);

// One parameter: its summary, then a row of labeled fields like the Summary grid.
export const ParamDetails: FC<{ param: ParamDefinition }> = ({ param }) => (
  <Stack gap={1} data-testid={`template-param-${param.name}`}>
    {param.summary && (
      <Typography variant="body1" fontWeight={500}>
        {param.summary}
      </Typography>
    )}
    <Grid container columnSpacing={3}>
      <DataPoint title={Messages.param.default} size={{ xs: 6, md: 3 }}>
        {formatParamDefault(param) ?? <Muted text={Messages.param.noDefault} />}
      </DataPoint>
      <DataPoint title={Messages.param.range} size={{ xs: 6, md: 3 }}>
        {formatParamRange(param) ?? <Muted text={Messages.param.anyValue} />}
      </DataPoint>
      <DataPoint title={Messages.param.override} size={{ xs: 6, md: 3 }}>
        {param.overridable ? (
          <Chip size="small" color="info" label={Messages.param.dynamic} />
        ) : (
          <Muted text={Messages.param.fixed} />
        )}
      </DataPoint>
      <DataPoint title={Messages.param.id} size={{ xs: 6, md: 3 }}>
        <Typography component="span" fontFamily="Roboto Mono, monospace">
          {param.name}
        </Typography>
      </DataPoint>
    </Grid>
  </Stack>
);

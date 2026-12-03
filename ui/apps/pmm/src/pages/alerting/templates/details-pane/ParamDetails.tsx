import type { FC } from 'react';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import DataPoint from 'components/details-pane/DataPoint';
import { ParamType, type ParamDefinition } from 'types/alert-templates.types';
import { beautifyUnit } from 'utils/alert-templates.utils';
import { Messages } from './TemplateDetailsPane.messages';

const formatParamDefault = (param: ParamDefinition): string => {
  const value =
    param.float?.default ?? param.bool?.default ?? param.string?.default;
  return value === undefined
    ? Messages.param.noDefault
    : `${value}${param.type === ParamType.FLOAT ? beautifyUnit(param.unit) : ''}`;
};

const formatParamRange = (param: ParamDefinition): string | undefined => {
  const { min, max } = param.float ?? {};
  if (min === undefined && max === undefined) {
    return undefined;
  }
  return `${min ?? '−∞'} – ${max ?? '∞'}${beautifyUnit(param.unit)}`;
};

export const ParamDetails: FC<{ param: ParamDefinition }> = ({ param }) => {
  const range = formatParamRange(param);
  return (
    <DataPoint
      title={param.summary || param.name}
      subtitle={param.name}
      size={{ xs: 12, md: 6, lg: 4 }}
    >
      <Stack gap={0.5} data-testid={`template-param-${param.name}`}>
        <Typography variant="body2">{`${Messages.param.default}: ${formatParamDefault(param)}`}</Typography>
        {range && (
          <Typography variant="body2">{`${Messages.param.range}: ${range}`}</Typography>
        )}
        {param.overridable && (
          <Typography variant="body2" color="text.secondary">
            {Messages.param.overridable}
          </Typography>
        )}
      </Stack>
    </DataPoint>
  );
};

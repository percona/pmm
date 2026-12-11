import type { FC } from 'react';
import Alert from '@mui/material/Alert';
import InputAdornment from '@mui/material/InputAdornment';
import Link from '@mui/material/Link';
import Slider from '@mui/material/Slider';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import TuneOutlinedIcon from '@mui/icons-material/TuneOutlined';
import { SwitchInput, TextInput } from '@percona/peak-ui';
import { Link as RouterLink } from 'react-router-dom';
import { PMM_INVENTORY_NODES_PATH } from 'lib/constants';
import { Controller, useFormContext } from 'react-hook-form';
import {
  ParamType,
  type ParamDefinition,
  type Template,
} from 'types/alert-templates.types';
import { beautifyUnit } from 'utils/alert-templates.utils';
import type { CreateRuleFormValues } from '../CreateAlertFromTemplate.types';
import { Messages } from '../CreateAlertFromTemplate.messages';

interface Props {
  template: Template | null;
}

const FloatParamField: FC<{ param: ParamDefinition }> = ({ param }) => {
  const { control } = useFormContext<CreateRuleFormValues>();
  const name = `params.${param.name}` as const;
  const unit = beautifyUnit(param.unit);
  const { min, max, default: defaultValue } = param.float ?? {};
  const hasRange = min !== undefined && max !== undefined && max > min;

  return (
    <Stack gap={0.5}>
      <TextInput
        name={name}
        label={param.summary || param.name}
        isRequired
        textFieldProps={{
          type: 'number',
          helperText: Messages.params.helper({
            min,
            max,
            defaultValue,
            unit,
          }),
          slotProps: {
            input: unit
              ? {
                  endAdornment: (
                    <InputAdornment position="end">{unit}</InputAdornment>
                  ),
                }
              : undefined,
          },
          sx: { maxWidth: 320 },
        }}
      />
      {hasRange && (
        <Controller
          name={name}
          control={control}
          render={({ field }) => (
            <Slider
              aria-label={param.summary || param.name}
              data-testid={`param-slider-${param.name}`}
              min={min}
              max={max}
              step={(max - min) / 100}
              value={Number(field.value) || 0}
              onChange={(_, value) => field.onChange(value as number)}
              valueLabelDisplay="auto"
              sx={{ maxWidth: 320, mx: 1 }}
            />
          )}
        />
      )}
      {param.overridable && (
        <Alert
          severity="info"
          icon={<TuneOutlinedIcon fontSize="inherit" />}
          data-testid={`param-dynamic-note-${param.name}`}
          sx={{ mt: 1 }}
        >
          <Typography component="span" variant="body2" fontWeight={500}>
            {Messages.params.dynamicTitle}
          </Typography>{' '}
          {Messages.params.dynamicNote}{' '}
          <Link component={RouterLink} to={PMM_INVENTORY_NODES_PATH}>
            {Messages.params.dynamicLink}
          </Link>
          .
        </Alert>
      )}
    </Stack>
  );
};

const ParamField: FC<{ param: ParamDefinition }> = ({ param }) => {
  const name = `params.${param.name}`;
  const label = param.summary || param.name;

  switch (param.type) {
    case ParamType.BOOL:
      return <SwitchInput name={name} label={label} />;
    case ParamType.STRING:
      return <TextInput name={name} label={label} isRequired />;
    default:
      return <FloatParamField param={param} />;
  }
};

export const ParamsSection: FC<Props> = ({ template }) => {
  if (!template?.params.length) {
    return null;
  }

  return (
    <Stack gap={2}>
      {template.params.map((param) => (
        <ParamField key={param.name} param={param} />
      ))}
    </Stack>
  );
};

export default ParamsSection;

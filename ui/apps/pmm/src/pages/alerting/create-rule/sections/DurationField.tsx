import type { FC } from 'react';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import { TextInput } from '@percona/peak-ui';
import { useFormContext } from 'react-hook-form';

interface Props {
  // Form field holding a duration string, such as "5m".
  name: string;
  label: string;
  // Quick picks shown under the field.
  options: string[];
  helperText?: string;
}

// A duration string field with preset buttons.
export const DurationField: FC<Props> = ({
  name,
  label,
  options,
  helperText,
}) => {
  const { watch, setValue } = useFormContext();
  const current = watch(name);

  return (
    <Stack gap={1}>
      <TextInput
        name={name}
        label={label}
        isRequired
        textFieldProps={{ helperText }}
      />
      <Stack direction="row" gap={1} flexWrap="wrap">
        {options.map((option) => (
          <Button
            key={option}
            type="button"
            size="small"
            variant={current === option ? 'contained' : 'outlined'}
            data-testid={`${name}-preset-${option}`}
            onClick={() =>
              setValue(name, option, {
                shouldValidate: true,
                shouldDirty: true,
              })
            }
          >
            {option}
          </Button>
        ))}
      </Stack>
    </Stack>
  );
};

export default DurationField;

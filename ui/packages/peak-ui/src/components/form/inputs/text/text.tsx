import {
  InputBaseComponentProps,
  TextField,
  TextFieldProps,
} from '@mui/material';
import { kebabize } from '../../../../utils';
import { Controller, FieldValues, useFormContext } from 'react-hook-form';
import { TextInputProps } from './text.types';

type InputChangeEvent = React.ChangeEvent<
  HTMLInputElement | HTMLTextAreaElement
>;
type SelectSlotProps = NonNullable<TextFieldProps['slotProps']>['select'];
type HtmlInputSlotProps = NonNullable<TextFieldProps['slotProps']>['htmlInput'];
type SlotPropsWithChange =
  | { onChange?: (event: InputChangeEvent, ...rest: unknown[]) => void }
  | undefined;

// A slot's own onChange replaces the TextField's in MUI, so the form write is composed into it.
const withStoreValue = (
  slot: unknown,
  storeValue: (event: InputChangeEvent) => void
) => {
  const compose = (props: SlotPropsWithChange) => {
    if (!props) return props;
    const { onChange: slotOnChange, ...slotProps } = props;
    if (!slotOnChange) return slotProps;

    return {
      ...slotProps,
      onChange: (event: InputChangeEvent, ...rest: unknown[]) => {
        storeValue(event);
        slotOnChange(event, ...rest);
      },
    };
  };

  return typeof slot === 'function'
    ? (ownerState: unknown) => compose(slot(ownerState))
    : compose(slot as SlotPropsWithChange);
};

// MUI drops inputProps when slotProps.htmlInput is set, so both are merged into the slot.
const withInputProps = (
  slot: HtmlInputSlotProps,
  inputProps: InputBaseComponentProps
) => {
  const compose = (
    slotProps: InputBaseComponentProps = {}
  ): InputBaseComponentProps => ({
    ...inputProps,
    ...slotProps,
    onWheel: (event) => {
      inputProps.onWheel?.(event);
      slotProps.onWheel?.(event);
    },
    onBlur: (event) => {
      inputProps.onBlur?.(event);
      slotProps.onBlur?.(event);
    },
  });

  return typeof slot === 'function'
    ? (ownerState: Parameters<typeof slot>[0]) => compose(slot(ownerState))
    : compose(slot);
};

const TextInput = <T extends FieldValues = FieldValues>({
  control,
  name,
  label,
  controllerProps,
  textFieldProps = {},
  isRequired,
  formHelperTextProps = {},
}: TextInputProps<T>) => {
  const formContext = useFormContext<T>();
  const contextControl = formContext?.control;

  const {
    sx: textFieldPropsSx,
    onChange,
    onBlur,
    slotProps,
    ...restFieldProps
  } = textFieldProps;
  const { sx: formHelperTextPropsSx } = formHelperTextProps;

  return (
    <Controller
      name={name}
      control={control ?? contextControl}
      render={({
        field: { onChange: fieldOnChange, ...field },
        fieldState: { error },
      }) => {
        const storeValue = (event: InputChangeEvent) => {
          const transformed: unknown = onChange?.(event);
          const isValue =
            typeof transformed === 'string' || typeof transformed === 'number';
          fieldOnChange(isValue ? transformed : event);
        };
        const storeBlurValue = (event: React.FocusEvent<HTMLInputElement>) => {
          if (onBlur) {
            const modifiedEvent = {
              ...event,
              target: {
                ...event.target,
                value: onBlur(event),
              },
            };
            fieldOnChange(modifiedEvent);
          }
        };
        const inputProps: InputBaseComponentProps = {
          'data-testid': `text-input-${kebabize(name)}`,
          onWheel: (e) => {
            (e.target as HTMLElement).blur();
          },
          onBlur: storeBlurValue,
          ...restFieldProps?.inputProps,
        };
        const storesOnBlur = !!onBlur && inputProps.onBlur === storeBlurValue;

        return (
          <TextField
            label={label}
            {...field}
            size={restFieldProps?.size || 'small'}
            sx={{ mt: 3, ...textFieldPropsSx }}
            {...restFieldProps}
            onChange={storeValue}
            // MUI calls this and the htmlInput onBlur, so onBlur is left out when storeBlurValue calls it.
            onBlur={storesOnBlur ? undefined : (onBlur ?? field.onBlur)}
            slotProps={{
              ...slotProps,
              input: withStoreValue(
                slotProps?.input ?? restFieldProps.InputProps,
                storeValue
              ),
              select: withStoreValue(
                slotProps?.select ?? restFieldProps.SelectProps,
                storeValue
              ) as SelectSlotProps,
              htmlInput: withInputProps(slotProps?.htmlInput, inputProps),
            }}
            variant="outlined"
            required={isRequired}
            error={!!error}
            InputLabelProps={{
              shrink: true,
            }}
            helperText={error ? error.message : restFieldProps?.helperText}
            FormHelperTextProps={{
              sx: formHelperTextPropsSx,
            }}
          />
        );
      }}
      {...controllerProps}
    />
  );
};

export default TextInput;

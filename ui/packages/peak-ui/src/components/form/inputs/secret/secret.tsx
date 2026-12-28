import VisibilityIcon from '@mui/icons-material/Visibility';
import VisibilityOffIcon from '@mui/icons-material/VisibilityOff';
import IconButton from '@mui/material/IconButton';
import InputAdornment from '@mui/material/InputAdornment';
import { useState } from 'react';
import type { FieldValues } from 'react-hook-form';
import { kebabize } from '../../../../utils';
import TextInput from '../text';
import { Messages } from './secret.messages';
import type { SecretInputProps } from './secret.types';

// A slot may be an object or a function of the owner state; either way the extra props win.
const mergeSlot = <S extends object>(
  slot: S | ((ownerState: never) => S) | undefined,
  extra: object
) =>
  typeof slot === 'function'
    ? (ownerState: never) => ({ ...slot(ownerState), ...extra })
    : { ...slot, ...extra };

/**
 * A text input for a credential such as a password, token or key.
 * It starts masked, and the eye button reveals the value so a pasted string can be checked.
 */
const SecretInput = <T extends FieldValues = FieldValues>({
  name,
  testId,
  showLabel = Messages.show,
  hideLabel = Messages.hide,
  textFieldProps = {},
  ...props
}: SecretInputProps<T>) => {
  const [isRevealed, setIsRevealed] = useState(false);
  const toggleLabel = isRevealed ? hideLabel : showLabel;
  const inputTestId = testId ?? `text-input-${kebabize(name)}`;
  const { slotProps, InputProps, ...restFieldProps } = textFieldProps;
  const inputSlot = slotProps?.input ?? InputProps;
  const revealAdornment = (
    <InputAdornment position="end">
      <IconButton
        edge="end"
        size="small"
        disabled={restFieldProps.disabled}
        aria-label={toggleLabel}
        title={toggleLabel}
        data-testid={`${inputTestId}-reveal`}
        onClick={() => setIsRevealed((revealed) => !revealed)}
      >
        {isRevealed ? <VisibilityOffIcon /> : <VisibilityIcon />}
      </IconButton>
    </InputAdornment>
  );

  return (
    <TextInput
      {...props}
      name={name}
      textFieldProps={{
        autoComplete: 'new-password',
        ...restFieldProps,
        type: isRevealed ? 'text' : 'password',
        slotProps: {
          ...slotProps,
          htmlInput: mergeSlot(slotProps?.htmlInput, {
            'data-testid': inputTestId,
          }),
          input: mergeSlot(inputSlot, { endAdornment: revealAdornment }),
        },
      }}
    />
  );
};

export default SecretInput;

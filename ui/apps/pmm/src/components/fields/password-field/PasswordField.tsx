import { SecretInput } from '@percona/peak-ui';
import type { FC } from 'react';
import { FieldLabel } from '../field-label';
import { Messages } from './PasswordField.messages';
import type { PasswordFieldProps } from './PasswordField.types';

export const PasswordField: FC<PasswordFieldProps> = ({
  name,
  label,
  tooltip,
  placeholder,
  helperText,
  required,
  testId,
}) => (
  <SecretInput
    name={name}
    label={<FieldLabel label={label} tooltip={tooltip} />}
    isRequired={required}
    testId={testId}
    showLabel={Messages.show}
    hideLabel={Messages.hide}
    textFieldProps={{
      placeholder,
      helperText,
      fullWidth: true,
    }}
  />
);

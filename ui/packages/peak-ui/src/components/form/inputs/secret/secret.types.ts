import type { FieldValues } from 'react-hook-form';
import type { TextInputProps } from '../text/text.types';

export type SecretInputProps<T extends FieldValues = FieldValues> =
  TextInputProps<T> & {
    /** Replaces the default test id, `text-input-<name>`; the reveal button's id is this plus `-reveal`. */
    testId?: string;
    /** Text of the reveal button's tooltip and screen-reader name while the value is masked; defaults to "Show value". */
    showLabel?: string;
    /** Text of the reveal button's tooltip and screen-reader name while the value is shown; defaults to "Hide value". */
    hideLabel?: string;
  };

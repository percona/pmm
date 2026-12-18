import { fireEvent, render, screen } from '@testing-library/react';
import { FormProvider, useForm } from 'react-hook-form';
import SecretInput from './secret';
import type { SecretInputProps } from './secret.types';

const Form = (props: Partial<SecretInputProps>) => {
  const methods = useForm({ defaultValues: { token: 'abc' } });

  return (
    <FormProvider {...methods}>
      <SecretInput name="token" label="Token" {...props} />
    </FormProvider>
  );
};

describe('SecretInput', () => {
  it('starts masked and reveals on toggle', () => {
    render(<Form />);

    expect(screen.getByTestId('text-input-token')).toHaveAttribute(
      'type',
      'password'
    );

    fireEvent.click(screen.getByTestId('text-input-token-reveal'));

    expect(screen.getByTestId('text-input-token')).toHaveAttribute(
      'type',
      'text'
    );
    expect(screen.getByTestId('text-input-token-reveal')).toHaveAccessibleName(
      'Hide value'
    );
  });

  it('uses testId for the input and the reveal button', () => {
    render(<Form testId="api-key" />);

    expect(screen.getByTestId('api-key')).toHaveValue('abc');
    expect(screen.getByTestId('api-key-reveal')).toBeInTheDocument();
  });

  it('passes textFieldProps through', () => {
    render(
      <Form
        textFieldProps={{ placeholder: 'Paste it', helperText: 'From ticket' }}
      />
    );

    expect(screen.getByPlaceholderText('Paste it')).toBeInTheDocument();
    expect(screen.getByText('From ticket')).toBeInTheDocument();
  });

  it('stores the text an onBlur returns', () => {
    render(
      <Form
        textFieldProps={{
          onBlur: (event) => (event.target as HTMLInputElement).value.trim(),
        }}
      />
    );

    fireEvent.change(screen.getByTestId('text-input-token'), {
      target: { value: '  abc  ' },
    });
    fireEvent.blur(screen.getByTestId('text-input-token'));

    expect(screen.getByTestId('text-input-token')).toHaveValue('abc');
  });

  it('keeps the caller slots and still adds the reveal button', () => {
    render(
      <Form
        textFieldProps={{
          slotProps: {
            htmlInput: { maxLength: 8 },
            input: { startAdornment: <span data-testid="lead" /> },
          },
        }}
      />
    );

    expect(screen.getByTestId('text-input-token')).toHaveAttribute(
      'maxlength',
      '8'
    );
    expect(screen.getByTestId('lead')).toBeInTheDocument();
    expect(screen.getByTestId('text-input-token-reveal')).toBeInTheDocument();
  });

  it('keeps slots given as functions or as InputProps', () => {
    const { unmount } = render(
      <Form
        textFieldProps={{
          slotProps: {
            htmlInput: () => ({ maxLength: 5 }),
            input: () => ({ startAdornment: <span data-testid="lead" /> }),
          },
        }}
      />
    );

    expect(screen.getByTestId('text-input-token')).toHaveAttribute(
      'maxlength',
      '5'
    );
    expect(screen.getByTestId('lead')).toBeInTheDocument();
    unmount();

    render(
      <Form
        textFieldProps={{
          InputProps: { startAdornment: <span data-testid="lead" /> },
        }}
      />
    );

    expect(screen.getByTestId('lead')).toBeInTheDocument();
    expect(screen.getByTestId('text-input-token-reveal')).toBeInTheDocument();
  });

  it('disables the reveal button with the field', () => {
    render(<Form textFieldProps={{ disabled: true }} />);

    expect(screen.getByTestId('text-input-token-reveal')).toBeDisabled();
  });

  it('marks the field required and accepts a node label', () => {
    render(<Form isRequired label={<em data-testid="node-label">Token</em>} />);

    expect(
      screen.getAllByTestId('node-label')[0].closest('label')
    ).toHaveTextContent(/Token\s*\*/);
  });

  it('uses custom reveal labels', () => {
    render(<Form showLabel="Show token" hideLabel="Hide token" />);

    expect(screen.getByTestId('text-input-token-reveal')).toHaveAccessibleName(
      'Show token'
    );

    fireEvent.click(screen.getByTestId('text-input-token-reveal'));

    expect(screen.getByTestId('text-input-token-reveal')).toHaveAccessibleName(
      'Hide token'
    );
  });
});

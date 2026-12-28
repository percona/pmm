import React from 'react';
import { act, render, screen, fireEvent } from '@testing-library/react';
import {
  FormProvider,
  useForm,
  useFormContext,
  useFormState,
  useWatch,
} from 'react-hook-form';
import { MenuItem, TextFieldProps } from '@mui/material';
import TextInput from './text';

type HtmlInputSlot = NonNullable<TextFieldProps['slotProps']>['htmlInput'];
type HtmlInputProps = React.ComponentPropsWithRef<'input'> & {
  'data-testid'?: string;
};

const StoredValue = () => {
  const value = useWatch({ name: 'host' });
  return <span data-testid="stored-value">{JSON.stringify(value)}</span>;
};

const Form = ({
  textFieldProps,
  children,
}: {
  textFieldProps?: TextFieldProps;
  children?: React.ReactNode;
}) => {
  const methods = useForm({ defaultValues: { host: '' } });

  return (
    <FormProvider {...methods}>
      {children ?? <TextInput name="host" textFieldProps={textFieldProps} />}
      <StoredValue />
    </FormProvider>
  );
};

const type = (value: string) =>
  fireEvent.change(screen.getByTestId('text-input-host'), {
    target: { value },
  });

const storedValue = () =>
  JSON.parse(screen.getByTestId('stored-value').textContent ?? '');

describe('TextInput', () => {
  it('stores the raw text when no onChange is given', () => {
    render(<Form />);

    type('abc');

    expect(storedValue()).toBe('abc');
    expect(screen.getByTestId('text-input-host')).toHaveValue('abc');
  });

  it('stores the value returned by textFieldProps.onChange', () => {
    const toUpper = (e: React.ChangeEvent<HTMLInputElement>) =>
      e.target.value.toUpperCase();
    render(
      <Form
        textFieldProps={{ onChange: toUpper as TextFieldProps['onChange'] }}
      />
    );

    type('abc');

    expect(storedValue()).toBe('ABC');
    expect(screen.getByTestId('text-input-host')).toHaveValue('ABC');
  });

  it('stores the raw text when textFieldProps.onChange returns nothing', () => {
    const onChange = vi.fn();
    render(<Form textFieldProps={{ onChange }} />);

    type('abc');

    expect(onChange).toHaveBeenCalledTimes(1);
    expect(storedValue()).toBe('abc');
  });

  it('stores the raw text when textFieldProps.onChange returns a promise', () => {
    const onChange = vi.fn(async () => undefined);
    render(<Form textFieldProps={{ onChange }} />);

    type('abc');

    expect(storedValue()).toBe('abc');
  });

  it('stores the raw text when textFieldProps.onChange returns null', () => {
    const onChange = vi.fn(() => null);
    render(<Form textFieldProps={{ onChange }} />);

    type('abc');

    expect(storedValue()).toBe('abc');
    expect(screen.getByTestId('text-input-host')).toHaveValue('abc');
  });

  it('clears the stored value when textFieldProps.onChange returns an empty string', () => {
    const onChange = vi.fn(() => '');
    render(<Form textFieldProps={{ onChange }} />);

    type('abc');

    expect(storedValue()).toBe('');
    expect(screen.getByTestId('text-input-host')).toHaveValue('');
  });

  it('stores the text when InputProps.onChange is given, and calls it after the store', () => {
    let storedWhenCalled: unknown;
    const Probe = () => {
      const { getValues } = useFormContext();
      return (
        <TextInput
          name="host"
          textFieldProps={{
            InputProps: {
              onChange: () => (storedWhenCalled = getValues('host')),
            },
          }}
        />
      );
    };
    render(
      <Form>
        <Probe />
      </Form>
    );

    type('abc');

    expect(storedValue()).toBe('abc');
    expect(storedWhenCalled).toBe('abc');
  });

  it('stores the text when slotProps.input is a callback with its own onChange', () => {
    const onInputChange = vi.fn();
    render(
      <Form
        textFieldProps={{
          slotProps: { input: () => ({ onChange: onInputChange }) },
        }}
      />
    );

    type('abc');

    expect(onInputChange).toHaveBeenCalledTimes(1);
    expect(storedValue()).toBe('abc');
  });

  it.each<[string, TextFieldProps]>([
    ['InputProps', { InputProps: { onChange: undefined } }],
    ['slotProps.input', { slotProps: { input: { onChange: undefined } } }],
    [
      'a slotProps.input callback',
      { slotProps: { input: () => ({ onChange: undefined }) } },
    ],
  ])(
    'stores the text when the onChange of %s is explicitly undefined',
    (_, textFieldProps) => {
      render(<Form textFieldProps={textFieldProps} />);

      type('abc');

      expect(storedValue()).toBe('abc');
    }
  );

  it('stores the chosen option of a native select with its own SelectProps.onChange', () => {
    const onSelectChange = vi.fn();
    render(
      <Form
        textFieldProps={{
          select: true,
          SelectProps: { native: true, onChange: onSelectChange },
          children: [
            <option key="" value="" />,
            <option key="b" value="b">
              B
            </option>,
          ],
        }}
      />
    );

    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'b' } });

    expect(onSelectChange).toHaveBeenCalledTimes(1);
    expect(storedValue()).toBe('b');
  });

  it('stores the chosen option of a select with its own SelectProps.onChange', () => {
    const onSelectChange = vi.fn();
    render(
      <Form
        textFieldProps={{
          select: true,
          SelectProps: { onChange: onSelectChange },
          children: [
            <MenuItem key="a" value="a">
              A
            </MenuItem>,
            <MenuItem key="b" value="b">
              B
            </MenuItem>,
          ],
        }}
      />
    );

    fireEvent.mouseDown(screen.getByRole('combobox'));
    fireEvent.click(screen.getByRole('option', { name: 'B' }));

    expect(onSelectChange).toHaveBeenCalledTimes(1);
    expect(storedValue()).toBe('b');
  });

  it('stores the chosen option of a select and calls its InputProps.onChange', () => {
    const onInputChange = vi.fn();
    render(
      <Form
        textFieldProps={{
          select: true,
          InputProps: { onChange: onInputChange },
          children: [
            <MenuItem key="a" value="a">
              A
            </MenuItem>,
            <MenuItem key="b" value="b">
              B
            </MenuItem>,
          ],
        }}
      />
    );

    fireEvent.mouseDown(screen.getByRole('combobox'));
    fireEvent.click(screen.getByRole('option', { name: 'B' }));

    expect(onInputChange).toHaveBeenCalledTimes(1);
    expect(storedValue()).toBe('b');
  });

  it('stores the chosen option of a select whose SelectProps.onChange is explicitly undefined', () => {
    render(
      <Form
        textFieldProps={{
          select: true,
          SelectProps: { onChange: undefined },
          children: [
            <MenuItem key="a" value="a">
              A
            </MenuItem>,
            <MenuItem key="b" value="b">
              B
            </MenuItem>,
          ],
        }}
      />
    );

    fireEvent.mouseDown(screen.getByRole('combobox'));
    fireEvent.click(screen.getByRole('option', { name: 'B' }));

    expect(storedValue()).toBe('b');
  });

  it('stores the value returned by textFieldProps.onBlur', () => {
    const trim = (e: React.FocusEvent<HTMLInputElement>) =>
      e.target.value.trim();
    render(
      <Form textFieldProps={{ onBlur: trim as TextFieldProps['onBlur'] }} />
    );

    type('  abc  ');
    fireEvent.blur(screen.getByTestId('text-input-host'));

    expect(storedValue()).toBe('abc');
  });

  it('calls textFieldProps.onBlur once per blur, with the event', () => {
    const onBlur = vi.fn((e: React.FocusEvent<HTMLInputElement>) =>
      e.target.value.trim()
    );
    render(
      <Form textFieldProps={{ onBlur: onBlur as TextFieldProps['onBlur'] }} />
    );

    type('  abc  ');
    const input = screen.getByTestId('text-input-host');
    fireEvent.blur(input);

    expect(onBlur).toHaveBeenCalledTimes(1);
    expect(onBlur).toHaveBeenCalledWith(
      expect.objectContaining({ type: 'blur', target: input })
    );
    expect(storedValue()).toBe('abc');
  });

  it.each<[string, TextFieldProps['inputProps']]>([
    ['given', { onBlur: vi.fn() }],
    ['explicitly undefined', { onBlur: undefined }],
  ])(
    'calls textFieldProps.onBlur once without storing its result when inputProps.onBlur is %s',
    (_, inputProps) => {
      const onBlur = vi.fn(() => 'transformed');
      render(<Form textFieldProps={{ onBlur, inputProps }} />);

      type('abc');
      fireEvent.blur(screen.getByTestId('text-input-host'));

      expect(onBlur).toHaveBeenCalledTimes(1);
      if (inputProps?.onBlur) {
        expect(inputProps.onBlur).toHaveBeenCalledTimes(1);
      }
      expect(storedValue()).toBe('abc');
    }
  );

  it.each<[string, TextFieldProps | undefined, string]>([
    ['validates on blur in onBlur mode', undefined, 'too short'],
    [
      'validates on blur in onBlur mode when only inputProps.onBlur is given',
      { inputProps: { onBlur: () => {} } },
      'too short',
    ],
    [
      'does not validate on blur in onBlur mode when textFieldProps.onBlur is given',
      { onBlur: () => 'ab' },
      '',
    ],
  ])('%s', async (_, textFieldProps, message) => {
    const ValidatedForm = () => {
      const { control } = useForm({
        mode: 'onBlur',
        defaultValues: { host: '' },
      });
      const { errors } = useFormState({ control });
      return (
        <>
          <TextInput
            name="host"
            control={control}
            controllerProps={{
              rules: { minLength: { value: 3, message: 'too short' } },
            }}
            textFieldProps={textFieldProps}
          />
          <span data-testid="error">{errors.host?.message}</span>
        </>
      );
    };
    render(<ValidatedForm />);

    await act(async () => type('ab'));
    expect(screen.getByTestId('error')).toBeEmptyDOMElement();

    await act(async () => {
      fireEvent.blur(screen.getByTestId('text-input-host'));
    });
    expect(screen.getByTestId('error').textContent).toBe(message);
  });

  it.each<[string, TextFieldProps | undefined, boolean]>([
    ['marks the field touched on blur', undefined, true],
    [
      'leaves the field untouched on blur when textFieldProps.onBlur is given',
      { onBlur: () => 'abc' },
      false,
    ],
  ])('%s', (_, textFieldProps, touched) => {
    const Probe = () => {
      const { touchedFields } = useFormState();
      return (
        <>
          <TextInput name="host" textFieldProps={textFieldProps} />
          <span data-testid="touched">{String(!!touchedFields.host)}</span>
        </>
      );
    };
    render(
      <Form>
        <Probe />
      </Form>
    );

    fireEvent.blur(screen.getByTestId('text-input-host'));

    expect(screen.getByTestId('touched')).toHaveTextContent(String(touched));
  });

  it('keeps the wheel guard and default test id next to inputProps', () => {
    render(
      <Form textFieldProps={{ type: 'number', inputProps: { min: 1 } }} />
    );

    const input = screen.getByTestId('text-input-host');
    expect(input).toHaveAttribute('min', '1');

    input.focus();
    fireEvent.wheel(input);
    expect(input).not.toHaveFocus();
  });

  it('lets inputProps replace the wheel guard and default test id', () => {
    const onWheel = vi.fn();
    const inputProps: HtmlInputProps = { 'data-testid': 'custom', onWheel };
    render(<Form textFieldProps={{ inputProps }} />);

    const input = screen.getByTestId('custom');
    input.focus();
    fireEvent.wheel(input);

    expect(onWheel).toHaveBeenCalledTimes(1);
    expect(input).toHaveFocus();
  });

  describe.each<[string, (props: HtmlInputProps) => HtmlInputSlot]>([
    ['an object', (props) => props],
    ['a callback', (props) => () => props],
  ])('when slotProps.htmlInput is %s', (_, toSlot) => {
    const renderWithSlot = (
      htmlInput: HtmlInputProps,
      textFieldProps?: TextFieldProps
    ) =>
      render(
        <Form
          textFieldProps={{
            ...textFieldProps,
            slotProps: { htmlInput: toSlot(htmlInput) },
          }}
        />
      );

    it('applies its props and still blurs a focused number input on wheel', () => {
      renderWithSlot({ min: 1, max: 10, step: 2 }, { type: 'number' });

      const input = screen.getByTestId('text-input-host');
      expect(input).toHaveAttribute('min', '1');
      expect(input).toHaveAttribute('max', '10');
      expect(input).toHaveAttribute('step', '2');

      input.focus();
      expect(input).toHaveFocus();
      fireEvent.wheel(input);
      expect(input).not.toHaveFocus();
    });

    it('lets its data-testid replace the default one', () => {
      renderWithSlot({ 'data-testid': 'custom' });

      expect(screen.getByTestId('custom')).toBeInTheDocument();
      expect(screen.queryByTestId('text-input-host')).not.toBeInTheDocument();
    });

    it('stores the value returned by textFieldProps.onBlur', () => {
      const trim = (e: React.FocusEvent<HTMLInputElement>) =>
        e.target.value.trim();
      renderWithSlot(
        { maxLength: 10 },
        { onBlur: trim as TextFieldProps['onBlur'] }
      );

      type('  abc  ');
      fireEvent.blur(screen.getByTestId('text-input-host'));

      expect(storedValue()).toBe('abc');
    });

    it('calls textFieldProps.onBlur and its own onBlur once per blur', () => {
      const onBlur = vi.fn(() => 'abc');
      const onSlotBlur = vi.fn();
      renderWithSlot({ onBlur: onSlotBlur }, { onBlur });

      fireEvent.blur(screen.getByTestId('text-input-host'));

      expect(onBlur).toHaveBeenCalledTimes(1);
      expect(onSlotBlur).toHaveBeenCalledTimes(1);
      expect(storedValue()).toBe('abc');
    });

    it('calls its onBlur after inputProps.onBlur, which still replaces the transform', () => {
      const calls: string[] = [];
      const onBlur = vi.fn(() => 'transformed');
      renderWithSlot(
        { onBlur: () => calls.push('slot') },
        { onBlur, inputProps: { onBlur: () => calls.push('inputProps') } }
      );

      type('abc');
      fireEvent.blur(screen.getByTestId('text-input-host'));

      expect(calls).toEqual(['inputProps', 'slot']);
      expect(onBlur).toHaveBeenCalledTimes(1);
      expect(storedValue()).toBe('abc');
    });

    it('calls its onWheel after the wheel guard', () => {
      let focusedWhenCalled: boolean | undefined;
      const onWheel = vi.fn((e: React.WheelEvent<HTMLInputElement>) => {
        focusedWhenCalled = document.activeElement === e.currentTarget;
      });
      renderWithSlot({ onWheel }, { type: 'number' });

      const input = screen.getByTestId('text-input-host');
      input.focus();
      fireEvent.wheel(input);

      expect(onWheel).toHaveBeenCalledTimes(1);
      expect(focusedWhenCalled).toBe(false);
    });

    it('calls its onBlur after storing the value of textFieldProps.onBlur', () => {
      const storedWhenCalled = vi.fn();
      const Probe = () => {
        const { getValues } = useFormContext();
        const trim = (e: React.FocusEvent<HTMLInputElement>) =>
          e.target.value.trim();
        return (
          <TextInput
            name="host"
            textFieldProps={{
              onBlur: trim as TextFieldProps['onBlur'],
              slotProps: {
                htmlInput: toSlot({
                  onBlur: () => storedWhenCalled(getValues('host')),
                }),
              },
            }}
          />
        );
      };
      render(
        <Form>
          <Probe />
        </Form>
      );

      type('  abc  ');
      fireEvent.blur(screen.getByTestId('text-input-host'));

      expect(storedWhenCalled).toHaveBeenCalledTimes(1);
      expect(storedWhenCalled).toHaveBeenCalledWith('abc');
      expect(storedValue()).toBe('abc');
    });

    it('keeps the wheel guard when its onWheel is explicitly undefined', () => {
      renderWithSlot({ onWheel: undefined }, { type: 'number' });

      const input = screen.getByTestId('text-input-host');
      input.focus();
      fireEvent.wheel(input);

      expect(input).not.toHaveFocus();
    });

    it('sets its ref and still stores typed text', () => {
      const ref = React.createRef<HTMLInputElement>();
      renderWithSlot({ ref });

      type('abc');

      expect(ref.current).toBe(screen.getByTestId('text-input-host'));
      expect(storedValue()).toBe('abc');
    });
  });

  it('passes the owner state to a slotProps.htmlInput callback', () => {
    const htmlInput = vi.fn(() => ({}));
    render(
      <Form textFieldProps={{ type: 'number', slotProps: { htmlInput } }} />
    );

    expect(htmlInput).toHaveBeenCalledWith(
      expect.objectContaining({ type: 'number', variant: 'outlined' })
    );
  });
});

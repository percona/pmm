import type { Meta, StoryObj } from '@storybook/react';
import { FormProvider, useForm } from 'react-hook-form';
import SecretInput from './secret';
import type { SecretInputProps } from './secret.types';

const meta = {
  title: 'To be reviewed/SecretInput',
  component: SecretInput,
  tags: ['autodocs', 'needs-review'],
  parameters: {
    layout: 'centered',
  },
  argTypes: {
    label: { type: 'string' },
    isRequired: { type: 'boolean' },
  },
  render: function Render(args: SecretInputProps) {
    const methods = useForm({ defaultValues: { token: 'pasted-from-ticket' } });

    return (
      <FormProvider {...methods}>
        <SecretInput {...args} />
      </FormProvider>
    );
  },
} satisfies Meta<typeof SecretInput>;

export default meta;

type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: {
    name: 'token',
    label: 'Token',
    isRequired: false,
  },
};

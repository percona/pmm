import { TextInput } from '@percona/peak-ui';
import type { FC } from 'react';
import { useFormContext } from 'react-hook-form';
import type { InvestigationTexts } from './investigationForm';
import { Messages } from './investigations.messages';

const TEXTS = ['summary', 'rootCause', 'fix'] as const;

// The texts of an investigation, in a form. A field says so while it still holds the text that the model drafted.
export const InvestigationFields: FC<{ draft?: InvestigationTexts }> = ({
  draft,
}) => {
  const {
    formState: { dirtyFields },
  } = useFormContext<InvestigationTexts>();
  const isDrafted = (name: keyof InvestigationTexts) =>
    !!draft?.[name] && !dirtyFields[name];

  return (
    <>
      <TextInput
        name="title"
        label={Messages.fields.title}
        isRequired
        textFieldProps={{
          fullWidth: true,
          helperText: isDrafted('title') && Messages.drafted,
          sx: { mt: 0 },
        }}
      />
      {TEXTS.map((name) => (
        <TextInput
          key={name}
          name={name}
          label={Messages.fields[name]}
          textFieldProps={{
            fullWidth: true,
            multiline: true,
            minRows: 2,
            maxRows: 10,
            helperText: isDrafted(name) ? Messages.drafted : Messages.markdown,
            // TextInput drops the focus on a scroll, which a long text needs.
            inputProps: { onWheel: undefined },
            sx: { mt: 0 },
          }}
        />
      ))}
    </>
  );
};
